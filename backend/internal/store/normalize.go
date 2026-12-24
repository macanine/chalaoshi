package store

import (
	"context"
	"math"
	"time"

	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/security"

	"github.com/jackc/pgx/v5"
)

// BackfillReport summarizes idempotent normalization changes applied to PostgreSQL.
type BackfillReport struct {
	CoursesUpdated      int
	TeachersUpdated     int
	TeacherCoursesLink  int
	TeacherCoursesMerge int
	RecentCoursesMerged int
}

// querier is satisfied by both *pgxpool.Pool and pgx.Tx.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// lookupTeacherTID resolves a teacher name to teachers.tid.
// It tries an exact match first; if unmatched, it falls back to match_key ONLY when
// exactly one teacher row shares that match_key (never guesses among ambiguous homonyms).
func lookupTeacherTID(ctx context.Context, q querier, teacherName string) *int64 {
	var tid int64
	if err := q.QueryRow(ctx, `
		SELECT tid FROM teachers WHERE name = $1 ORDER BY effective_rating_count DESC, tid ASC LIMIT 1
	`, teacherName).Scan(&tid); err == nil {
		return &tid
	}
	mk := normalize.TeacherMatchKey(teacherName)
	if mk == "" {
		return nil
	}
	var cnt int
	var uniqueTID int64
	if err := q.QueryRow(ctx, `
		SELECT COUNT(*), MIN(tid) FROM teachers WHERE match_key = $1
	`, mk).Scan(&cnt, &uniqueTID); err == nil && cnt == 1 && uniqueTID > 0 {
		return &uniqueTID
	}
	return nil
}

