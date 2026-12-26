package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/security"
	"chalaoshi-backend/internal/upstream"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("already exists")
)

type Store struct {
	pool    *pgxpool.Pool
	aliases aliasCache
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// readTimeout is the upper bound for a single read-path call into PostgreSQL. It is applied on top
// of whatever deadline the caller already has (the earlier one wins), so a stalled database can
// never pin a request, a pool connection or a cache singleflight for longer than this.
const readTimeout = 10 * time.Second

func readCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, readTimeout)
}

// aliasCache keeps the (tiny) teacher_aliases table in memory. Aliases are only written by the
// startup merge, so a short TTL is plenty and spares every page/API request a DB round trip.
type aliasCache struct {
	mu      sync.RWMutex
	m       map[int64]int64
	loaded  time.Time
	retryAt time.Time
}

const aliasTTL = 60 * time.Second

func (s *Store) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return s.pool.Ping(ctx)
}

func (s *Store) Migrate(ctx context.Context, sqlText string) error {
	_, err := s.pool.Exec(ctx, sqlText)
	return err
}

// --- Helpers for GPA & formatting ---

var reGPANums = regexp.MustCompile(`(\d+(?:\.\d+)?)(?:\s*[±+-]\s*(\d+(?:\.\d+)?))?`)
var reDigits = regexp.MustCompile(`\d+`)

func parseGPAParts(raw string) (mean *float64, std *float64) {
	m := reGPANums.FindStringSubmatch(raw)
	if len(m) < 2 {
		return nil, nil
	}
	if v, err := strconv.ParseFloat(m[1], 64); err == nil && v >= 0 && v <= 5.0 {
		mean = &v
	}
	if len(m) >= 3 && m[2] != "" {
		if v, err := strconv.ParseFloat(m[2], 64); err == nil && v >= 0 && v <= 5.0 {
			std = &v
		}
	}
	return mean, std
}

func parseSampleCount(raw string) int {
	if s := reDigits.FindString(raw); s != "" {
		n, _ := strconv.Atoi(s)
		return n
	}
	return 0
}

func formatScore(v *float64) string {
	if v == nil || math.IsNaN(*v) {
		return "N/A"
	}
	return fmt.Sprintf("%.2f", *v)
}

func formatRollCall(v *float64) string {
	if v == nil || math.IsNaN(*v) {
		return "数据不足"
	}
	return fmt.Sprintf("%.1f%%", *v)
}

func computeEffective(
	upScore *float64, upCount int, upRollCall *float64, upComments int,
	locScoreSum float64, locCount int, locRollYes, locRollNo int, locComments int,
) (effScore *float64, effCount int, effRollCall *float64, effComments int) {
	effCount = upCount + locCount
	if upScore != nil && upCount > 0 && locCount > 0 {
		v := (*upScore*float64(upCount) + locScoreSum) / float64(upCount+locCount)
		effScore = &v
	} else if upScore != nil && upCount > 0 {
		v := *upScore
		effScore = &v
	} else if upScore != nil && locCount == 0 {
		v := *upScore
		effScore = &v
	} else if locCount > 0 {
		v := locScoreSum / float64(locCount)
		effScore = &v
	}

	locRollTotal := locRollYes + locRollNo
	if upRollCall != nil && locRollTotal > 0 {
		// Weight upstream baseline smoothly using max(upCount/2, 10)
		baseWeight := math.Max(float64(upCount)/2.0, 10.0)
		yesWeighted := (*upRollCall/100.0)*baseWeight + float64(locRollYes)
		v := (yesWeighted / (baseWeight + float64(locRollTotal))) * 100.0
		effRollCall = &v
	} else if upRollCall != nil {
		v := *upRollCall
		effRollCall = &v
	} else if locRollTotal > 0 {
		v := (float64(locRollYes) / float64(locRollTotal)) * 100.0
		effRollCall = &v
	}

	effComments = upComments + locComments
	return
}

// --- Upstream Persistence (Sync Write Paths) ---

