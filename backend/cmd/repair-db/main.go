package main

import (
	"context"
	"flag"
	"fmt"
	"html"
	"log"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/security"
	"chalaoshi-backend/internal/store"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	workIDPrefixRe = regexp.MustCompile(`^\d{5,9}\|`)
	pipeSplitRe    = regexp.MustCompile(`[/,，、;；|]+`)
)

type dbTeacher struct {
	TID         int64
	Name        string
	DisplayName string
	MatchKey    string
	College     string
	Email       string
	Source      string
}

type teacherIndex struct {
	byTID   map[int64]*dbTeacher
	byMK    map[string][]*dbTeacher
	aliases map[int64]int64
}

func loadTeacherIndex(ctx context.Context, pool *pgxpool.Pool) (*teacherIndex, error) {
	idx := &teacherIndex{
		byTID:   make(map[int64]*dbTeacher, 13000),
		byMK:    make(map[string][]*dbTeacher, 12000),
		aliases: make(map[int64]int64, 512),
	}
	aRows, err := pool.Query(ctx, `SELECT alias_tid, canonical_tid FROM teacher_aliases`)
	if err != nil {
		return nil, err
	}
	for aRows.Next() {
		var a, c int64
		if aRows.Scan(&a, &c) == nil {
			idx.aliases[a] = c
		}
	}
	aRows.Close()

	rows, err := pool.Query(ctx, `
		SELECT tid, name, COALESCE(NULLIF(display_name, ''), name),
		       COALESCE(NULLIF(match_key, ''), ''), college, email, source
		FROM teachers
		ORDER BY tid ASC
	`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t dbTeacher
		if err := rows.Scan(&t.TID, &t.Name, &t.DisplayName, &t.MatchKey, &t.College, &t.Email, &t.Source); err != nil {
			rows.Close()
			return nil, err
		}
		if t.MatchKey == "" {
			t.MatchKey = normalize.TeacherMatchKey(t.Name)
		}
		idx.byTID[t.TID] = &t
		idx.byMK[t.MatchKey] = append(idx.byMK[t.MatchKey], &t)
	}
	rows.Close()
	return idx, rows.Err()
}

func (idx *teacherIndex) resolve(name, college string) *dbTeacher {
	mk := normalize.TeacherMatchKey(name)
	if mk == "" {
		return nil
	}
	if tid, ok := normalize.VerifiedBilingualTID[mk]; ok {
		if c, aliased := idx.aliases[tid]; aliased {
			tid = c
		}
		if t := idx.byTID[tid]; t != nil {
			return t
		}
	}
	list := idx.byMK[mk]
	if len(list) == 0 {
		return nil
	}
	if len(list) == 1 {
		return list[0]
	}
	if college != "" {
		normCol := normalize.CollegeDisplayName(college)
		var exact []*dbTeacher
		for _, t := range list {
			if normalize.CollegeDisplayName(t.College) == normCol {
				exact = append(exact, t)
			}
		}
		if len(exact) == 1 {
			return exact[0]
		}
		fam := normalize.CollegeFamily(college)
		var famMatches []*dbTeacher
		for _, t := range list {
			if normalize.CollegeFamily(t.College) == fam {
				famMatches = append(famMatches, t)
			}
		}
		if len(famMatches) == 1 {
			return famMatches[0]
		}
	}
	return nil
}

func cleanPlaceholderPrereq(s string) string {
	s = normalize.NormalizeSpaces(html.UnescapeString(s))
	switch strings.ToLower(s) {
	case "", "-", "--", "—", "/", "无", "无。", "暂无", "无预修要求", "无先修要求", "无先修课程", "无要求", "none", "n/a", "null":
		return ""
	}
	return s
}