// BackfillNormalization idempotently populates canonical_key / display_name / match_key columns,
// safely links teacher_courses rows whose match_key resolves to a single unique teacher,
// and consolidates recent_queries course entries by canonical_key.
// It never modifies raw upstream names or deletes any course/teacher/comment records.
func (s *Store) BackfillNormalization(ctx context.Context) (BackfillReport, error) {
	var rep BackfillReport

	// 1. Backfill courses.canonical_key & courses.display_name
	cRows, err := s.pool.Query(ctx, `SELECT id, name, canonical_key, display_name FROM courses`)
	if err != nil {
		return rep, err
	}
	type normUpdate struct {
		id  int64
		key string
		dsp string
	}
	var cUpdates []normUpdate
	for cRows.Next() {
		var id int64
		var name, curKey, curDsp string
		if err := cRows.Scan(&id, &name, &curKey, &curDsp); err != nil {
			cRows.Close()
			return rep, err
		}
		wantKey := normalize.CourseCanonicalKey(name)
		wantDsp := normalize.CourseDisplayName(name)
		if curKey != wantKey || curDsp != wantDsp {
			cUpdates = append(cUpdates, normUpdate{id: id, key: wantKey, dsp: wantDsp})
		}
	}
	cRows.Close()
	if err := cRows.Err(); err != nil {
		return rep, err
	}
	if len(cUpdates) > 0 {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return rep, err
		}
		batch := &pgx.Batch{}
		for _, u := range cUpdates {
			batch.Queue(`UPDATE courses SET canonical_key = $2, display_name = $3 WHERE id = $1`, u.id, u.key, u.dsp)
		}
		br := tx.SendBatch(ctx, batch)
		for range cUpdates {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				return rep, err
			}
		}
		if err := br.Close(); err != nil {
			_ = tx.Rollback(ctx)
			return rep, err
		}
		if err := tx.Commit(ctx); err != nil {
			return rep, err
		}
		rep.CoursesUpdated = len(cUpdates)
	}

	// 2. Backfill teachers.match_key, display_name, name_pinyin & name_initials
	tRows, err := s.pool.Query(ctx, `SELECT tid, name, match_key, display_name, name_pinyin, name_initials FROM teachers`)
	if err != nil {
		return rep, err
	}
	type teacherNormUpdate struct {
		tid      int64
		key      string
		dsp      string
		pinyin   string
		initials string
	}
	var tUpdates []teacherNormUpdate
	// Track existing tids and unique match_key -> tid for safe teacher_courses linking below.
	existsTID := make(map[int64]bool)
	mkToTID := make(map[string]int64)
	mkCount := make(map[string]int)
	for tRows.Next() {
		var tid int64
		var name, curKey, curDsp, curPy, curIni string
		if err := tRows.Scan(&tid, &name, &curKey, &curDsp, &curPy, &curIni); err != nil {
			tRows.Close()
			return rep, err
		}
		existsTID[tid] = true
		wantKey := normalize.TeacherMatchKey(name)
		wantDsp := normalize.TeacherDisplayName(name)
		wantPy, wantIni := security.NamePinyin(name)
		if curKey != wantKey || curDsp != wantDsp || curPy != wantPy || curIni != wantIni {
			tUpdates = append(tUpdates, teacherNormUpdate{
				tid: tid, key: wantKey, dsp: wantDsp, pinyin: wantPy, initials: wantIni,
			})
		}
		if wantKey != "" {
			mkCount[wantKey]++
			if mkCount[wantKey] == 1 {
				mkToTID[wantKey] = tid
			} else {
				delete(mkToTID, wantKey)
			}
		}
	}
	tRows.Close()
	if err := tRows.Err(); err != nil {
		return rep, err
	}
	if len(tUpdates) > 0 {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return rep, err
		}
		batch := &pgx.Batch{}
		for _, u := range tUpdates {
			batch.Queue(`
				UPDATE teachers
				SET match_key = $2, display_name = $3, name_pinyin = $4, name_initials = $5
				WHERE tid = $1
			`, u.tid, u.key, u.dsp, u.pinyin, u.initials)
		}
		br := tx.SendBatch(ctx, batch)
		for range tUpdates {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				return rep, err
			}
		}
		if err := br.Close(); err != nil {
			_ = tx.Rollback(ctx)
			return rep, err
		}
		if err := tx.Commit(ctx); err != nil {
			return rep, err
		}
		rep.TeachersUpdated = len(tUpdates)
	}

	// 3. Safely link unlinked teacher_courses rows ONLY when match_key matches exactly 1 teacher.
	uRows, err := s.pool.Query(ctx, `SELECT id, teacher_name FROM teacher_courses WHERE teacher_tid IS NULL`)
	if err != nil {
		return rep, err
	}
	// Verified ZJU bilingual parenthesized names where upstream GPA table uses "English(中文)"
	// while the teacher profile page uses only the Chinese name (or spaced English in parens).
	// Each mapping was verified against official zju.edu.cn faculty pages.
	verifiedBilingualTID := map[string]int64{
		"chenji吉晨":         6994,  // 吉晨 · 信息与电子工程学院 (chen.ji@zju.edu.cn)
		"leechoonghyun李忠贤": 8875,  // 李忠贤 · 信息与电子工程学院 (ChoongHyun Lee)
		"leekang李康":        10696, // 李康（Kang Lee）· 心理与行为科学系
		"lohpeisun罗佩珊":     4321,  // 罗佩珊 · 海洋学院 (psloh@zju.edu.cn)
		"狄大卫daweidi":       5446,  // 狄大卫 · 光电科学与工程学院 (Dawei Di)
	}
	type tcLink struct {
		id  int64
		tid int64
	}
	var links []tcLink
	for uRows.Next() {
		var id int64
		var tName string
		if err := uRows.Scan(&id, &tName); err != nil {
			uRows.Close()
			return rep, err
		}
		mk := normalize.TeacherMatchKey(tName)
		if tid, ok := mkToTID[mk]; ok {
			links = append(links, tcLink{id: id, tid: tid})
		} else if tid, ok := verifiedBilingualTID[mk]; ok && existsTID[tid] {
			links = append(links, tcLink{id: id, tid: tid})
		}
	}
	uRows.Close()
	if err := uRows.Err(); err != nil {
		return rep, err
	}
	if len(links) > 0 {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return rep, err
		}
		batch := &pgx.Batch{}
		for _, l := range links {
			batch.Queue(`UPDATE teacher_courses SET teacher_tid = $2 WHERE id = $1 AND teacher_tid IS NULL`, l.id, l.tid)
		}
		br := tx.SendBatch(ctx, batch)
		for range links {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				return rep, err
			}
		}
		if err := br.Close(); err != nil {
			_ = tx.Rollback(ctx)
			return rep, err
		}
		if err := tx.Commit(ctx); err != nil {
			return rep, err
		}
		rep.TeacherCoursesLink = len(links)
	}

	// 3b. Merge exact companion duplicate rows in teacher_courses sharing (course_id, teacher_tid)
	// created when upstream /t/:tid/ has spaced names (no ±std) and /gpa?course=... has spaceless
	// names (with ±std). Only merge when gpa_mean & sample_count match (or one side is missing),
	// so genuinely different historical records (e.g. DanteNeculai 2.99 vs 3.36) are never lost.
	dupRows, err := s.pool.Query(ctx, `
		SELECT
			tc.id, tc.course_id, tc.teacher_tid, tc.teacher_name, t.name,
			tc.gpa_text, tc.gpa_mean, tc.gpa_std, tc.sample_count_text, tc.sample_count,
			tc.local_gpa_sum, tc.local_gpa_count, tc.source
		FROM teacher_courses tc
		JOIN teachers t ON t.tid = tc.teacher_tid
		WHERE (tc.course_id, tc.teacher_tid) IN (
			SELECT course_id, teacher_tid
			FROM teacher_courses
			WHERE teacher_tid IS NOT NULL
			GROUP BY course_id, teacher_tid
			HAVING COUNT(*) > 1
		)
		ORDER BY tc.course_id, tc.teacher_tid, tc.id
	`)
	if err != nil {
		return rep, err
	}
	type tcDupRow struct {
		id         int64
		courseID   int64
		tid        int64
		tName      string
		canonName  string
		gpaText    string
		gpaMean    *float64
		gpaStd     *float64
		countText  string
		count      int
		localSum   float64
		localCount int
		source     string
	}
	type dupKey struct{ courseID, tid int64 }
	dupGroups := make(map[dupKey][]tcDupRow)
	for dupRows.Next() {
		var r tcDupRow
		if err := dupRows.Scan(
			&r.id, &r.courseID, &r.tid, &r.tName, &r.canonName,
			&r.gpaText, &r.gpaMean, &r.gpaStd, &r.countText, &r.count,
			&r.localSum, &r.localCount, &r.source,
		); err != nil {
			dupRows.Close()
			return rep, err
		}
		k := dupKey{r.courseID, r.tid}
		dupGroups[k] = append(dupGroups[k], r)
	}
	dupRows.Close()
	if err := dupRows.Err(); err != nil {
		return rep, err
	}

	compatibleStats := func(a, b tcDupRow) bool {
		meanOK := a.gpaMean == nil || b.gpaMean == nil || math.Abs(*a.gpaMean-*b.gpaMean) <= 0.005
		cntOK := a.count == 0 || b.count == 0 || a.count == b.count
		return meanOK && cntOK
	}
	type mergeOp struct {
		winnerID  int64
		loserID   int64
		gpaText   string
		gpaMean   *float64
		gpaStd    *float64
		countText string
		count     int
		localSum  float64
		localCnt  int
	}
	var merges []mergeOp
	for _, grp := range dupGroups {
		// Group rows into stats-compatible clusters so multiple distinct historical batches
		// (e.g. Imran 4.10/428 vs 4.35/500) each deduplicate their own companion ±std row.
		// Prefer exact canonical teacher_name rows as cluster anchors first.
		ordered := make([]tcDupRow, 0, len(grp))
		for _, r := range grp {
			if r.tName == r.canonName {
				ordered = append(ordered, r)
			}
		}
		for _, r := range grp {
			if r.tName != r.canonName {
				ordered = append(ordered, r)
			}
		}
		clusters := make([]tcDupRow, 0, len(ordered))
		for _, r := range ordered {
			mergedInto := -1
			for ci := range clusters {
				if compatibleStats(clusters[ci], r) {
					mergedInto = ci
					break
				}
			}
			if mergedInto == -1 {
				clusters = append(clusters, r)
				continue
			}
			winner := clusters[mergedInto]
			op := mergeOp{
				winnerID:  winner.id,
				loserID:   r.id,
				gpaText:   winner.gpaText,
				gpaMean:   winner.gpaMean,
				gpaStd:    winner.gpaStd,
				countText: winner.countText,
				count:     winner.count,
				localSum:  winner.localSum + r.localSum,
				localCnt:  winner.localCount + r.localCount,
			}
			// Take richer GPA text (especially one carrying ±std).
			if op.gpaStd == nil && r.gpaStd != nil {
				op.gpaStd = r.gpaStd
				op.gpaText = r.gpaText
			} else if (op.gpaText == "" || op.gpaText == "N/A") && r.gpaText != "" && r.gpaText != "N/A" {
				op.gpaText = r.gpaText
			}
			if op.gpaMean == nil && r.gpaMean != nil {
				op.gpaMean = r.gpaMean
			}
			if r.count > op.count {
				op.count = r.count
				op.countText = r.countText
			} else if op.countText == "" && r.countText != "" {
				op.countText = r.countText
			}
			winner.gpaText = op.gpaText
			winner.gpaMean = op.gpaMean
			winner.gpaStd = op.gpaStd
			winner.countText = op.countText
			winner.count = op.count
			winner.localSum = op.localSum
			winner.localCount = op.localCnt
			clusters[mergedInto] = winner
			merges = append(merges, op)
		}
	}
	if len(merges) > 0 {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return rep, err
		}
		batch := &pgx.Batch{}
		for _, m := range merges {
			batch.Queue(`
				UPDATE teacher_courses SET
					gpa_text = $2,
					gpa_mean = $3,
					gpa_std = $4,
					sample_count_text = $5,
					sample_count = $6,
					local_gpa_sum = $7,
					local_gpa_count = $8,
					updated_at = now()
				WHERE id = $1
			`, m.winnerID, m.gpaText, m.gpaMean, m.gpaStd, m.countText, m.count, m.localSum, m.localCnt)
			batch.Queue(`DELETE FROM teacher_courses WHERE id = $1`, m.loserID)
		}
		br := tx.SendBatch(ctx, batch)
		for range merges {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				return rep, err
			}
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				return rep, err
			}
		}
		if err := br.Close(); err != nil {
			_ = tx.Rollback(ctx)
			return rep, err
		}
		if err := tx.Commit(ctx); err != nil {
			return rep, err
		}
		rep.TeacherCoursesMerge = len(merges)
	}

	// 4. Merge recent_queries course entries by canonical_key (only when needed).
	rqRows, err := s.pool.Query(ctx, `
		SELECT item_key, name, hit_count, last_hit_at
		FROM recent_queries
		WHERE kind = 'course'
	`)
	if err != nil {
		return rep, err
	}
	type rqEntry struct {
		key  string
		name string
		hits int64
		last time.Time
	}
	merged := make(map[string]*rqEntry)
	origCount := 0
	dirty := false
	for rqRows.Next() {
		var itemKey, name string
		var hits int64
		var last time.Time
		if err := rqRows.Scan(&itemKey, &name, &hits, &last); err != nil {
			rqRows.Close()
			return rep, err
		}
		origCount++
		ck := normalize.CourseCanonicalKey(name)
		dsp := normalize.CourseDisplayName(name)
		if ck == "" {
			dirty = true
			continue
		}
		if itemKey != ck || name != dsp {
			dirty = true
		}
		if existing, ok := merged[ck]; ok {
			existing.hits += hits
			if last.After(existing.last) {
				existing.last = last
				existing.name = dsp
			}
			dirty = true
		} else {
			merged[ck] = &rqEntry{key: ck, name: dsp, hits: hits, last: last}
		}
	}
	rqRows.Close()
	if err := rqRows.Err(); err != nil {
		return rep, err
	}
	if dirty {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return rep, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM recent_queries WHERE kind = 'course'`); err != nil {
			_ = tx.Rollback(ctx)
			return rep, err
		}
		batch := &pgx.Batch{}
		for _, e := range merged {
			batch.Queue(`
				INSERT INTO recent_queries (kind, item_key, name, hit_count, last_hit_at)
				VALUES ('course', $1, $2, $3, $4)
			`, e.key, e.name, e.hits, e.last)
		}
		br := tx.SendBatch(ctx, batch)
		for range merged {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				return rep, err
			}
		}
		if err := br.Close(); err != nil {
			_ = tx.Rollback(ctx)
			return rep, err
		}
		if err := tx.Commit(ctx); err != nil {
			return rep, err
		}
		rep.RecentCoursesMerged = origCount - len(merged)
	}

	return rep, nil
}