func (s *Store) UpsertTeacherHit(ctx context.Context, hit upstream.TeacherHit) error {
	if isTeacherAlias(ctx, s.pool, hit.TID) {
		return nil
	}
	py, ini := security.NamePinyin(hit.Name)
	mk := normalize.TeacherMatchKey(hit.Name)
	dsp := normalize.TeacherDisplayName(hit.Name)
	var score *float64
	if hit.Score != "" && hit.Score != "N/A" {
		if v, err := strconv.ParseFloat(hit.Score, 64); err == nil {
			score = &v
		}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO teachers (tid, name, match_key, display_name, name_pinyin, name_initials, college, source, upstream_score, effective_score)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'upstream', $8, $8)
		ON CONFLICT (tid) DO UPDATE SET
			name = COALESCE(NULLIF(EXCLUDED.name, ''), teachers.name),
			match_key = COALESCE(NULLIF(EXCLUDED.match_key, ''), teachers.match_key),
			display_name = COALESCE(NULLIF(EXCLUDED.display_name, ''), teachers.display_name),
			name_pinyin = COALESCE(NULLIF(EXCLUDED.name_pinyin, ''), teachers.name_pinyin),
			name_initials = COALESCE(NULLIF(EXCLUDED.name_initials, ''), teachers.name_initials),
			college = COALESCE(NULLIF(EXCLUDED.college, ''), teachers.college),
			upstream_score = COALESCE(EXCLUDED.upstream_score, teachers.upstream_score),
			effective_score = COALESCE(teachers.effective_score, EXCLUDED.effective_score),
			updated_at = now()
	`, hit.TID, hit.Name, mk, dsp, py, ini, hit.College, score)
	return err
}

func (s *Store) UpsertTeacherDetail(ctx context.Context, d *upstream.TeacherDetail) error {
	if isTeacherAlias(ctx, s.pool, d.TID) {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	py, ini := security.NamePinyin(d.Name)
	tMatchKey := normalize.TeacherMatchKey(d.Name)
	tDisplay := normalize.TeacherDisplayName(d.Name)
	var upScore *float64
	if d.Score != "" && d.Score != "N/A" {
		if v, pErr := strconv.ParseFloat(d.Score, 64); pErr == nil {
			upScore = &v
		}
	}

	// Read existing local deltas if any
	var locScoreSum float64
	var locCount, locRollYes, locRollNo, locComments int
	err = tx.QueryRow(ctx, `
		SELECT local_score_sum, local_rating_count, local_roll_call_yes, local_roll_call_no, local_comment_count
		FROM teachers WHERE tid = $1
	`, d.TID).Scan(&locScoreSum, &locCount, &locRollYes, &locRollNo, &locComments)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	effScore, effCount, effRollCall, effComments := computeEffective(
		upScore, d.RatingCount, d.RollCallRate, d.CommentCount,
		locScoreSum, locCount, locRollYes, locRollNo, locComments,
	)

	_, err = tx.Exec(ctx, `
		INSERT INTO teachers (
			tid, name, match_key, display_name, name_pinyin, name_initials, college, source,
			upstream_score, upstream_rating_count, upstream_roll_call_rate, upstream_comment_count,
			effective_score, effective_rating_count, effective_roll_call_rate, effective_comment_count,
			detail_synced, last_synced_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, 'upstream',
			$8, $9, $10, $11,
			$12, $13, $14, $15,
			TRUE, now(), now()
		)
		ON CONFLICT (tid) DO UPDATE SET
			name = EXCLUDED.name,
			match_key = EXCLUDED.match_key,
			display_name = EXCLUDED.display_name,
			name_pinyin = EXCLUDED.name_pinyin,
			name_initials = EXCLUDED.name_initials,
			college = COALESCE(NULLIF(EXCLUDED.college, ''), teachers.college),
			upstream_score = EXCLUDED.upstream_score,
			upstream_rating_count = EXCLUDED.upstream_rating_count,
			upstream_roll_call_rate = EXCLUDED.upstream_roll_call_rate,
			upstream_comment_count = GREATEST(EXCLUDED.upstream_comment_count, teachers.upstream_comment_count),
			effective_score = EXCLUDED.effective_score,
			effective_rating_count = EXCLUDED.effective_rating_count,
			effective_roll_call_rate = EXCLUDED.effective_roll_call_rate,
			effective_comment_count = GREATEST(EXCLUDED.effective_comment_count, teachers.effective_comment_count),
			detail_synced = TRUE,
			last_synced_at = now(),
			updated_at = now()
	`, d.TID, d.Name, tMatchKey, tDisplay, py, ini, d.College,
		upScore, d.RatingCount, d.RollCallRate, d.CommentCount,
		effScore, effCount, effRollCall, effComments)
	if err != nil {
		return err
	}

	// Upsert courses & link teacher_courses
	for _, c := range d.Courses {
		cName := strings.TrimSpace(c.Name)
		if cName == "" {
			continue
		}
		cKey := normalize.CourseCanonicalKey(cName)
		cDsp := normalize.CourseDisplayName(cName)
		var courseID int64
		err = tx.QueryRow(ctx, `
			INSERT INTO courses (name, canonical_key, display_name, source) VALUES ($1, $2, $3, 'upstream')
			ON CONFLICT (name) DO UPDATE SET
				canonical_key = EXCLUDED.canonical_key,
				display_name = EXCLUDED.display_name,
				updated_at = now()
			RETURNING id
		`, cName, cKey, cDsp).Scan(&courseID)
		if err != nil {
			return err
		}
		mean, std := parseGPAParts(c.GPA)
		cnt := parseSampleCount(c.Count)
		_, err = tx.Exec(ctx, `
			INSERT INTO teacher_courses (
				teacher_tid, teacher_name, course_id, course_name,
				gpa_text, gpa_mean, gpa_std, sample_count_text, sample_count,
				upstream_gpa_mean, upstream_sample_count, source, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $6, $9, 'upstream', now())
			ON CONFLICT (course_name, teacher_name) DO UPDATE SET
				teacher_tid = COALESCE(EXCLUDED.teacher_tid, teacher_courses.teacher_tid),
				gpa_text = CASE WHEN EXCLUDED.gpa_text <> '' AND EXCLUDED.gpa_text <> 'N/A' THEN EXCLUDED.gpa_text ELSE teacher_courses.gpa_text END,
				gpa_mean = COALESCE(EXCLUDED.gpa_mean, teacher_courses.gpa_mean),
				gpa_std = COALESCE(EXCLUDED.gpa_std, teacher_courses.gpa_std),
				sample_count_text = CASE WHEN EXCLUDED.sample_count_text <> '' THEN EXCLUDED.sample_count_text ELSE teacher_courses.sample_count_text END,
				sample_count = GREATEST(EXCLUDED.sample_count, teacher_courses.sample_count),
				upstream_gpa_mean = COALESCE(EXCLUDED.upstream_gpa_mean, teacher_courses.upstream_gpa_mean),
				upstream_sample_count = GREATEST(EXCLUDED.upstream_sample_count, teacher_courses.upstream_sample_count),
				updated_at = now()
		`, d.TID, d.Name, courseID, cName, c.GPA, mean, std, c.Count, cnt)
		if err != nil {
			return err
		}
	}

	// Auto-link any previously unlinked teacher_courses rows matching this teacher's exact name
	_, _ = tx.Exec(ctx, `
		UPDATE teacher_courses SET teacher_tid = $1 WHERE teacher_name = $2 AND teacher_tid IS NULL
	`, d.TID, d.Name)

	return tx.Commit(ctx)
}

func parseUpstreamDate(dateStr string) time.Time {
	if t, err := time.Parse("2006.01.02", strings.TrimSpace(dateStr)); err == nil {
		return t
	}
	return time.Now()
}

func (s *Store) UpsertUpstreamComments(ctx context.Context, tid int64, items []upstream.Comment) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	for _, c := range items {
		if strings.TrimSpace(c.Content) == "" || c.UpstreamID == "" {
			continue
		}
		pubAt := parseUpstreamDate(c.Date)
		dateStr := strings.TrimSpace(c.Date)
		if dateStr == "" {
			dateStr = pubAt.Format("2006.01.02")
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO comments (
				tid, source, upstream_id, content, upstream_likes, published_at, published_date
			) VALUES ($1, 'upstream', $2, $3, $4, $5, $6)
			ON CONFLICT (upstream_id) WHERE upstream_id IS NOT NULL DO UPDATE SET
				upstream_likes = EXCLUDED.upstream_likes,
				content = EXCLUDED.content
		`, tid, c.UpstreamID, c.Content, c.Likes, pubAt, dateStr)
		if err != nil {
			return err
		}
	}

	// Update counts and mark comments_synced
	_, err = tx.Exec(ctx, `
		UPDATE teachers SET
			comments_synced = TRUE,
			upstream_comment_count = GREATEST(upstream_comment_count, (
				SELECT COUNT(*) FROM comments WHERE tid = $1 AND source = 'upstream' AND status = 'visible'
			)),
			effective_comment_count = GREATEST(effective_comment_count, (
				SELECT COUNT(*) FROM comments WHERE tid = $1 AND status = 'visible'
			)),
			last_synced_at = now(),
			updated_at = now()
		WHERE tid = $1
	`, tid)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) UpsertCourseGPARows(ctx context.Context, courseName string, rows []upstream.GPARow) error {
	courseName = strings.TrimSpace(courseName)
	if courseName == "" {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	cKey := normalize.CourseCanonicalKey(courseName)
	cDsp := normalize.CourseDisplayName(courseName)
	var courseID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO courses (name, canonical_key, display_name, source, gpa_synced, last_synced_at)
		VALUES ($1, $2, $3, 'upstream', TRUE, now())
		ON CONFLICT (name) DO UPDATE SET
			canonical_key = EXCLUDED.canonical_key,
			display_name = EXCLUDED.display_name,
			gpa_synced = TRUE,
			last_synced_at = now(),
			updated_at = now()
		RETURNING id
	`, courseName, cKey, cDsp).Scan(&courseID)
	if err != nil {
		return err
	}

	for _, r := range rows {
		tName := strings.TrimSpace(r.Teacher)
		if tName == "" {
			continue
		}
		matchedTID := lookupTeacherTID(ctx, tx, tName)
		mean, std := parseGPAParts(r.GPA)
		cnt := parseSampleCount(r.Count)
		// If this teacher already has a companion row for the same course (e.g. spaced name from /t/:tid/
		// missing ±std), enrich that row instead of inserting a duplicate spaceless-name row.
		if matchedTID != nil {
			var existingID int64
			var exMean, exStd *float64
			var exCnt int
			if qErr := tx.QueryRow(ctx, `
				SELECT id, gpa_mean, gpa_std, sample_count
				FROM teacher_courses
				WHERE course_id = $1 AND teacher_tid = $2 AND teacher_name <> $3
				ORDER BY id ASC LIMIT 1
			`, courseID, *matchedTID, tName).Scan(&existingID, &exMean, &exStd, &exCnt); qErr == nil {
				meanOK := exMean == nil || mean == nil || math.Abs(*exMean-*mean) <= 0.005
				cntOK := exCnt == 0 || cnt == 0 || exCnt == cnt
				if meanOK && cntOK {
					_, err = tx.Exec(ctx, `
						UPDATE teacher_courses SET
							gpa_text = CASE WHEN ($2::double precision IS NOT NULL AND gpa_std IS NULL) OR gpa_text IN ('', 'N/A') THEN $3 ELSE gpa_text END,
							gpa_mean = COALESCE(gpa_mean, $4),
							gpa_std = COALESCE(gpa_std, $2),
							sample_count_text = CASE WHEN $5 > sample_count OR sample_count_text = '' THEN $6 ELSE sample_count_text END,
							sample_count = GREATEST(sample_count, $5),
							updated_at = now()
						WHERE id = $1
					`, existingID, std, r.GPA, mean, cnt, r.Count)
					if err != nil {
						return err
					}
					continue
				}
			}
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO teacher_courses (
				teacher_tid, teacher_name, course_id, course_name,
				gpa_text, gpa_mean, gpa_std, sample_count_text, sample_count,
				upstream_gpa_mean, upstream_sample_count, source, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $6, $9, 'upstream', now())
			ON CONFLICT (course_name, teacher_name) DO UPDATE SET
				teacher_tid = COALESCE(teacher_courses.teacher_tid, EXCLUDED.teacher_tid),
				gpa_text = CASE WHEN EXCLUDED.gpa_text <> '' AND EXCLUDED.gpa_text <> 'N/A' THEN EXCLUDED.gpa_text ELSE teacher_courses.gpa_text END,
				gpa_mean = COALESCE(EXCLUDED.gpa_mean, teacher_courses.gpa_mean),
				gpa_std = COALESCE(EXCLUDED.gpa_std, teacher_courses.gpa_std),
				sample_count_text = CASE WHEN EXCLUDED.sample_count_text <> '' THEN EXCLUDED.sample_count_text ELSE teacher_courses.sample_count_text END,
				sample_count = GREATEST(EXCLUDED.sample_count, teacher_courses.sample_count),
				upstream_gpa_mean = COALESCE(EXCLUDED.upstream_gpa_mean, teacher_courses.upstream_gpa_mean),
				upstream_sample_count = GREATEST(EXCLUDED.upstream_sample_count, teacher_courses.upstream_sample_count),
				updated_at = now()
		`, matchedTID, tName, courseID, courseName, r.GPA, mean, std, r.Count, cnt)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// --- Read Queries ---

func (s *Store) SearchTeachers(ctx context.Context, f SearchFilter) ([]TeacherHit, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 30
	}
	q := strings.TrimSpace(f.Query)
	qLower := strings.ToLower(q)

	var where []string
	var args []any
	argIdx := 1

	if q != "" {
		where = append(where, fmt.Sprintf(`(
			name ILIKE $%d OR name_pinyin ILIKE $%d OR name_initials ILIKE $%d OR college ILIKE $%d
			OR similarity(name, $%d) > 0.25 OR similarity(name_pinyin, $%d) > 0.35
		)`, argIdx, argIdx, argIdx, argIdx, argIdx+1, argIdx+2))
		args = append(args, "%"+q+"%", q, qLower)
		argIdx += 3
	}
	if f.College != "" {
		where = append(where, fmt.Sprintf("college = $%d", argIdx))
		args = append(args, f.College)
		argIdx++
	}
	if f.MinScore > 0 {
		where = append(where, fmt.Sprintf("effective_score >= $%d", argIdx))
		args = append(args, f.MinScore)
		argIdx++
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	orderSQL := "ORDER BY effective_rating_count DESC, effective_score DESC NULLS LAST, tid ASC"
	switch f.Sort {
	case "score_desc":
		orderSQL = "ORDER BY effective_score DESC NULLS LAST, effective_rating_count DESC"
	case "score_asc":
		orderSQL = "ORDER BY effective_score ASC NULLS LAST, effective_rating_count DESC"
	case "comments_desc":
		orderSQL = "ORDER BY effective_comment_count DESC, effective_rating_count DESC"
	case "ratings_desc":
		orderSQL = "ORDER BY effective_rating_count DESC, effective_score DESC NULLS LAST"
	default:
		if q != "" {
			orderSQL = `ORDER BY
				CASE
					WHEN name = $2 THEN 0
					WHEN name ILIKE $2 || '%' THEN 1
					WHEN name_pinyin = $3 OR name_initials = $3 THEN 2
					WHEN name_pinyin ILIKE $3 || '%' OR name_initials ILIKE $3 || '%' THEN 3
					WHEN name ILIKE $1 THEN 4
					ELSE 5
				END ASC,
				effective_rating_count DESC,
				effective_score DESC NULLS LAST`
		}
	}

	sqlStr := fmt.Sprintf(`
		SELECT
			t.tid, COALESCE(NULLIF(t.display_name, ''), t.name) AS name, t.name_pinyin, t.college, t.title,
			t.effective_score, t.effective_rating_count, t.effective_comment_count, t.effective_roll_call_rate, t.source,
			COALESCE((
				SELECT array_agg(c.dname)
				FROM (
					SELECT COALESCE(NULLIF(co.display_name, ''), tc.course_name) AS dname,
						MAX(tc.sample_count) AS max_n,
						MAX(tc.gpa_mean) AS max_g
					FROM teacher_courses tc
					LEFT JOIN courses co ON co.id = tc.course_id
					WHERE tc.teacher_tid = t.tid
					GROUP BY dname
					ORDER BY max_n DESC, max_g DESC NULLS LAST
					LIMIT 2
				) c
			), '{}') AS top_courses
		FROM teachers t
		%s
		%s
		LIMIT $%d OFFSET $%d
	`, whereSQL, orderSQL, argIdx, argIdx+1)
	args = append(args, f.Limit, f.Offset)

	rows, err := s.pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]TeacherHit, 0)
	for rows.Next() {
		var tid int64
		var name, py, college, title, source string
		var score, rollCall *float64
		var ratingCount, commentCount int
		var topCourses []string
		if err := rows.Scan(&tid, &name, &py, &college, &title, &score, &ratingCount, &commentCount, &rollCall, &source, &topCourses); err != nil {
			return nil, err
		}
		out = append(out, TeacherHit{
			TID:          strconv.FormatInt(tid, 10),
			Name:         name,
			NamePinyin:   py,
			College:      college,
			Title:        title,
			Score:        formatScore(score),
			RatingCount:  ratingCount,
			CommentCount: commentCount,
			RollCallRate: formatRollCall(rollCall),
			TopCourses:   topCourses,
			Source:       source,
		})
	}
	return out, rows.Err()
}