func main() {
	var (
		dsn    string
		dryRun bool
	)
	flag.StringVar(&dsn, "dsn", "", "PostgreSQL DSN (defaults to DATABASE_URL)")
	flag.BoolVar(&dryRun, "dry-run", false, "Analyze and log planned repairs without committing writes")
	flag.Parse()

	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		dsn = "postgres://localhost/chalaoshi?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	db := store.New(pool)
	if err := db.Ping(ctx); err != nil {
		log.Fatalf("ping postgres: %v", err)
	}

	start := time.Now()
	fmt.Printf("=== chalaoshi repair-db (dry-run=%v) ===\n", dryRun)

	// -------------------------------------------------------------------------
	// Phase 1: Dirty data cleanup (HTML entities, placeholder prereqs,
	// catalog-marked GPA source, pipe/placeholder catalog teachers, dynamic
	// catalog bilingual/same-email duplicates).
	// -------------------------------------------------------------------------
	fmt.Println("\n[Phase 1] Dirty data cleanup...")

	// 1a. Unescape HTML entities & strip placeholder prerequisites in courses
	type courseTextFix struct {
		id     int64
		en     string
		prereq string
		tb     string
	}
	var cFixes []courseTextFix
	cRows, err := pool.Query(ctx, `
		SELECT id, english_name, prerequisites, textbooks
		FROM courses
		WHERE english_name ~ '&(amp|lt|gt|quot|nbsp|#\d+);'
		   OR prerequisites ~ '&(amp|lt|gt|quot|nbsp|#\d+);'
		   OR textbooks ~ '&(amp|lt|gt|quot|nbsp|#\d+);'
		   OR lower(trim(prerequisites)) IN ('无','无。','暂无','-','--','/','无预修要求','无先修要求','无先修课程','无要求','none','n/a','null')
	`)
	if err != nil {
		log.Fatalf("query dirty course texts: %v", err)
	}
	for cRows.Next() {
		var id int64
		var en, prereq, tb string
		if err := cRows.Scan(&id, &en, &prereq, &tb); err != nil {
			cRows.Close()
			log.Fatalf("scan dirty course: %v", err)
		}
		newEn := normalize.NormalizeSpaces(html.UnescapeString(en))
		newPrereq := cleanPlaceholderPrereq(prereq)
		newTb := normalize.NormalizeSpaces(html.UnescapeString(tb))
		if newEn != en || newPrereq != prereq || newTb != tb {
			cFixes = append(cFixes, courseTextFix{id: id, en: newEn, prereq: newPrereq, tb: newTb})
		}
	}
	cRows.Close()
	fmt.Printf("  Courses HTML/placeholder fixes: %d\n", len(cFixes))
	if !dryRun && len(cFixes) > 0 {
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin course text fix: %v", err)
		}
		for _, f := range cFixes {
			if _, err := tx.Exec(ctx, `
				UPDATE courses SET english_name = $2, prerequisites = $3, textbooks = $4, updated_at = now()
				WHERE id = $1
			`, f.id, f.en, f.prereq, f.tb); err != nil {
				_ = tx.Rollback(ctx)
				log.Fatalf("update course %d: %v", f.id, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit course text fix: %v", err)
		}
	}

	// 1b. Fix teacher_courses.source='catalog' when sample_count > 0
	var badSourceCnt int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM teacher_courses WHERE source = 'catalog' AND sample_count > 0`).Scan(&badSourceCnt); err != nil {
		log.Fatalf("count catalog GPA source: %v", err)
	}
	fmt.Printf("  teacher_courses source='catalog' with GPA > 0: %d\n", badSourceCnt)
	if !dryRun && badSourceCnt > 0 {
		if _, err := pool.Exec(ctx, `UPDATE teacher_courses SET source = 'upstream', updated_at = now() WHERE source = 'catalog' AND sample_count > 0`); err != nil {
			log.Fatalf("fix teacher_courses source: %v", err)
		}
	}

	// 1c. Clean malformed catalog teachers (pipe-joined / workID|name / 外聘*)
	type badCatTeacher struct {
		tid  int64
		name string
	}
	var badCats []badCatTeacher
	bRows, err := pool.Query(ctx, `
		SELECT tid, name FROM teachers
		WHERE source = 'catalog' AND (name ~ '\|' OR name ~ '外聘')
		ORDER BY tid
	`)
	if err != nil {
		log.Fatalf("query malformed catalog teachers: %v", err)
	}
	for bRows.Next() {
		var b badCatTeacher
		if bRows.Scan(&b.tid, &b.name) == nil {
			badCats = append(badCats, b)
		}
	}
	bRows.Close()
	fmt.Printf("  Malformed catalog teachers (pipe/外聘): %d\n", len(badCats))
	for _, b := range badCats {
		fmt.Printf("    - tid=%d name=%q\n", b.tid, b.name)
	}
	if !dryRun && len(badCats) > 0 {
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin bad catalog cleanup: %v", err)
		}
		// Clean course_sections.teacher_names containing pipe or 外聘
		secRows, err := tx.Query(ctx, `
			SELECT xkkh, teacher_names FROM course_sections
			WHERE EXISTS (SELECT 1 FROM unnest(teacher_names) n WHERE n ~ '\|' OR n ~ '外聘')
		`)
		if err != nil {
			_ = tx.Rollback(ctx)
			log.Fatalf("query dirty section names: %v", err)
		}
		type secNameFix struct {
			xkkh  string
			names []string
		}
		var snFixes []secNameFix
		for secRows.Next() {
			var xkkh string
			var names []string
			if err := secRows.Scan(&xkkh, &names); err != nil {
				secRows.Close()
				_ = tx.Rollback(ctx)
				log.Fatalf("scan dirty section: %v", err)
			}
			var cleaned []string
			for _, raw := range names {
				if strings.Contains(raw, "外聘") {
					continue
				}
				raw = workIDPrefixRe.ReplaceAllString(strings.TrimSpace(raw), "")
				for _, part := range pipeSplitRe.Split(raw, -1) {
					p := normalize.TeacherDisplayName(part)
					if p != "" && len([]rune(p)) >= 2 && !strings.Contains(p, "外聘") && !slices.Contains(cleaned, p) {
						cleaned = append(cleaned, p)
					}
				}
			}
			if cleaned == nil {
				cleaned = []string{}
			}
			snFixes = append(snFixes, secNameFix{xkkh: xkkh, names: cleaned})
		}
		secRows.Close()

		for _, f := range snFixes {
			if _, err := tx.Exec(ctx, `
				UPDATE course_sections SET teacher_names = $2, teacher_tids = '{}', updated_at = now()
				WHERE xkkh = $1
			`, f.xkkh, f.names); err != nil {
				_ = tx.Rollback(ctx)
				log.Fatalf("clean section %s: %v", f.xkkh, err)
			}
		}

		badTIDs := make([]int64, len(badCats))
		for i, b := range badCats {
			badTIDs[i] = b.tid
		}
		// Remove bad TIDs from any remaining course_sections, delete their catalog teacher_courses, and delete malformed teachers.
		if _, err := tx.Exec(ctx, `
			UPDATE course_sections
			SET teacher_tids = ARRAY(SELECT x FROM unnest(teacher_tids) AS x WHERE NOT (x = ANY($1))),
			    updated_at = now()
			WHERE teacher_tids && $1
		`, badTIDs); err != nil {
			_ = tx.Rollback(ctx)
			log.Fatalf("strip bad tids from sections: %v", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM teacher_courses WHERE teacher_tid = ANY($1) AND sample_count = 0`, badTIDs); err != nil {
			_ = tx.Rollback(ctx)
			log.Fatalf("delete bad catalog teacher_courses: %v", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM teachers WHERE tid = ANY($1) AND source = 'catalog'`, badTIDs); err != nil {
			_ = tx.Rollback(ctx)
			log.Fatalf("delete bad catalog teachers: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit bad catalog cleanup: %v", err)
		}
		fmt.Printf("  Cleaned %d dirty sections and removed %d malformed catalog teachers\n", len(snFixes), len(badCats))
	}

	// 1d. Discover dynamic catalog duplicates (bilingual / verified typo / same-email catalog vs upstream)
	var dynamicMerges []store.TeacherMergePair
	{
		idx, err := loadTeacherIndex(ctx, pool)
		if err != nil {
			log.Fatalf("load teacher index: %v", err)
		}
		// Bilingual catalog teachers matching VerifiedBilingualTID
		for _, t := range idx.byTID {
			if t.Source != "catalog" {
				continue
			}
			if canon, ok := normalize.VerifiedBilingualTID[t.MatchKey]; ok {
				if c, aliased := idx.aliases[canon]; aliased {
					canon = c
				}
				if canon != t.TID && idx.byTID[canon] != nil {
					dynamicMerges = append(dynamicMerges, store.TeacherMergePair{
						CanonicalTID: canon,
						AliasTID:     t.TID,
						Reason:       fmt.Sprintf("%s（教务双语括号重复号）归并", t.Name),
					})
				}
			}
		}
		// Verified catalog same-email duplicates (e.g. ZHANG YUN -> 张云 531, 向旬 -> 向珣 6204)
		type knownEmailDup struct {
			catName string
			email   string
			canonID int64
			reason  string
		}
		for _, k := range []knownEmailDup{
			{"ZHANG YUN", "yunzhang@zju.edu.cn", 531, "张云/ZHANG YUN（同邮箱 yunzhang@zju.edu.cn）归并"},
			{"向旬", "xxiang@zju.edu.cn", 6204, "向珣/向旬（同邮箱 xxiang@zju.edu.cn 错别字）归并"},
		} {
			for _, t := range idx.byTID {
				if t.Source == "catalog" && strings.EqualFold(t.Name, k.catName) && strings.EqualFold(t.Email, k.email) && idx.byTID[k.canonID] != nil {
					dynamicMerges = append(dynamicMerges, store.TeacherMergePair{
						CanonicalTID: k.canonID,
						AliasTID:     t.TID,
						Reason:       k.reason,
					})
				}
			}
		}
	}
	fmt.Printf("  Dynamic catalog duplicate merges found: %d\n", len(dynamicMerges))
	for _, m := range dynamicMerges {
		fmt.Printf("    - %d -> %d (%s)\n", m.AliasTID, m.CanonicalTID, m.Reason)
	}
	if !dryRun && len(dynamicMerges) > 0 {
		n, err := db.MergeDuplicateTeachers(ctx, dynamicMerges)
		if err != nil {
			log.Fatalf("merge dynamic catalog duplicates: %v", err)
		}
		fmt.Printf("  Merged %d dynamic catalog duplicates\n", n)
	}

	// -------------------------------------------------------------------------
	// Phase 2: Merge all approved upstream same-person teacher pairs
	// -------------------------------------------------------------------------
	fmt.Println("\n[Phase 2] Merging verified upstream same-person teacher pairs...")
	if dryRun {
		idx, err := loadTeacherIndex(ctx, pool)
		if err != nil {
			log.Fatalf("load index for phase 2 dry-run: %v", err)
		}
		pending := 0
		for _, p := range store.ApprovedTeacherMerges {
			if _, already := idx.aliases[p.AliasTID]; already {
				continue
			}
			if idx.byTID[p.CanonicalTID] != nil && idx.byTID[p.AliasTID] != nil {
				pending++
			}
		}
		fmt.Printf("  Pending approved teacher merges: %d (out of %d configured)\n", pending, len(store.ApprovedTeacherMerges))
	} else {
		merged, err := db.MergeDuplicateTeachers(ctx, store.ApprovedTeacherMerges)
		if err != nil {
			log.Fatalf("merge approved teachers: %v", err)
		}
		fmt.Printf("  Merged %d approved upstream teacher pairs\n", merged)
	}

	// -------------------------------------------------------------------------
	// Phase 3: Backfill empty teachers.college from unambiguous course_sections
	// -------------------------------------------------------------------------
	fmt.Println("\n[Phase 3] Backfilling empty teachers.college...")
	type colPatch struct {
		tid     int64
		name    string
		college string
	}
	var colPatches []colPatch
	ecRows, err := pool.Query(ctx, `
		SELECT t.tid, t.name,
		       (SELECT cs.college FROM course_sections cs
		        WHERE t.tid = ANY(cs.teacher_tids) AND cs.college <> ''
		        GROUP BY cs.college
		        ORDER BY COUNT(*) FILTER (WHERE cs.term >= '2022-2023-1') DESC, COUNT(*) DESC
		        LIMIT 1) AS best_col
		FROM teachers t
		WHERE t.college = ''
	`)
	if err != nil {
		log.Fatalf("query empty college teachers: %v", err)
	}
	for ecRows.Next() {
		var tid int64
		var name string
		var best *string
		if ecRows.Scan(&tid, &name, &best) == nil && best != nil && *best != "" {
			colPatches = append(colPatches, colPatch{tid: tid, name: name, college: *best})
		}
	}
	ecRows.Close()
	fmt.Printf("  Empty-college teachers fillable from sections: %d\n", len(colPatches))
	for _, p := range colPatches {
		fmt.Printf("    - tid=%d %s -> %s\n", p.tid, p.name, p.college)
	}
	if !dryRun && len(colPatches) > 0 {
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin college backfill: %v", err)
		}
		for _, p := range colPatches {
			if _, err := tx.Exec(ctx, `UPDATE teachers SET college = $2, updated_at = now() WHERE tid = $1 AND college = ''`, p.tid, p.college); err != nil {
				_ = tx.Rollback(ctx)
				log.Fatalf("backfill college for %d: %v", p.tid, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit college backfill: %v", err)
		}
	}

	// -------------------------------------------------------------------------
	// Phase 4: Create genuine distinct homonym catalog teachers (core teaching
	// colleges with >= 3 sections or active-year sections) & re-link all
	// course_sections.teacher_tids using expanded CollegeFamily + aliases.
	// -------------------------------------------------------------------------
	fmt.Println("\n[Phase 4] Re-linking course_sections.teacher_tids & distinct homonym teachers...")
	idx, err := loadTeacherIndex(ctx, pool)
	if err != nil {
		log.Fatalf("reload teacher index: %v", err)
	}

	type secRow struct {
		xkkh         string
		term         string
		courseID     *int64
		courseName   string
		canonicalKey string
		college      string
		names        []string
		tids         []int64
	}
	var mismatchSecs []secRow
	msRows, err := pool.Query(ctx, `
		SELECT xkkh, term, course_id, course_name, canonical_key, college, teacher_names, teacher_tids
		FROM course_sections
		WHERE COALESCE(array_length(teacher_names, 1), 0) <> COALESCE(array_length(teacher_tids, 1), 0)
		   OR EXISTS (
		       SELECT 1 FROM unnest(teacher_tids) AS u(tid)
		       WHERE NOT EXISTS (SELECT 1 FROM teachers t WHERE t.tid = u.tid)
		   )
	`)
	if err != nil {
		log.Fatalf("query mismatched sections: %v", err)
	}
	for msRows.Next() {
		var s secRow
		if err := msRows.Scan(&s.xkkh, &s.term, &s.courseID, &s.courseName, &s.canonicalKey, &s.college, &s.names, &s.tids); err != nil {
			msRows.Close()
			log.Fatalf("scan mismatched section: %v", err)
		}
		mismatchSecs = append(mismatchSecs, s)
	}
	msRows.Close()
	fmt.Printf("  Sections with missing/stale teacher_tids before relink: %d\n", len(mismatchSecs))

	// Find genuinely distinct homonym professors in core teaching colleges with no matching teacher in DB
	type homCandKey struct {
		mk  string
		fam string
	}
	type homCand struct {
		name      string
		mk        string
		colCounts map[string]int
		totalSecs int
		activeSec int
	}
	homCands := make(map[homCandKey]*homCand)
	for _, s := range mismatchSecs {
		if !normalize.IsCoreTeachingCollege(s.college) || s.college == "马克思主义学院" {
			continue
		}
		fam := normalize.CollegeFamily(s.college)
		for _, rawName := range s.names {
			if idx.resolve(rawName, s.college) != nil {
				continue
			}
			mk := normalize.TeacherMatchKey(rawName)
			if mk == "" {
				continue
			}
			// Check whether ANY existing teacher shares the same family (or has empty college)
			hasSameFamOrEmpty := false
			for _, ex := range idx.byMK[mk] {
				if ex.College == "" || normalize.CollegeFamily(ex.College) == fam {
					hasSameFamOrEmpty = true
					break
				}
			}
			if hasSameFamOrEmpty {
				continue
			}
			k := homCandKey{mk: mk, fam: fam}
			c := homCands[k]
			if c == nil {
				c = &homCand{name: normalize.TeacherDisplayName(rawName), mk: mk, colCounts: make(map[string]int)}
				homCands[k] = c
			}
			c.colCounts[normalize.CollegeDisplayName(s.college)]++
			c.totalSecs++
			if s.term >= "2025-2026-1" {
				c.activeSec++
			}
		}
	}

	var toCreateHom []*homCand
	for _, c := range homCands {
		if c.totalSecs >= 8 && c.activeSec >= 3 {
			toCreateHom = append(toCreateHom, c)
		}
	}
	sort.Slice(toCreateHom, func(i, j int) bool {
		if toCreateHom[i].totalSecs != toCreateHom[j].totalSecs {
			return toCreateHom[i].totalSecs > toCreateHom[j].totalSecs
		}
		return toCreateHom[i].name < toCreateHom[j].name
	})
	fmt.Printf("  Genuine distinct active homonym catalog teachers to create: %d\n", len(toCreateHom))
	for _, c := range toCreateHom {
		bestCol := ""
		bestN := 0
		for col, n := range c.colCounts {
			if n > bestN || (n == bestN && col < bestCol) {
				bestCol = col
				bestN = n
			}
		}
		fmt.Printf("    + %s (%s) — %d sections (%d active)\n", c.name, bestCol, c.totalSecs, c.activeSec)
	}

	if !dryRun && len(toCreateHom) > 0 {
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin create homonyms: %v", err)
		}
		for _, c := range toCreateHom {
			bestCol := ""
			bestN := 0
			for col, n := range c.colCounts {
				if n > bestN || (n == bestN && col < bestCol) {
					bestCol = col
					bestN = n
				}
			}
			py, ini := security.NamePinyin(c.name)
			var tid int64
			if err := tx.QueryRow(ctx, `
				INSERT INTO teachers (tid, name, display_name, match_key, name_pinyin, name_initials, college, source)
				VALUES (nextval('local_teacher_tid_seq'), $1, $1, $2, $3, $4, $5, 'catalog')
				RETURNING tid
			`, c.name, c.mk, py, ini, bestCol).Scan(&tid); err != nil {
				_ = tx.Rollback(ctx)
				log.Fatalf("insert homonym teacher %s (%s): %v", c.name, bestCol, err)
			}
			nt := &dbTeacher{TID: tid, Name: c.name, DisplayName: c.name, MatchKey: c.mk, College: bestCol, Source: "catalog"}
			idx.byTID[tid] = nt
			idx.byMK[c.mk] = append(idx.byMK[c.mk], nt)
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit create homonyms: %v", err)
		}
	}

	// Re-resolve teacher_tids for all mismatched sections
	type secTIDUpdate struct {
		xkkh string
		tids []int64
	}
	type tcEnsure struct {
		courseID    int64
		courseName  string
		canonical   string
		teacherTID  int64
		teacherName string
	}
	var secUpdates []secTIDUpdate
	var tcEnsures []tcEnsure
	seenTC := make(map[string]bool)
	stillMismatch := 0
	for _, s := range mismatchSecs {
		newTIDs := make([]int64, 0, len(s.names))
		for _, tn := range s.names {
			if t := idx.resolve(tn, s.college); t != nil {
				if !slices.Contains(newTIDs, t.TID) {
					newTIDs = append(newTIDs, t.TID)
				}
				if s.courseID != nil && *s.courseID > 0 {
					key := fmt.Sprintf("%d|%s", t.TID, s.canonicalKey)
					if !seenTC[key] {
						seenTC[key] = true
						tcEnsures = append(tcEnsures, tcEnsure{
							courseID:    *s.courseID,
							courseName:  s.courseName,
							canonical:   s.canonicalKey,
							teacherTID:  t.TID,
							teacherName: t.DisplayName,
						})
					}
				}
			}
		}
		if len(newTIDs) != len(s.names) {
			stillMismatch++
		}
		if !slices.Equal(newTIDs, s.tids) {
			secUpdates = append(secUpdates, secTIDUpdate{xkkh: s.xkkh, tids: newTIDs})
		}
	}
	fmt.Printf("  Sections to update teacher_tids: %d (remaining ambiguous: %d)\n", len(secUpdates), stillMismatch)
	if !dryRun && len(secUpdates) > 0 {
		const chunk = 1000
		for i := 0; i < len(secUpdates); i += chunk {
			end := min(i+chunk, len(secUpdates))
			tx, err := pool.Begin(ctx)
			if err != nil {
				log.Fatalf("begin sec relink tx: %v", err)
			}
			batch := &pgx.Batch{}
			for _, u := range secUpdates[i:end] {
				batch.Queue(`UPDATE course_sections SET teacher_tids = $2, updated_at = now() WHERE xkkh = $1`, u.xkkh, u.tids)
			}
			br := tx.SendBatch(ctx, batch)
			for range secUpdates[i:end] {
				if _, err := br.Exec(); err != nil {
					_ = br.Close()
					_ = tx.Rollback(ctx)
					log.Fatalf("relink section: %v", err)
				}
			}
			if err := br.Close(); err != nil {
				_ = tx.Rollback(ctx)
				log.Fatalf("close sec relink batch: %v", err)
			}
			if err := tx.Commit(ctx); err != nil {
				log.Fatalf("commit sec relink batch: %v", err)
			}
		}
		// Ensure teacher_courses links exist for newly linked sections (never touching GPA rows)
		if len(tcEnsures) > 0 {
			existingTC := make(map[string]bool)
			eRows, err := pool.Query(ctx, `
				SELECT tc.teacher_tid, COALESCE(NULLIF(c.canonical_key, ''), tc.course_name)
				FROM teacher_courses tc JOIN courses c ON c.id = tc.course_id
				WHERE tc.teacher_tid IS NOT NULL
			`)
			if err == nil {
				for eRows.Next() {
					var tid int64
					var ck string
					if eRows.Scan(&tid, &ck) == nil {
						existingTC[fmt.Sprintf("%d|%s", tid, ck)] = true
					}
				}
				eRows.Close()
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				log.Fatalf("begin tc ensure tx: %v", err)
			}
			batch := &pgx.Batch{}
			queued := 0
			for _, it := range tcEnsures {
				if existingTC[fmt.Sprintf("%d|%s", it.teacherTID, it.canonical)] {
					continue
				}
				batch.Queue(`
					INSERT INTO teacher_courses (teacher_tid, teacher_name, course_id, course_name, gpa_text, source)
					VALUES ($1, $2, $3, $4, 'N/A', 'catalog')
					ON CONFLICT (course_name, teacher_name) DO UPDATE SET
						teacher_tid = COALESCE(teacher_courses.teacher_tid, EXCLUDED.teacher_tid)
				`, it.teacherTID, it.teacherName, it.courseID, it.courseName)
				queued++
			}
			if queued > 0 {
				br := tx.SendBatch(ctx, batch)
				for i := 0; i < queued; i++ {
					if _, err := br.Exec(); err != nil {
						_ = br.Close()
						_ = tx.Rollback(ctx)
						log.Fatalf("ensure tc link: %v", err)
					}
				}
				if err := br.Close(); err != nil {
					_ = tx.Rollback(ctx)
					log.Fatalf("close tc ensure batch: %v", err)
				}
			}
			if err := tx.Commit(ctx); err != nil {
				log.Fatalf("commit tc ensure: %v", err)
			}
		}
	}

	// -------------------------------------------------------------------------
	// Phase 5: Re-attribute homonym misattributed GPA rows in teacher_courses
	// using authoritative course_sections (Tier 1: linked teacher_tids,
	// Tier 2: section college match, Tier 3: course college fallback).
	// -------------------------------------------------------------------------
	fmt.Println("\n[Phase 5] Re-attributing homonym misattributed GPA rows...")
	idx, err = loadTeacherIndex(ctx, pool)
	if err != nil {
		log.Fatalf("reload teacher index for phase 5: %v", err)
	}

	type gpaRow struct {
		tcID          int64
		currentTID    int64
		teacherName   string
		courseName    string
		canonicalKey  string
		courseCollege string
		sampleCount   int
	}
	var homGPAs []gpaRow
	gRows, err := pool.Query(ctx, `
		WITH h AS (
			SELECT name FROM teachers GROUP BY name HAVING COUNT(*) > 1
		)
		SELECT tc.id, tc.teacher_tid, tc.teacher_name, tc.course_name,
		       COALESCE(NULLIF(c.canonical_key, ''), c.name), c.college, tc.sample_count
		FROM teacher_courses tc
		JOIN courses c ON c.id = tc.course_id
		WHERE tc.sample_count > 0
		  AND tc.teacher_tid IS NOT NULL
		  AND tc.teacher_name IN (SELECT name FROM h)
		ORDER BY tc.sample_count DESC, tc.id ASC
	`)
	if err != nil {
		log.Fatalf("query homonym GPA rows: %v", err)
	}
	for gRows.Next() {
		var r gpaRow
		if err := gRows.Scan(&r.tcID, &r.currentTID, &r.teacherName, &r.courseName, &r.canonicalKey, &r.courseCollege, &r.sampleCount); err != nil {
			gRows.Close()
			log.Fatalf("scan homonym GPA row: %v", err)
		}
		homGPAs = append(homGPAs, r)
	}
	gRows.Close()

	// Preload section ground-truth maps for all relevant canonical keys
	ckSet := make(map[string]bool, len(homGPAs))
	for _, r := range homGPAs {
		ckSet[r.canonicalKey] = true
	}
	ckList := make([]string, 0, len(ckSet))
	for ck := range ckSet {
		ckList = append(ckList, ck)
	}

	type secTruth struct {
		tids     map[int64]bool
		colleges map[string]bool
	}
	truthByKey := make(map[string]*secTruth, len(homGPAs)) // key = canonicalKey + "|" + teacherName
	if len(ckList) > 0 {
		stRows, err := pool.Query(ctx, `
			SELECT cs.canonical_key, cs.college, cs.teacher_names, cs.teacher_tids
			FROM course_sections cs
			WHERE cs.canonical_key = ANY($1)
		`, ckList)
		if err != nil {
			log.Fatalf("query section ground truth: %v", err)
		}
		for stRows.Next() {
			var ck, col string
			var names []string
			var tids []int64
			if err := stRows.Scan(&ck, &col, &names, &tids); err != nil {
				stRows.Close()
				log.Fatalf("scan section truth: %v", err)
			}
			for _, tn := range names {
				k := ck + "|" + tn
				st := truthByKey[k]
				if st == nil {
					st = &secTruth{tids: make(map[int64]bool), colleges: make(map[string]bool)}
					truthByKey[k] = st
				}
				if col != "" {
					st.colleges[col] = true
				}
			}
			for _, tid := range tids {
				t := idx.byTID[tid]
				if t == nil {
					continue
				}
				k := ck + "|" + t.Name
				st := truthByKey[k]
				if st == nil {
					st = &secTruth{tids: make(map[int64]bool), colleges: make(map[string]bool)}
					truthByKey[k] = st
				}
				st.tids[tid] = true
			}
		}
		stRows.Close()
	}

	type gpaReassign struct {
		tcID        int64
		teacherName string
		courseName  string
		sampleCount int
		oldTID      int64
		newTID      int64
		tier        string
	}
	var reassigns []gpaReassign
	tier1Cnt, tier2Cnt, tier3Cnt, alreadyRight, ambiguousCnt := 0, 0, 0, 0, 0

	matchByColleges := func(name string, colleges map[string]bool) int64 {
		mk := normalize.TeacherMatchKey(name)
		list := idx.byMK[mk]
		if len(list) <= 1 {
			return 0
		}
		matched := make(map[int64]bool)
		for col := range colleges {
			if t := idx.resolve(name, col); t != nil {
				matched[t.TID] = true
			}
		}
		if len(matched) == 1 {
			for tid := range matched {
				return tid
			}
		}
		return 0
	}

	for _, r := range homGPAs {
		st := truthByKey[r.canonicalKey+"|"+r.teacherName]
		var targetTID int64
		var tier string

		// Tier 1: exact unique tid from linked course_sections
		if st != nil && len(st.tids) == 1 {
			for tid := range st.tids {
				targetTID = tid
				tier = "T1-section-tid"
			}
		} else if st != nil && len(st.tids) == 0 && len(st.colleges) > 0 {
			// Tier 2: unique homonym match via section college(s)
			if tid := matchByColleges(r.teacherName, st.colleges); tid > 0 {
				targetTID = tid
				tier = "T2-section-college"
			}
		} else if (st == nil || (len(st.tids) == 0 && len(st.colleges) == 0)) && r.courseCollege != "" {
			// Tier 3: fallback via courses.college ONLY when current tid doesn't match and exactly 1 other homonym matches
			cur := idx.byTID[r.currentTID]
			cFam := normalize.CollegeFamily(r.courseCollege)
			if cur != nil && normalize.CollegeFamily(cur.College) != cFam {
				if tid := matchByColleges(r.teacherName, map[string]bool{r.courseCollege: true}); tid > 0 {
					targetTID = tid
					tier = "T3-course-college"
				}
			}
		}

		if targetTID == 0 {
			ambiguousCnt++
			continue
		}
		if targetTID == r.currentTID {
			alreadyRight++
			continue
		}
		switch tier {
		case "T1-section-tid":
			tier1Cnt++
		case "T2-section-college":
			tier2Cnt++
		case "T3-course-college":
			tier3Cnt++
		}
		reassigns = append(reassigns, gpaReassign{
			tcID:        r.tcID,
			teacherName: r.teacherName,
			courseName:  r.courseName,
			sampleCount: r.sampleCount,
			oldTID:      r.currentTID,
			newTID:      targetTID,
			tier:        tier,
		})
	}

	fmt.Printf("  Homonym GPA rows audited: %d\n", len(homGPAs))
	fmt.Printf("    Already correct:        %d\n", alreadyRight)
	fmt.Printf("    To re-attribute:        %d (T1=%d, T2=%d, T3=%d)\n", len(reassigns), tier1Cnt, tier2Cnt, tier3Cnt)
	fmt.Printf("    Left untouched (ambig): %d\n", ambiguousCnt)
	for i, ra := range reassigns {
		if i >= 20 {
			fmt.Printf("    ... and %d more\n", len(reassigns)-20)
			break
		}
		oldT := idx.byTID[ra.oldTID]
		newT := idx.byTID[ra.newTID]
		oldCol, newCol := "", ""
		if oldT != nil {
			oldCol = oldT.College
		}
		if newT != nil {
			newCol = newT.College
		}
		fmt.Printf("    [%s] %s《%s》(%d人): %d(%s) -> %d(%s)\n",
			ra.tier, ra.teacherName, ra.courseName, ra.sampleCount, ra.oldTID, oldCol, ra.newTID, newCol)
	}

	if !dryRun && len(reassigns) > 0 {
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin gpa reattribution tx: %v", err)
		}
		batch := &pgx.Batch{}
		for _, ra := range reassigns {
			batch.Queue(`UPDATE teacher_courses SET teacher_tid = $2, updated_at = now() WHERE id = $1`, ra.tcID, ra.newTID)
		}
		br := tx.SendBatch(ctx, batch)
		for range reassigns {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				log.Fatalf("reattribute gpa: %v", err)
			}
		}
		if err := br.Close(); err != nil {
			_ = tx.Rollback(ctx)
			log.Fatalf("close gpa batch: %v", err)
		}

		// Delete redundant zero-GPA catalog teacher_courses rows that now duplicate a real GPA row on (teacher_tid, canonical_key).
		tag, err := tx.Exec(ctx, `
			DELETE FROM teacher_courses tc
			USING courses c
			WHERE tc.course_id = c.id
			  AND tc.teacher_tid IS NOT NULL
			  AND tc.source = 'catalog'
			  AND tc.sample_count = 0
			  AND EXISTS (
				SELECT 1 FROM teacher_courses tc2
				JOIN courses c2 ON c2.id = tc2.course_id
				WHERE tc2.teacher_tid = tc.teacher_tid
				  AND tc2.id <> tc.id
				  AND COALESCE(NULLIF(c2.canonical_key, ''), c2.name) = COALESCE(NULLIF(c.canonical_key, ''), c.name)
				  AND (tc2.sample_count > 0 OR tc2.id < tc.id)
			  )
		`)
		if err != nil {
			_ = tx.Rollback(ctx)
			log.Fatalf("dedup catalog teacher_courses: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit gpa reattribution: %v", err)
		}
		fmt.Printf("  Re-attributed %d GPA rows and cleaned %d redundant N/A catalog links\n", len(reassigns), tag.RowsAffected())
	}

	if !dryRun {
		rep, err := db.BackfillNormalization(ctx)
		if err != nil {
			log.Fatalf("final BackfillNormalization: %v", err)
		}
		fmt.Printf("\n[Final BackfillNormalization] courses=%d teachers=%d linked_tc=%d merged_tc=%d\n",
			rep.CoursesUpdated, rep.TeachersUpdated, rep.TeacherCoursesLink, rep.TeacherCoursesMerge)
	}

	fmt.Printf("\n=== Done in %s ===\n", time.Since(start).Round(time.Millisecond))
}