func (s *Store) SearchCourses(ctx context.Context, q string, limit int) ([]CourseHit, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q = strings.TrimSpace(q)
	var rows pgx.Rows
	var err error
	if q == "" {
		rows, err = s.pool.Query(ctx, `
			WITH per_course AS (
				SELECT
					c.id,
					COALESCE(NULLIF(c.canonical_key, ''), c.name) AS ckey,
					COALESCE(NULLIF(c.display_name, ''), c.name) AS dname,
					c.code,
					c.old_code,
					c.college,
					c.credits,
					c.weekly_hours,
					c.category,
					c.general_group,
					c.general_badge,
					COALESCE(c.cert_types, '{}') AS cert_types,
					COALESCE(c.program_tags, '{}') AS program_tags,
					c.has_prerequisite,
					c.latest_term,
					c.sub_term,
					c.source,
					COUNT(tc.id) AS tc_cnt,
					SUM(CASE WHEN tc.gpa_mean IS NOT NULL THEN tc.gpa_mean ELSE 0 END) AS gpa_sum,
					COUNT(tc.gpa_mean) AS gpa_cnt
				FROM courses c
				LEFT JOIN teacher_courses tc ON tc.course_id = c.id
				WHERE COALESCE(NULLIF(c.display_name, ''), c.name) NOT SIMILAR TO '%(毕业论文|毕业设计|毕业实习|专业实习|生产实习|认知实习|社会实践|社会调查|读书报告|科研训练|暑期实践|军训)%'
				GROUP BY c.id
			),
			grouped AS (
				SELECT
					(ARRAY_AGG(id ORDER BY tc_cnt DESC, id ASC))[1] AS id,
					(ARRAY_AGG(dname ORDER BY tc_cnt DESC, id ASC))[1] AS name,
					COALESCE(MAX(NULLIF(code, '')), '') AS code,
					COALESCE(MAX(NULLIF(old_code, '')), '') AS old_code,
					COALESCE(MAX(NULLIF(college, '')), '') AS college,
					MAX(credits) AS credits,
					COALESCE(MAX(NULLIF(weekly_hours, '')), '') AS weekly_hours,
					COALESCE(MAX(NULLIF(category, '')), '') AS category,
					COALESCE(MAX(NULLIF(general_group, '')), '') AS general_group,
					COALESCE(MAX(NULLIF(general_badge, '')), '') AS general_badge,
					COALESCE(string_to_array(MAX(NULLIF(array_to_string(cert_types, ','), '')), ','), '{}'::text[]) AS cert_types,
					COALESCE(string_to_array(MAX(NULLIF(array_to_string(program_tags, ','), '')), ','), '{}'::text[]) AS program_tags,
					BOOL_OR(has_prerequisite) AS has_prerequisite,
					COALESCE(MAX(NULLIF(latest_term, '')), '') AS latest_term,
					COALESCE(MAX(NULLIF(sub_term, '')), '') AS sub_term,
					(ARRAY_AGG(source ORDER BY tc_cnt DESC, id ASC))[1] AS source,
					SUM(tc_cnt)::int AS teacher_count,
					SUM(gpa_cnt)::int AS gpa_teacher_count,
					COUNT(*)::int AS variant_count,
					CASE WHEN SUM(gpa_cnt) > 0 THEN SUM(gpa_sum) / SUM(gpa_cnt) ELSE NULL END AS avg_gpa
				FROM per_course
				GROUP BY ckey
				HAVING SUM(gpa_cnt) > 0
			)
			SELECT id, name, code, old_code, college, credits, weekly_hours, category,
			       general_group, general_badge, cert_types, program_tags, has_prerequisite,
			       latest_term, sub_term, source, teacher_count, variant_count, avg_gpa
			FROM grouped
			ORDER BY gpa_teacher_count DESC, teacher_count DESC, id ASC
			LIMIT $1
		`, limit)
	} else {
		qKey := normalize.CourseCanonicalKey(q)
		qDsp := normalize.CourseDisplayName(q)
		rows, err = s.pool.Query(ctx, `
			WITH matched AS (
				SELECT
					c.id,
					COALESCE(NULLIF(c.canonical_key, ''), c.name) AS ckey,
					COALESCE(NULLIF(c.display_name, ''), c.name) AS dname,
					c.code,
					c.old_code,
					c.college,
					c.credits,
					c.weekly_hours,
					c.category,
					c.general_group,
					c.general_badge,
					COALESCE(c.cert_types, '{}') AS cert_types,
					COALESCE(c.program_tags, '{}') AS program_tags,
					c.has_prerequisite,
					c.latest_term,
					c.sub_term,
					c.source,
					COUNT(tc.id) AS tc_cnt,
					SUM(CASE WHEN tc.gpa_mean IS NOT NULL THEN tc.gpa_mean ELSE 0 END) AS gpa_sum,
					COUNT(tc.gpa_mean) AS gpa_cnt
				FROM courses c
				LEFT JOIN teacher_courses tc ON tc.course_id = c.id
				WHERE ($1 <> '' AND (c.canonical_key ILIKE $2 OR similarity(c.canonical_key, $1) > 0.2))
				   OR c.display_name ILIKE $3
				   OR c.name ILIKE $3
				   OR c.code ILIKE $3
				   OR c.old_code ILIKE $3
				   OR UPPER($4) = ANY(c.all_codes)
				   OR c.college ILIKE $3
				   OR c.general_group ILIKE $3
				   OR similarity(c.display_name, $4) > 0.2
				GROUP BY c.id
			),
			grouped AS (
				SELECT
					ckey,
					(ARRAY_AGG(id ORDER BY tc_cnt DESC, id ASC))[1] AS id,
					(ARRAY_AGG(dname ORDER BY tc_cnt DESC, id ASC))[1] AS name,
					COALESCE(MAX(NULLIF(code, '')), '') AS code,
					COALESCE(MAX(NULLIF(old_code, '')), '') AS old_code,
					COALESCE(MAX(NULLIF(college, '')), '') AS college,
					MAX(credits) AS credits,
					COALESCE(MAX(NULLIF(weekly_hours, '')), '') AS weekly_hours,
					COALESCE(MAX(NULLIF(category, '')), '') AS category,
					COALESCE(MAX(NULLIF(general_group, '')), '') AS general_group,
					COALESCE(MAX(NULLIF(general_badge, '')), '') AS general_badge,
					COALESCE(string_to_array(MAX(NULLIF(array_to_string(cert_types, ','), '')), ','), '{}'::text[]) AS cert_types,
					COALESCE(string_to_array(MAX(NULLIF(array_to_string(program_tags, ','), '')), ','), '{}'::text[]) AS program_tags,
					BOOL_OR(has_prerequisite) AS has_prerequisite,
					COALESCE(MAX(NULLIF(latest_term, '')), '') AS latest_term,
					COALESCE(MAX(NULLIF(sub_term, '')), '') AS sub_term,
					(ARRAY_AGG(source ORDER BY tc_cnt DESC, id ASC))[1] AS source,
					SUM(tc_cnt)::int AS teacher_count,
					COUNT(*)::int AS variant_count,
					CASE WHEN SUM(gpa_cnt) > 0 THEN SUM(gpa_sum) / SUM(gpa_cnt) ELSE NULL END AS avg_gpa
				FROM matched
				GROUP BY ckey
			)
			SELECT id, name, code, old_code, college, credits, weekly_hours, category,
			       general_group, general_badge, cert_types, program_tags, has_prerequisite,
			       latest_term, sub_term, source, teacher_count, variant_count, avg_gpa
			FROM grouped
			ORDER BY
				CASE
					WHEN UPPER(code) = UPPER($4) OR UPPER(old_code) = UPPER($4) THEN 0
					WHEN $1 <> '' AND ckey = $1 THEN 0
					WHEN $1 <> '' AND ckey LIKE $1 || '%' THEN 1
					WHEN name ILIKE $4 || '%' THEN 2
					ELSE 3
				END,
				teacher_count DESC,
				name ASC
			LIMIT $5
		`, qKey, "%"+qKey+"%", "%"+q+"%", qDsp, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CourseHit, 0)
	for rows.Next() {
		var h CourseHit
		if err := rows.Scan(
			&h.ID, &h.Name, &h.Code, &h.OldCode, &h.College, &h.Credits, &h.WeeklyHours,
			&h.Category, &h.GeneralGroup, &h.GeneralBadge, &h.CertTypes, &h.ProgramTags,
			&h.HasPrerequisite, &h.LatestTerm, &h.SubTerm,
			&h.Source, &h.TeacherCount, &h.VariantCount, &h.AvgGPA,
		); err != nil {
			return nil, err
		}
		if len(h.CertTypes) == 0 {
			h.CertTypes = nil
		}
		if len(h.ProgramTags) == 0 {
			h.ProgramTags = nil
		}
		if h.VariantCount <= 1 {
			h.VariantCount = 0
		}
		if h.AvgGPA != nil {
			v := math.Round(*h.AvgGPA*100) / 100
			h.AvgGPA = &v
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) GetTeacherDetail(ctx context.Context, tid int64, viewerHash string) (*TeacherDetailV2, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	var (
		name, rawName, namePinyin, college, source string
		title, department, email, office, res, bio string
		upScore, upRollCall                        *float64
		upCount, upComments                        int
		locScoreSum                                float64
		locCount, locRollYes                       int
		locRollNo, locComms                        int
		effScore, effRollCall                      *float64
		effCount, effComments                      int
		viewCount                                  int64
		detailSynced                               bool
		commentsSynced                             bool
		lastSyncedAt                               *time.Time
	)

	err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(NULLIF(display_name, ''), name), name, name_pinyin, college, source,
			title, department, email, office, research_areas, bio,
			upstream_score, upstream_rating_count, upstream_roll_call_rate, upstream_comment_count,
			local_score_sum, local_rating_count, local_roll_call_yes, local_roll_call_no, local_comment_count,
			effective_score, effective_rating_count, effective_roll_call_rate, effective_comment_count,
			view_count, detail_synced, comments_synced, last_synced_at
		FROM teachers WHERE tid = $1
	`, tid).Scan(
		&name, &rawName, &namePinyin, &college, &source,
		&title, &department, &email, &office, &res, &bio,
		&upScore, &upCount, &upRollCall, &upComments,
		&locScoreSum, &locCount, &locRollYes, &locRollNo, &locComms,
		&effScore, &effCount, &effRollCall, &effComments,
		&viewCount, &detailSynced, &commentsSynced, &lastSyncedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	var locScore *float64
	if locCount > 0 {
		v := math.Round((locScoreSum/float64(locCount))*100) / 100
		locScore = &v
	}

	// Courses taught by this teacher. Sub-query failures are returned (not swallowed) so a
	// timed-out/partial detail is never cached as if it were complete.
	courses := make([]CourseGPA, 0)
	cRows, err := s.pool.Query(ctx, `
		SELECT
			COALESCE(NULLIF(c.display_name, ''), tc.course_name),
			COALESCE(c.code, ''),
			COALESCE(c.college, ''),
			c.credits,
			COALESCE(c.category, ''),
			COALESCE(c.cert_types, '{}'),
			tc.gpa_text, tc.gpa_mean, tc.gpa_std, tc.sample_count_text, tc.sample_count, tc.source
		FROM teacher_courses tc
		LEFT JOIN courses c ON c.id = tc.course_id
		WHERE tc.teacher_tid = $1 OR (tc.teacher_tid IS NULL AND tc.teacher_name = $2)
		ORDER BY (tc.gpa_mean IS NOT NULL) DESC, tc.sample_count DESC, tc.gpa_mean DESC NULLS LAST, tc.course_name ASC
	`, tid, rawName)
	if err != nil {
		return nil, err
	}
	for cRows.Next() {
		var cg CourseGPA
		if err := cRows.Scan(
			&cg.Name, &cg.Code, &cg.College, &cg.Credits, &cg.Category, &cg.CertTypes,
			&cg.GPA, &cg.GPAMean, &cg.GPAStd, &cg.Count, &cg.SampleCount, &cg.Source,
		); err != nil {
			cRows.Close()
			return nil, err
		}
		if len(cg.CertTypes) == 0 {
			cg.CertTypes = nil
		}
		courses = append(courses, cg)
	}
	cRows.Close()
	if err := cRows.Err(); err != nil {
		return nil, err
	}

	// Score distribution (1..10) from local ratings
	distMap := make(map[int]int)
	dRows, err := s.pool.Query(ctx, `
		SELECT score, COUNT(*) FROM teacher_ratings
		WHERE tid = $1 AND score IS NOT NULL
		GROUP BY score
	`, tid)
	if err != nil {
		return nil, err
	}
	for dRows.Next() {
		var sc, cnt int
		if err := dRows.Scan(&sc, &cnt); err != nil {
			dRows.Close()
			return nil, err
		}
		distMap[sc] = cnt
	}
	dRows.Close()
	if err := dRows.Err(); err != nil {
		return nil, err
	}
	dist := make([]ScoreBucket, 0, 10)
	for i := 1; i <= 10; i++ {
		dist = append(dist, ScoreBucket{Score: i, Count: distMap[i]})
	}

	// Top tags from comments
	topTags := make([]TagCount, 0)
	tRows, err := s.pool.Query(ctx, `
		SELECT tag, COUNT(*) AS c
		FROM comments, unnest(tags) AS tag
		WHERE tid = $1 AND status = 'visible'
		GROUP BY tag
		ORDER BY c DESC, tag ASC
		LIMIT 10
	`, tid)
	if err != nil {
		return nil, err
	}
	for tRows.Next() {
		var tc TagCount
		if err := tRows.Scan(&tc.Tag, &tc.Count); err != nil {
			tRows.Close()
			return nil, err
		}
		topTags = append(topTags, tc)
	}
	tRows.Close()
	if err := tRows.Err(); err != nil {
		return nil, err
	}

	// Load teacher's official ZJU teaching sections (latest term + full term list)
	secTerms, totalSecs, secs, _ := s.loadTeacherSectionSummary(ctx, tid, "", 60)

	// Attach recent-term tags (current academic year) to teacher's courses so UI highlights active offerings
	if len(courses) > 0 && len(secTerms) > 0 {
		recentMap := make(map[string][]string)
		rRows, rErr := s.pool.Query(ctx, `
			SELECT DISTINCT canonical_key, term_label, term
			FROM course_sections
			WHERE $1 = ANY(teacher_tids) AND term >= '2026-2027-1'
			ORDER BY term DESC
		`, tid)
		if rErr == nil {
			for rRows.Next() {
				var ck, tl, tCode string
				if err := rRows.Scan(&ck, &tl, &tCode); err == nil && ck != "" && tl != "" {
					recentMap[ck] = append(recentMap[ck], tl)
				}
			}
			rRows.Close()
		}
		if len(recentMap) > 0 {
			for i := range courses {
				ck := normalize.CourseCanonicalKey(courses[i].Name)
				if terms, ok := recentMap[ck]; ok {
					courses[i].RecentTerms = terms
				}
			}
		}
	}

	// Viewer's own rating if present
	var vr *ViewerRating
	if viewerHash != "" {
		vr = s.GetViewerRating(ctx, tid, viewerHash)
	}

	return &TeacherDetailV2{
		TID:             strconv.FormatInt(tid, 10),
		Name:            name,
		NamePinyin:      namePinyin,
		College:         college,
		Title:           title,
		Department:      department,
		Email:           email,
		Office:          office,
		ResearchAreas:   res,
		Bio:             bio,
		Source:          source,
		Score:           formatScore(effScore),
		ScoreNum:        effScore,
		RatingCount:     effCount,
		RollCallRate:    formatRollCall(effRollCall),
		RollCallRateNum: effRollCall,
		CommentCount:    effComments,
		ViewCount:       viewCount,
		LastSyncedAt:    lastSyncedAt,
		DetailSynced:    detailSynced,
		CommentsSynced:  commentsSynced,
		Courses:         courses,
		SectionTerms:    secTerms,
		TotalSections:   totalSecs,
		Sections:        secs,
		Breakdown: TeacherBreakdown{
			UpstreamScore:        upScore,
			UpstreamRatingCount:  upCount,
			UpstreamRollCallRate: upRollCall,
			UpstreamCommentCount: upComments,
			LocalScore:           locScore,
			LocalRatingCount:     locCount,
			LocalRollCallYes:     locRollYes,
			LocalRollCallNo:      locRollNo,
			LocalCommentCount:    locComms,
		},
		ScoreDistribution: dist,
		TopTags:           topTags,
		ViewerRating:      vr,
	}, nil
}

// GetViewerRating returns the viewer's own rating for a teacher, or nil when there is none.
func (s *Store) GetViewerRating(ctx context.Context, tid int64, viewerHash string) *ViewerRating {
	if viewerHash == "" {
		return nil
	}
	ctx, cancel := readCtx(ctx)
	defer cancel()
	var sc *int
	var rc int
	if err := s.pool.QueryRow(ctx, `
		SELECT score, roll_call FROM teacher_ratings WHERE tid = $1 AND voter_hash = $2
	`, tid, viewerHash).Scan(&sc, &rc); err != nil {
		return nil
	}
	return &ViewerRating{Score: sc, RollCall: rc}
}

func (s *Store) GetTeacherSyncState(ctx context.Context, tid int64) (commentsSynced bool, lastSyncedAt *time.Time, err error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	err = s.pool.QueryRow(ctx, `
		SELECT comments_synced, last_synced_at
		FROM teachers WHERE tid = $1
	`, tid).Scan(&commentsSynced, &lastSyncedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil, ErrNotFound
	}
	return commentsSynced, lastSyncedAt, err
}

func (s *Store) IncrementTeacherView(ctx context.Context, tid int64) {
	_, _ = s.pool.Exec(ctx, `UPDATE teachers SET view_count = view_count + 1 WHERE tid = $1`, tid)
}

func (s *Store) GetComments(ctx context.Context, f CommentFilter) ([]CommentV2, int, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	where := []string{"c.tid = $1", "c.status = 'visible'"}
	args := []any{f.TID}
	argIdx := 2

	if f.Source == "local" || f.Source == "upstream" {
		where = append(where, fmt.Sprintf("c.source = $%d", argIdx))
		args = append(args, f.Source)
		argIdx++
	}
	if f.CourseName != "" {
		ck := normalize.CourseCanonicalKey(f.CourseName)
		dsp := normalize.CourseDisplayName(f.CourseName)
		if ck != "" {
			where = append(where, fmt.Sprintf(`c.course_name IN (
				SELECT name FROM courses WHERE canonical_key = $%d
				UNION
				SELECT display_name FROM courses WHERE canonical_key = $%d AND display_name <> ''
				UNION VALUES ($%d), ($%d)
			)`, argIdx, argIdx, argIdx+1, argIdx+2))
			args = append(args, ck, f.CourseName, dsp)
			argIdx += 3
		} else {
			where = append(where, fmt.Sprintf("c.course_name = $%d", argIdx))
			args = append(args, f.CourseName)
			argIdx++
		}
	}
	if f.Tag != "" {
		where = append(where, fmt.Sprintf("$%d = ANY(c.tags)", argIdx))
		args = append(args, f.Tag)
		argIdx++
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, fmt.Sprintf("c.content ILIKE $%d", argIdx))
		args = append(args, "%"+q+"%")
		argIdx++
	}

	whereSQL := strings.Join(where, " AND ")

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM comments c WHERE "+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderSQL := "c.published_at DESC, c.id DESC"
	if f.Sort == "rate" {
		orderSQL = "(c.upstream_likes + c.local_likes - c.local_dislikes) DESC, c.published_at DESC, c.id DESC"
	}

	viewerIdx := argIdx
	limitIdx := argIdx + 1
	offsetIdx := argIdx + 2
	queryArgs := append(append([]any{}, args...), f.ViewerHash, f.Limit, f.Offset)

	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT
			c.id, c.tid, c.source, c.course_name, c.content, c.tags,
			c.upstream_likes + c.local_likes AS likes,
			c.local_dislikes AS dislikes,
			c.upstream_likes + c.local_likes - c.local_dislikes AS net_votes,
			c.published_date,
			COALESCE(cv.vote, 0) AS viewer_vote
		FROM comments c
		LEFT JOIN comment_votes cv ON cv.comment_id = c.id AND cv.voter_hash = $%d
		WHERE %s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, viewerIdx, whereSQL, orderSQL, limitIdx, offsetIdx), queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]CommentV2, 0)
	for rows.Next() {
		var c CommentV2
		var tid int64
		if err := rows.Scan(
			&c.ID, &tid, &c.Source, &c.CourseName, &c.Content, &c.Tags,
			&c.Likes, &c.Dislikes, &c.NetVotes, &c.Date, &c.ViewerVote,
		); err != nil {
			return nil, 0, err
		}
		c.TID = strconv.FormatInt(tid, 10)
		if c.Tags == nil {
			c.Tags = []string{}
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func (s *Store) GetCourseDetail(ctx context.Context, courseName string) (CourseDetail, bool, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	ck := normalize.CourseCanonicalKey(courseName)
	displayTitle := normalize.CourseDisplayName(courseName)
	detail := CourseDetail{Course: displayTitle, Rows: make([]CourseTeacherRow, 0)}

	// Find all raw course records that belong to the same canonical course (or match a course code).
	cRows, err := s.pool.Query(ctx, `
		SELECT c.id, c.name, COALESCE(NULLIF(c.display_name, ''), c.name), c.canonical_key,
			c.english_name, c.code, c.old_code, COALESCE(c.all_codes, '{}'), c.college,
			c.credits, c.weekly_hours, c.total_hours, c.course_type,
			c.category, c.general_group, c.general_badge,
			COALESCE(c.cert_types, '{}'), COALESCE(c.program_tags, '{}'),
			c.has_prerequisite, c.prerequisites, c.allow_exempt, c.allow_makeup,
			c.recommended_grade, c.textbooks, c.status,
			COALESCE(c.terms_offered, '{}'), c.first_term, c.latest_term, c.sub_term,
			c.gpa_synced,
			(SELECT COUNT(*) FROM teacher_courses tc WHERE tc.course_id = c.id) AS tc_cnt
		FROM courses c
		WHERE ($1 <> '' AND c.canonical_key = $1)
		   OR c.name = $2
		   OR UPPER(c.code) = UPPER($2)
		   OR UPPER(c.old_code) = UPPER($2)
		   OR UPPER($2) = ANY(c.all_codes)
		ORDER BY tc_cnt DESC, (c.code <> '') DESC, c.id ASC
	`, ck, courseName)
	if err != nil {
		return detail, false, err
	}
	var ids []int64
	var variants []string
	var synced bool
	var resolvedCK string
	for cRows.Next() {
		var (
			id              int64
			rawName, dName  string
			rowCK           string
			englishName     string
			code, oldCode   string
			allCodes        []string
			college         string
			credits         *float64
			weeklyHours     string
			totalHours      string
			courseType      string
			category        string
			generalGroup    string
			generalBadge    string
			certTypes       []string
			programTags     []string
			hasPrerequisite *bool
			prerequisites   string
			allowExempt     string
			allowMakeup     string
			recGrade        string
			textbooks       string
			status          string
			termsOffered    []string
			firstTerm       string
			latestTerm      string
			subTerm         string
			gSync           bool
			tcCnt           int64
		)
		if sErr := cRows.Scan(
			&id, &rawName, &dName, &rowCK,
			&englishName, &code, &oldCode, &allCodes, &college,
			&credits, &weeklyHours, &totalHours, &courseType,
			&category, &generalGroup, &generalBadge,
			&certTypes, &programTags,
			&hasPrerequisite, &prerequisites, &allowExempt, &allowMakeup,
			&recGrade, &textbooks, &status,
			&termsOffered, &firstTerm, &latestTerm, &subTerm,
			&gSync, &tcCnt,
		); sErr != nil {
			cRows.Close()
			return detail, false, sErr
		}
		if len(ids) == 0 && dName != "" {
			detail.Course = dName
		}
		if resolvedCK == "" && rowCK != "" {
			resolvedCK = rowCK
		}
		if detail.EnglishName == "" && englishName != "" {
			detail.EnglishName = englishName
		}
		if detail.Code == "" && code != "" {
			detail.Code = code
		}
		if detail.OldCode == "" && oldCode != "" {
			detail.OldCode = oldCode
		}
		if len(detail.Codes) == 0 && len(allCodes) > 0 {
			detail.Codes = allCodes
		}
		if detail.College == "" && college != "" {
			detail.College = college
		}
		if detail.Credits == nil && credits != nil {
			detail.Credits = credits
		}
		if detail.WeeklyHours == "" && weeklyHours != "" {
			detail.WeeklyHours = weeklyHours
		}
		if detail.TotalHours == "" && totalHours != "" {
			detail.TotalHours = totalHours
		}
		if detail.CourseType == "" && courseType != "" {
			detail.CourseType = courseType
		}
		if detail.Category == "" && category != "" {
			detail.Category = category
		}
		if detail.GeneralGroup == "" && generalGroup != "" {
			detail.GeneralGroup = generalGroup
		}
		if detail.GeneralBadge == "" && generalBadge != "" {
			detail.GeneralBadge = generalBadge
		}
		if len(detail.CertTypes) == 0 && len(certTypes) > 0 {
			detail.CertTypes = certTypes
		}
		if len(detail.ProgramTags) == 0 && len(programTags) > 0 {
			detail.ProgramTags = programTags
		}
		if detail.HasPrerequisite == nil && hasPrerequisite != nil {
			detail.HasPrerequisite = hasPrerequisite
		}
		if detail.Prerequisites == "" && prerequisites != "" {
			detail.Prerequisites = prerequisites
		}
		if detail.AllowExempt == "" && allowExempt != "" {
			detail.AllowExempt = allowExempt
		}
		if detail.AllowMakeup == "" && allowMakeup != "" {
			detail.AllowMakeup = allowMakeup
		}
		if detail.RecommendedGrade == "" && recGrade != "" {
			detail.RecommendedGrade = recGrade
		}
		if detail.Textbooks == "" && textbooks != "" {
			detail.Textbooks = textbooks
		}
		if detail.Status == "" && status != "" {
			detail.Status = status
		}
		if len(detail.TermsOffered) == 0 && len(termsOffered) > 0 {
			detail.TermsOffered = termsOffered
		}
		if detail.FirstTerm == "" && firstTerm != "" {
			detail.FirstTerm = firstTerm
		}
		if detail.LatestTerm == "" && latestTerm != "" {
			detail.LatestTerm = latestTerm
		}
		if detail.SubTerm == "" && subTerm != "" {
			detail.SubTerm = subTerm
		}
		ids = append(ids, id)
		variants = append(variants, rawName)
		if gSync {
			synced = true
		}
	}
	cRows.Close()
	if err := cRows.Err(); err != nil {
		return detail, false, err
	}
	if len(ids) == 0 {
		return detail, false, nil
	}
	if len(variants) > 1 {
		detail.Variants = variants
	}

	// Fetch all official per-code catalog offerings & latest-term teaching sections for this canonical course.
	lookupCK := resolvedCK
	if lookupCK == "" {
		lookupCK = ck
	}
	if lookupCK != "" {
		oRows, oErr := s.pool.Query(ctx, `
			SELECT term, term_label, code, old_code, display_code,
			       COALESCE(NULLIF(display_name, ''), name),
			       credits, weekly_hours, college, category,
			       general_group, general_badge,
			       COALESCE(cert_types, '{}'), COALESCE(program_tags, '{}'),
			       has_prerequisite, sub_term
			FROM course_catalog
			WHERE canonical_key = $1
			ORDER BY term DESC, (code = $2) DESC, code ASC
		`, lookupCK, detail.Code)
		if oErr == nil {
			for oRows.Next() {
				var o CourseCatalogEntry
				if sErr := oRows.Scan(
					&o.Term, &o.TermLabel, &o.Code, &o.OldCode, &o.DisplayCode,
					&o.Name, &o.Credits, &o.WeeklyHours, &o.College, &o.Category,
					&o.GeneralGroup, &o.GeneralBadge, &o.CertTypes, &o.ProgramTags,
					&o.HasPrerequisite, &o.SubTerm,
				); sErr == nil {
					if len(o.CertTypes) == 0 {
						o.CertTypes = nil
					}
					if len(o.ProgramTags) == 0 {
						o.ProgramTags = nil
					}
					detail.Offerings = append(detail.Offerings, o)
				}
			}
			oRows.Close()
		}
		if sTerms, sTotal, secs, sErr := s.loadCourseSectionSummary(ctx, lookupCK, "", 120); sErr == nil && sTotal > 0 {
			detail.SectionTerms = sTerms
			detail.TotalSections = sTotal
			detail.Sections = secs
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			COALESCE(NULLIF(t.display_name, ''), tc.teacher_name),
			tc.teacher_tid,
			COALESCE(t.college, ''),
			t.effective_score,
			t.effective_roll_call_rate,
			COALESCE(t.effective_comment_count, 0),
			tc.gpa_text,
			tc.gpa_mean,
			tc.gpa_std,
			tc.sample_count_text,
			tc.sample_count,
			tc.course_name,
			tc.source
		FROM teacher_courses tc
		LEFT JOIN teachers t ON t.tid = tc.teacher_tid
		WHERE tc.course_id = ANY($1)
		ORDER BY tc.gpa_mean DESC NULLS LAST, tc.sample_count DESC, tc.teacher_name ASC
	`, ids)
	if err != nil {
		return detail, synced, err
	}
	defer rows.Close()

	out := make([]CourseTeacherRow, 0)
	teacherCounts := make(map[string]int)
	rawCourseNames := make([]string, 0)
	for rows.Next() {
		var r CourseTeacherRow
		var tid *int64
		var score, rc *float64
		var rawCourse string
		if err := rows.Scan(
			&r.TeacherName, &tid, &r.College, &score, &rc, &r.CommentCount,
			&r.GPA, &r.GPAMean, &r.GPAStd, &r.Count, &r.SampleCount, &rawCourse, &r.Source,
		); err != nil {
			return detail, synced, err
		}
		if tid != nil {
			r.TID = strconv.FormatInt(*tid, 10)
		}
		r.Score = formatScore(score)
		r.ScoreNum = score
		r.RollCallRate = formatRollCall(rc)
		out = append(out, r)
		rawCourseNames = append(rawCourseNames, rawCourse)
		tKey := r.TID
		if tKey == "" {
			tKey = "name:" + normalize.TeacherMatchKey(r.TeacherName)
		}
		teacherCounts[tKey]++
	}
	if err := rows.Err(); err != nil {
		return detail, synced, err
	}

	// Only label raw variant when a course cluster has multiple raw records AND the same teacher
	// appears more than once (so users understand why two distinct GPAs exist without visual clutter).
	if len(variants) > 1 {
		for i := range out {
			tKey := out[i].TID
			if tKey == "" {
				tKey = "name:" + normalize.TeacherMatchKey(out[i].TeacherName)
			}
			if teacherCounts[tKey] > 1 {
				out[i].Variant = rawCourseNames[i]
			}
		}
	}

	// Attach current-year (2026-2027) teaching term badges to each teacher row so students immediately
	// see which teachers are actually offering the course this/next semester.
	if lookupCK != "" && len(out) > 0 {
		rtByTID := make(map[string][]string)
		rtByName := make(map[string][]string)
		rRows, rErr := s.pool.Query(ctx, `
			SELECT DISTINCT term_label, term, COALESCE(teacher_tids, '{}'), COALESCE(teacher_names, '{}')
			FROM course_sections
			WHERE canonical_key = $1 AND term >= '2026-2027-1'
			ORDER BY term DESC
		`, lookupCK)
		if rErr == nil {
			appendUniq := func(m map[string][]string, k, v string) {
				for _, x := range m[k] {
					if x == v {
						return
					}
				}
				m[k] = append(m[k], v)
			}
			for rRows.Next() {
				var tl, tCode string
				var tids []int64
				var tnames []string
				if err := rRows.Scan(&tl, &tCode, &tids, &tnames); err == nil && tl != "" {
					for _, id := range tids {
						appendUniq(rtByTID, strconv.FormatInt(id, 10), tl)
					}
					for _, tn := range tnames {
						if mk := normalize.TeacherMatchKey(tn); mk != "" {
							appendUniq(rtByName, mk, tl)
						}
					}
				}
			}
			rRows.Close()
		}
		for i := range out {
			if out[i].TID != "" {
				if terms := rtByTID[out[i].TID]; len(terms) > 0 {
					out[i].RecentTerms = terms
					continue
				}
			}
			if mk := normalize.TeacherMatchKey(out[i].TeacherName); mk != "" {
				if terms := rtByName[mk]; len(terms) > 0 {
					out[i].RecentTerms = terms
				}
			}
		}
	}

	detail.Rows = out
	return detail, synced, nil
}

func (s *Store) GetCourseTeachers(ctx context.Context, courseName string) ([]CourseTeacherRow, bool, error) {
	detail, synced, err := s.GetCourseDetail(ctx, courseName)
	return detail.Rows, synced, err
}

func (s *Store) GetColleges(ctx context.Context) ([]CollegeStat, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT college, COUNT(*) AS cnt
		FROM teachers
		WHERE college <> ''
		GROUP BY college
		ORDER BY cnt DESC, college ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CollegeStat, 0)
	for rows.Next() {
		var cs CollegeStat
		if err := rows.Scan(&cs.Name, &cs.TeacherCount); err != nil {
			return nil, err
		}
		out = append(out, cs)
	}
	return out, rows.Err()
}

func (s *Store) GetStats(ctx context.Context) (SiteStats, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	var st SiteStats
	// One round trip on one connection. Errors are returned so a failed/timed-out count is never
	// cached as "0 teachers".
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM teachers),
			(SELECT COUNT(DISTINCT COALESCE(NULLIF(canonical_key, ''), name)) FROM courses),
			(SELECT COUNT(*) FROM comments WHERE status = 'visible'),
			(SELECT COALESCE(SUM(effective_rating_count), 0) FROM teachers),
			COALESCE((SELECT value FROM site_counters WHERE key = 'visits'), 0),
			COALESCE((SELECT value FROM site_counters WHERE key = 'queries'), 0)
	`).Scan(&st.Teachers, &st.Courses, &st.Comments, &st.Ratings, &st.Visits, &st.Queries)
	return st, err
}

func (s *Store) ListAnnouncements(ctx context.Context, limit int) ([]Announcement, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, level, title, body, link_url, pinned, created_at
		FROM announcements
		WHERE active = TRUE
		ORDER BY pinned DESC, created_at DESC, id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Announcement, 0)
	for rows.Next() {
		var a Announcement
		if err := rows.Scan(&a.ID, &a.Level, &a.Title, &a.Body, &a.LinkURL, &a.Pinned, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetDiscover(ctx context.Context) (*DiscoverResult, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()

	var (
		topRated, mostCommented []TeacherHit
		recentActive            []TeacherHit
		hotCourses              []CourseHit
		colleges                []CollegeStat
		stats                   SiteStats
	)
	// The six sections are independent; load them concurrently (cold-cache latency becomes the
	// slowest query instead of the sum). The pool bounds the real parallelism.
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		topRated, err = s.SearchTeachers(gctx, SearchFilter{Sort: "score_desc", MinScore: 8.5, Limit: 12})
		return
	})
	g.Go(func() (err error) {
		mostCommented, err = s.SearchTeachers(gctx, SearchFilter{Sort: "comments_desc", Limit: 12})
		return
	})
	g.Go(func() (err error) {
		// Most viewed / recently updated teachers.
		recentActive, err = s.recentActiveTeachers(gctx)
		return
	})
	g.Go(func() (err error) {
		hotCourses, err = s.SearchCourses(gctx, "", 10)
		return
	})
	g.Go(func() (err error) {
		colleges, err = s.GetColleges(gctx)
		return
	})
	g.Go(func() (err error) {
		stats, err = s.GetStats(gctx)
		return
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}

	return (&DiscoverResult{
		TopRated:      topRated,
		MostCommented: mostCommented,
		RecentActive:  recentActive,
		HotCourses:    hotCourses,
		Colleges:      colleges,
		Stats:         stats,
	}).Normalize(), nil
}

func (s *Store) recentActiveTeachers(ctx context.Context) ([]TeacherHit, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT tid, COALESCE(NULLIF(display_name, ''), name), college, title, effective_score, effective_rating_count, effective_comment_count, effective_roll_call_rate, source
		FROM teachers
		ORDER BY view_count DESC, updated_at DESC
		LIMIT 8
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TeacherHit, 0, 8)
	for rows.Next() {
		var tid int64
		var name, college, title, source string
		var score, rc *float64
		var ratingCount, commentCount int
		if err := rows.Scan(&tid, &name, &college, &title, &score, &ratingCount, &commentCount, &rc, &source); err != nil {
			return nil, err
		}
		out = append(out, TeacherHit{
			TID:          strconv.FormatInt(tid, 10),
			Name:         name,
			College:      college,
			Title:        title,
			Score:        formatScore(score),
			RatingCount:  ratingCount,
			CommentCount: commentCount,
			RollCallRate: formatRollCall(rc),
			Source:       source,
		})
	}
	return out, rows.Err()
}

// --- Recent Queries ---

var defaultRecentTeachers = []RecentTeacher{
	{Name: "翁恺"}, {Name: "陈建海"}, {Name: "张丰"}, {Name: "沈红"},
	{Name: "张我华"}, {Name: "竺可桢"}, {Name: "康熙"},
}

var defaultRecentCourses = []RecentCourse{
	{Course: "程序设计基础及实验"}, {Course: "Python程序设计"}, {Course: "电路与电子技术Ⅰ"},
	{Course: "嵌入式系统"}, {Course: "天文学导论"}, {Course: "数字电路分析与设计"},
}

func (s *Store) RecordRecentTeacher(ctx context.Context, tid int64, name, college string) {
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO recent_queries (kind, item_key, tid, name, college, hit_count, last_hit_at)
		VALUES ('teacher', $1, $2, $3, $4, 1, now())
		ON CONFLICT (kind, item_key) DO UPDATE SET
			tid = EXCLUDED.tid,
			name = EXCLUDED.name,
			college = COALESCE(NULLIF(EXCLUDED.college, ''), recent_queries.college),
			hit_count = recent_queries.hit_count + 1,
			last_hit_at = now()
	`, strconv.FormatInt(tid, 10), tid, name, college)
}

func (s *Store) RecordRecentCourse(ctx context.Context, course string) {
	ck := normalize.CourseCanonicalKey(course)
	dsp := normalize.CourseDisplayName(course)
	if ck == "" || dsp == "" {
		return
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO recent_queries (kind, item_key, name, hit_count, last_hit_at)
		VALUES ('course', $1, $2, 1, now())
		ON CONFLICT (kind, item_key) DO UPDATE SET
			name = EXCLUDED.name,
			hit_count = recent_queries.hit_count + 1,
			last_hit_at = now()
	`, ck, dsp)
}

func (s *Store) GetRecentQueries(ctx context.Context) RecentQueries {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	teachers := make([]RecentTeacher, 0, 20)
	seenT := make(map[string]bool)
	rows, err := s.pool.Query(ctx, `
		SELECT tid, name, college FROM recent_queries
		WHERE kind = 'teacher'
		ORDER BY last_hit_at DESC LIMIT 20
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var tid *int64
			var name, college string
			if rows.Scan(&tid, &name, &college) == nil {
				rt := RecentTeacher{Name: name, College: college}
				if tid != nil {
					rt.TID = strconv.FormatInt(*tid, 10)
				}
				teachers = append(teachers, rt)
				seenT[name] = true
			}
		}
	}
	for _, dt := range defaultRecentTeachers {
		if len(teachers) >= 20 {
			break
		}
		if !seenT[dt.Name] {
			teachers = append(teachers, dt)
			seenT[dt.Name] = true
		}
	}

	courses := make([]RecentCourse, 0, 20)
	seenC := make(map[string]bool)
	cRows, err := s.pool.Query(ctx, `
		SELECT name FROM recent_queries
		WHERE kind = 'course'
		ORDER BY last_hit_at DESC LIMIT 20
	`)
	if err == nil {
		defer cRows.Close()
		for cRows.Next() {
			var name string
			if cRows.Scan(&name) == nil {
				dsp := normalize.CourseDisplayName(name)
				ck := normalize.CourseCanonicalKey(name)
				if ck == "" || seenC[ck] {
					continue
				}
				courses = append(courses, RecentCourse{Course: dsp})
				seenC[ck] = true
			}
		}
	}
	for _, dc := range defaultRecentCourses {
		if len(courses) >= 20 {
			break
		}
		ck := normalize.CourseCanonicalKey(dc.Course)
		if !seenC[ck] {
			courses = append(courses, dc)
			seenC[ck] = true
		}
	}
	return RecentQueries{Teachers: teachers, Courses: courses}
}

// --- Native Community Write Operations ---

func (s *Store) CreateTeacher(ctx context.Context, in CreateTeacherInput) (*TeacherDetailV2, bool, error) {
	name := security.CleanText(in.Name, 40)
	college := security.CleanText(in.College, 60)
	title := security.CleanText(in.Title, 40)
	department := security.CleanText(in.Department, 60)
	email := security.CleanText(in.Email, 80)
	office := security.CleanText(in.Office, 80)
	research := security.CleanText(in.ResearchAreas, 160)
	bio := security.CleanText(in.Bio, 400)
	if name == "" {
		return nil, false, invalid("老师姓名不能为空")
	}

	courseList := make([]string, 0, len(in.Courses)+1)
	seenC := make(map[string]bool)
	addC := func(c string) {
		c = security.CleanText(c, 80)
		if c != "" && !seenC[c] {
			seenC[c] = true
			courseList = append(courseList, c)
		}
	}
	addC(in.CourseName)
	for _, c := range in.Courses {
		addC(c)
	}

	// Check if same (name, college) already exists
	var existingTID int64
	err := s.pool.QueryRow(ctx, `
		SELECT tid FROM teachers WHERE name = $1 AND (college = $2 OR $2 = '') LIMIT 1
	`, name, college).Scan(&existingTID)
	if err == nil {
		d, gErr := s.GetTeacherDetail(ctx, existingTID, "")
		return d, true, gErr
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback(ctx)

	py, ini := security.NamePinyin(name)
	mk := normalize.TeacherMatchKey(name)
	dsp := normalize.TeacherDisplayName(name)
	var newTID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO teachers (
			tid, name, match_key, display_name, name_pinyin, name_initials, college,
			title, department, email, office, research_areas, bio,
			source, detail_synced, comments_synced
		)
		VALUES (nextval('local_teacher_tid_seq'), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 'local', TRUE, TRUE)
		RETURNING tid
	`, name, mk, dsp, py, ini, college, title, department, email, office, research, bio).Scan(&newTID)
	if err != nil {
		return nil, false, err
	}

	for _, cName := range courseList {
		cKey := normalize.CourseCanonicalKey(cName)
		cDsp := normalize.CourseDisplayName(cName)
		var courseID int64
		err = tx.QueryRow(ctx, `
			INSERT INTO courses (name, canonical_key, display_name, college, source) VALUES ($1, $2, $3, $4, 'local')
			ON CONFLICT (name) DO UPDATE SET
				canonical_key = EXCLUDED.canonical_key,
				display_name = EXCLUDED.display_name,
				updated_at = now()
			RETURNING id
		`, cName, cKey, cDsp, college).Scan(&courseID)
		if err != nil {
			return nil, false, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO teacher_courses (teacher_tid, teacher_name, course_id, course_name, gpa_text, source)
			VALUES ($1, $2, $3, $4, 'N/A', 'local')
			ON CONFLICT (course_name, teacher_name) DO UPDATE SET teacher_tid = COALESCE(teacher_courses.teacher_tid, EXCLUDED.teacher_tid)
		`, newTID, name, courseID, cName)
		if err != nil {
			return nil, false, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	detail, err := s.GetTeacherDetail(ctx, newTID, "")
	return detail, false, err
}

func (s *Store) UpdateTeacherProfile(ctx context.Context, tid int64, upd TeacherProfileUpdate, viewerHash string) (*TeacherDetailV2, error) {
	sets := []string{"updated_at = now()"}
	args := []any{tid}
	idx := 2
	addField := func(col string, val *string, maxRunes int) {
		if val == nil {
			return
		}
		v := security.CleanText(*val, maxRunes)
		sets = append(sets, fmt.Sprintf("%s = $%d", col, idx))
		args = append(args, v)
		idx++
	}
	addField("college", upd.College, 60)
	addField("title", upd.Title, 40)
	addField("department", upd.Department, 60)
	addField("email", upd.Email, 80)
	addField("office", upd.Office, 80)
	addField("research_areas", upd.ResearchAreas, 160)
	addField("bio", upd.Bio, 400)

	tag, err := s.pool.Exec(ctx, fmt.Sprintf("UPDATE teachers SET %s WHERE tid = $1", strings.Join(sets, ", ")), args...)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return s.GetTeacherDetail(ctx, tid, viewerHash)
}

func (s *Store) CreateOrLinkCourse(ctx context.Context, courseName, code, college string, teacherTID *int64, teacherName string, gpa *float64, voterHash string) (*CourseHit, error) {
	courseName = security.CleanText(courseName, 80)
	code = security.CleanText(code, 30)
	college = security.CleanText(college, 60)
	teacherName = security.CleanText(teacherName, 40)
	if courseName == "" {
		return nil, invalid("课程名称不能为空")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	cKey := normalize.CourseCanonicalKey(courseName)
	cDsp := normalize.CourseDisplayName(courseName)
	var courseID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO courses (name, canonical_key, display_name, code, college, source)
		VALUES ($1, $2, $3, $4, $5, 'local')
		ON CONFLICT (name) DO UPDATE SET
			canonical_key = EXCLUDED.canonical_key,
			display_name = EXCLUDED.display_name,
			code = COALESCE(NULLIF(EXCLUDED.code, ''), courses.code),
			college = COALESCE(NULLIF(EXCLUDED.college, ''), courses.college),
			updated_at = now()
		RETURNING id
	`, courseName, cKey, cDsp, code, college).Scan(&courseID)
	if err != nil {
		return nil, err
	}

	if teacherTID != nil && teacherName == "" {
		_ = tx.QueryRow(ctx, `SELECT name FROM teachers WHERE tid = $1`, *teacherTID).Scan(&teacherName)
	}
	if teacherName != "" && teacherTID == nil {
		teacherTID = lookupTeacherTID(ctx, tx, teacherName)
	}

	if teacherName != "" {
		_, err = tx.Exec(ctx, `
			INSERT INTO teacher_courses (teacher_tid, teacher_name, course_id, course_name, gpa_text, source)
			VALUES ($1, $2, $3, $4, 'N/A', 'local')
			ON CONFLICT (course_name, teacher_name) DO UPDATE SET
				teacher_tid = COALESCE(teacher_courses.teacher_tid, EXCLUDED.teacher_tid),
				updated_at = now()
		`, teacherTID, teacherName, courseID, courseName)
		if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	if teacherName != "" && gpa != nil && *gpa >= 0 && *gpa <= 5.0 && voterHash != "" {
		_ = s.ReportGPA(ctx, courseName, teacherName, teacherTID, *gpa, voterHash)
	}

	return &CourseHit{ID: courseID, Name: normalize.CourseDisplayName(courseName), Code: code, College: college, Source: "local"}, nil
}

func (s *Store) ReportGPA(ctx context.Context, courseName, teacherName string, teacherTID *int64, gpa float64, voterHash string) error {
	courseName = security.CleanText(courseName, 80)
	teacherName = security.CleanText(teacherName, 40)
	if courseName == "" || teacherName == "" {
		return invalid("课程名和老师名不能为空")
	}
	if gpa < 0 || gpa > 5.0 {
		return invalid("绩点必须在 0.00 到 5.00 之间")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	cKey := normalize.CourseCanonicalKey(courseName)
	cDsp := normalize.CourseDisplayName(courseName)
	var courseID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO courses (name, canonical_key, display_name, source) VALUES ($1, $2, $3, 'local')
		ON CONFLICT (name) DO UPDATE SET
			canonical_key = EXCLUDED.canonical_key,
			display_name = EXCLUDED.display_name,
			updated_at = now()
		RETURNING id
	`, courseName, cKey, cDsp).Scan(&courseID)
	if err != nil {
		return err
	}

	if teacherTID == nil {
		teacherTID = lookupTeacherTID(ctx, tx, teacherName)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO gpa_reports (course_name, teacher_name, teacher_tid, gpa, voter_hash)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (course_name, teacher_name, voter_hash) DO UPDATE SET
			gpa = EXCLUDED.gpa,
			teacher_tid = COALESCE(EXCLUDED.teacher_tid, gpa_reports.teacher_tid),
			updated_at = now()
	`, courseName, teacherName, teacherTID, gpa, voterHash)
	if err != nil {
		return err
	}

	var locSum, locAvg float64
	var locCnt int
	var locStd *float64
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(gpa), 0), COALESCE(AVG(gpa), 0), COUNT(*), STDDEV_POP(gpa)
		FROM gpa_reports WHERE course_name = $1 AND teacher_name = $2
	`, courseName, teacherName).Scan(&locSum, &locAvg, &locCnt, &locStd)
	if err != nil {
		return err
	}

	gpaText := fmt.Sprintf("%.2f", locAvg)
	if locStd != nil && locCnt >= 2 {
		gpaText = fmt.Sprintf("%.2f±%.2f", locAvg, *locStd)
	}
	cntText := strconv.Itoa(locCnt)

	_, err = tx.Exec(ctx, `
		INSERT INTO teacher_courses (
			teacher_tid, teacher_name, course_id, course_name,
			gpa_text, gpa_mean, gpa_std, sample_count_text, sample_count,
			local_gpa_sum, local_gpa_count, source, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $9, 'local', now())
		ON CONFLICT (course_name, teacher_name) DO UPDATE SET
			teacher_tid = COALESCE(teacher_courses.teacher_tid, EXCLUDED.teacher_tid),
			local_gpa_sum = EXCLUDED.local_gpa_sum,
			local_gpa_count = EXCLUDED.local_gpa_count,
			gpa_mean = CASE
				WHEN teacher_courses.source = 'local' OR COALESCE(teacher_courses.upstream_gpa_mean, teacher_courses.gpa_mean) IS NULL THEN EXCLUDED.gpa_mean
				ELSE (
					(COALESCE(teacher_courses.upstream_gpa_mean, teacher_courses.gpa_mean) * GREATEST(COALESCE(NULLIF(teacher_courses.upstream_sample_count, 0), teacher_courses.sample_count), 1))
					+ EXCLUDED.local_gpa_sum
				) / (GREATEST(COALESCE(NULLIF(teacher_courses.upstream_sample_count, 0), teacher_courses.sample_count), 1) + EXCLUDED.local_gpa_count)
			END,
			gpa_text = CASE
				WHEN teacher_courses.source = 'local' OR COALESCE(teacher_courses.upstream_gpa_mean, teacher_courses.gpa_mean) IS NULL THEN EXCLUDED.gpa_text
				ELSE to_char((
					(COALESCE(teacher_courses.upstream_gpa_mean, teacher_courses.gpa_mean) * GREATEST(COALESCE(NULLIF(teacher_courses.upstream_sample_count, 0), teacher_courses.sample_count), 1))
					+ EXCLUDED.local_gpa_sum
				) / (GREATEST(COALESCE(NULLIF(teacher_courses.upstream_sample_count, 0), teacher_courses.sample_count), 1) + EXCLUDED.local_gpa_count), 'FM9.00')
			END,
			sample_count = CASE
				WHEN teacher_courses.source = 'local' THEN EXCLUDED.local_gpa_count
				ELSE GREATEST(COALESCE(NULLIF(teacher_courses.upstream_sample_count, 0), teacher_courses.sample_count), 0) + EXCLUDED.local_gpa_count
			END,
			sample_count_text = CASE
				WHEN teacher_courses.source = 'local' THEN EXCLUDED.sample_count_text
				ELSE (GREATEST(COALESCE(NULLIF(teacher_courses.upstream_sample_count, 0), teacher_courses.sample_count), 0) + EXCLUDED.local_gpa_count)::text
			END,
			updated_at = now()
	`, teacherTID, teacherName, courseID, courseName, gpaText, locAvg, locStd, cntText, locCnt, locSum)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// RateTeacher updates the viewer's anonymous score and/or roll-call vote.
// A nil rollCall leaves any prior vote untouched; a pointer to 0 clears the roll-call vote.
func (s *Store) RateTeacher(ctx context.Context, tid int64, voterHash string, score *int, rollCall *int) (*TeacherDetailV2, error) {
	if score != nil && (*score < 1 || *score > 10) {
		return nil, invalid("评分须为 1 到 10 的整数")
	}
	if rollCall != nil && (*rollCall < -1 || *rollCall > 1) {
		return nil, invalid("无效的点名投票值")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var upScore, upRollCall *float64
	var upCount, upComments, locComments int
	err = tx.QueryRow(ctx, `
		SELECT upstream_score, upstream_rating_count, upstream_roll_call_rate, upstream_comment_count, local_comment_count
		FROM teachers WHERE tid = $1 FOR UPDATE
	`, tid).Scan(&upScore, &upCount, &upRollCall, &upComments, &locComments)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	insertRC := 0
	if rollCall != nil {
		insertRC = *rollCall
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO teacher_ratings (tid, voter_hash, score, roll_call, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (tid, voter_hash) DO UPDATE SET
			score = COALESCE(EXCLUDED.score, teacher_ratings.score),
			roll_call = CASE WHEN $5::boolean THEN EXCLUDED.roll_call ELSE teacher_ratings.roll_call END,
			updated_at = now()
	`, tid, voterHash, score, insertRC, rollCall != nil)
	if err != nil {
		return nil, err
	}

	var locScoreSum float64
	var locCount, locRollYes, locRollNo int
	err = tx.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(score), 0),
			COUNT(score),
			COUNT(*) FILTER (WHERE roll_call = 1),
			COUNT(*) FILTER (WHERE roll_call = -1)
		FROM teacher_ratings WHERE tid = $1
	`, tid).Scan(&locScoreSum, &locCount, &locRollYes, &locRollNo)
	if err != nil {
		return nil, err
	}

	effScore, effCount, effRollCall, effComments := computeEffective(
		upScore, upCount, upRollCall, upComments,
		locScoreSum, locCount, locRollYes, locRollNo, locComments,
	)

	_, err = tx.Exec(ctx, `
		UPDATE teachers SET
			local_score_sum = $2,
			local_rating_count = $3,
			local_roll_call_yes = $4,
			local_roll_call_no = $5,
			effective_score = $6,
			effective_rating_count = $7,
			effective_roll_call_rate = $8,
			effective_comment_count = $9,
			updated_at = now()
		WHERE tid = $1
	`, tid, locScoreSum, locCount, locRollYes, locRollNo, effScore, effCount, effRollCall, effComments)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetTeacherDetail(ctx, tid, voterHash)
}

func (s *Store) CreateComment(ctx context.Context, tid int64, courseName, content string, tags []string, authorHash string) (*CommentV2, error) {
	content = security.CleanText(content, 2000)
	courseName = normalize.CourseDisplayName(security.CleanText(courseName, 80))
	if len([]rune(content)) < 2 {
		return nil, invalid("评论内容至少 2 个字")
	}

	// Sanitize tags (max 5 tags, each <= 12 runes)
	cleanTags := make([]string, 0, len(tags))
	seenTag := make(map[string]bool)
	for _, t := range tags {
		t = security.CleanText(t, 12)
		if t != "" && !seenTag[t] && len(cleanTags) < 5 {
			seenTag[t] = true
			cleanTags = append(cleanTags, t)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var teacherName, teacherCollege string
	if err := tx.QueryRow(ctx, `SELECT name, college FROM teachers WHERE tid = $1`, tid).Scan(&teacherName, &teacherCollege); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	// If user selected/typed a course on this comment, ensure the course is linked to this teacher
	if courseName != "" {
		cKey := normalize.CourseCanonicalKey(courseName)
		cDsp := normalize.CourseDisplayName(courseName)
		var courseID int64
		if cErr := tx.QueryRow(ctx, `
			INSERT INTO courses (name, canonical_key, display_name, college, source) VALUES ($1, $2, $3, $4, 'local')
			ON CONFLICT (name) DO UPDATE SET
				canonical_key = EXCLUDED.canonical_key,
				display_name = EXCLUDED.display_name,
				updated_at = now()
			RETURNING id
		`, courseName, cKey, cDsp, teacherCollege).Scan(&courseID); cErr == nil {
			_, _ = tx.Exec(ctx, `
				INSERT INTO teacher_courses (teacher_tid, teacher_name, course_id, course_name, gpa_text, source)
				VALUES ($1, $2, $3, $4, 'N/A', 'local')
				ON CONFLICT (course_name, teacher_name) DO UPDATE SET
					teacher_tid = COALESCE(teacher_courses.teacher_tid, EXCLUDED.teacher_tid)
			`, tid, teacherName, courseID, courseName)
		}
	}

	dateStr := time.Now().Format("2006.01.02")
	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO comments (tid, source, course_name, content, tags, author_hash, published_at, published_date)
		VALUES ($1, 'local', $2, $3, $4, $5, now(), $6)
		RETURNING id
	`, tid, courseName, content, cleanTags, authorHash, dateStr).Scan(&id)
	if err != nil {
		return nil, err
	}

	_, err = tx.Exec(ctx, `
		UPDATE teachers SET
			local_comment_count = local_comment_count + 1,
			effective_comment_count = effective_comment_count + 1,
			updated_at = now()
		WHERE tid = $1
	`, tid)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &CommentV2{
		ID:         id,
		TID:        strconv.FormatInt(tid, 10),
		Source:     "local",
		CourseName: courseName,
		Content:    content,
		Tags:       cleanTags,
		Likes:      0,
		Dislikes:   0,
		NetVotes:   0,
		Date:       dateStr,
		ViewerVote: 0,
	}, nil
}

func (s *Store) VoteComment(ctx context.Context, commentID int64, voterHash string, vote int) (likes, dislikes, netVotes, viewerVote int, tid int64, err error) {
	if vote != -1 && vote != 0 && vote != 1 {
		return 0, 0, 0, 0, 0, invalid("无效的投票值")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)

	var upLikes int
	err = tx.QueryRow(ctx, `SELECT tid, upstream_likes FROM comments WHERE id = $1 AND status = 'visible' FOR UPDATE`, commentID).Scan(&tid, &upLikes)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = ErrNotFound
		}
		return
	}

	if vote == 0 {
		_, err = tx.Exec(ctx, `DELETE FROM comment_votes WHERE comment_id = $1 AND voter_hash = $2`, commentID, voterHash)
	} else {
		_, err = tx.Exec(ctx, `
			INSERT INTO comment_votes (comment_id, voter_hash, vote, updated_at)
			VALUES ($1, $2, $3, now())
			ON CONFLICT (comment_id, voter_hash) DO UPDATE SET vote = EXCLUDED.vote, updated_at = now()
		`, commentID, voterHash, vote)
	}
	if err != nil {
		return
	}

	var locLikes, locDislikes int
	err = tx.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE vote = 1),
			COUNT(*) FILTER (WHERE vote = -1)
		FROM comment_votes WHERE comment_id = $1
	`, commentID).Scan(&locLikes, &locDislikes)
	if err != nil {
		return
	}

	_, err = tx.Exec(ctx, `
		UPDATE comments SET local_likes = $2, local_dislikes = $3 WHERE id = $1
	`, commentID, locLikes, locDislikes)
	if err != nil {
		return
	}

	if err = tx.Commit(ctx); err != nil {
		return
	}
	likes = upLikes + locLikes
	dislikes = locDislikes
	netVotes = upLikes + locLikes - locDislikes
	viewerVote = vote
	return
}

func (s *Store) ReportComment(ctx context.Context, commentID int64) (int64, error) {
	var tid int64
	var status string
	err := s.pool.QueryRow(ctx, `
		UPDATE comments SET
			report_count = report_count + 1,
			status = CASE WHEN report_count + 1 >= 5 THEN 'hidden' ELSE status END
		WHERE id = $1
		RETURNING tid, status
	`, commentID).Scan(&tid, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err == nil && status == "hidden" {
		s.recountTeacherComments(ctx, tid)
	}
	return tid, err
}

// --- Full Crawl Checkpoint & Batch Linking Helpers ---

func (s *Store) LoadCompletedCrawlTIDs(ctx context.Context) (map[int64]bool, error) {
	done := make(map[int64]bool, 12000)

	rows, err := s.pool.Query(ctx, `SELECT tid FROM crawl_checkpoints WHERE status IN ('ok', 'not_found')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tid int64
		if rows.Scan(&tid) == nil {
			done[tid] = true
		}
	}
	rows.Close()

	rows2, err := s.pool.Query(ctx, `SELECT tid FROM teachers WHERE detail_synced = TRUE AND comments_synced = TRUE AND tid < 1000000`)
	if err != nil {
		return done, nil
	}
	for rows2.Next() {
		var tid int64
		if rows2.Scan(&tid) == nil {
			done[tid] = true
		}
	}
	rows2.Close()
	return done, nil
}

func (s *Store) MarkCrawlCheckpoint(ctx context.Context, tid int64, status string) {
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO crawl_checkpoints (tid, status, checked_at)
		VALUES ($1, $2, now())
		ON CONFLICT (tid) DO UPDATE SET status = EXCLUDED.status, checked_at = now()
	`, tid, status)
}

func (s *Store) MarkCommentsSynced(ctx context.Context, tid int64) {
	_, _ = s.pool.Exec(ctx, `UPDATE teachers SET comments_synced = TRUE, updated_at = now() WHERE tid = $1`, tid)
}

func (s *Store) ListUnsyncedCourseNames(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT name FROM courses WHERE gpa_synced = FALSE ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil && name != "" {
			out = append(out, name)
		}
	}
	return out, rows.Err()
}

func (s *Store) LinkAllTeacherCourses(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE teacher_courses tc
		SET teacher_tid = sub.tid
		FROM (
			SELECT DISTINCT ON (name) name, tid
			FROM teachers
			ORDER BY name, effective_rating_count DESC, tid ASC
		) sub
		WHERE tc.teacher_tid IS NULL AND tc.teacher_name = sub.name
	`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
