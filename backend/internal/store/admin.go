package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/security"
	"github.com/jackc/pgx/v5"
)

type Submission struct {
	ID          int64           `json:"id"`
	Kind        string          `json:"kind"`
	Status      string          `json:"status"`
	TargetTID   *int64          `json:"targetTid,omitempty"`
	TargetLabel string          `json:"targetLabel"`
	Payload     json.RawMessage `json:"payload"`
	SubmitterIP string          `json:"submitterIp"`
	VoterHash   string          `json:"voterHash,omitempty"`
	ReviewNote  string          `json:"reviewNote"`
	ReviewedAt  *time.Time      `json:"reviewedAt,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
}

type DailyStat struct {
	Date         string `json:"date"`
	Queries      int    `json:"queries"`
	Searches     int    `json:"searches"`
	TeacherViews int    `json:"teacherViews"`
	CourseViews  int    `json:"courseViews"`
	UV           int    `json:"uv"`
}

type HotStatItem struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type AdminOverview struct {
	Today struct {
		Queries        int `json:"queries"`
		Searches       int `json:"searches"`
		TeacherViews   int `json:"teacherViews"`
		CourseViews    int `json:"courseViews"`
		UV             int `json:"uv"`
		Visits         int `json:"visits"`
		NewComments    int `json:"newComments"`
		NewRatings     int `json:"newRatings"`
		NewSubmissions int `json:"newSubmissions"`
	} `json:"today"`
	Totals struct {
		Teachers            int   `json:"teachers"`
		LocalTeachers       int   `json:"localTeachers"`
		Courses             int   `json:"courses"`
		Comments            int   `json:"comments"`
		LocalComments       int   `json:"localComments"`
		Ratings             int   `json:"ratings"`
		Visits              int64 `json:"visits"`
		Queries             int64 `json:"queries"`
		PendingSubmissions  int   `json:"pendingSubmissions"`
		ReportedComments    int   `json:"reportedComments"`
		HiddenComments      int   `json:"hiddenComments"`
		ActiveAnnouncements int   `json:"activeAnnouncements"`
	} `json:"totals"`
	Crawl struct {
		TeachersDone     int        `json:"teachersDone"`
		TeachersNotFound int        `json:"teachersNotFound"`
		CoursesDone      int        `json:"coursesDone"`
		LastUpdated      *time.Time `json:"lastUpdated,omitempty"`
	} `json:"crawl"`
	DailyTrend       []DailyStat   `json:"dailyTrend"`
	HotTeachersToday []HotStatItem `json:"hotTeachersToday"`
	HotTeachers7d    []HotStatItem `json:"hotTeachers7d"`
	HotSearches7d    []HotStatItem `json:"hotSearches7d"`
	HotCourses7d     []HotStatItem `json:"hotCourses7d"`
}

type AdminTeacherRow struct {
	TID           string    `json:"tid"`
	Name          string    `json:"name"`
	College       string    `json:"college"`
	Title         string    `json:"title"`
	Department    string    `json:"department"`
	Email         string    `json:"email"`
	Office        string    `json:"office"`
	ResearchAreas string    `json:"researchAreas"`
	Bio           string    `json:"bio"`
	Source        string    `json:"source"`
	Score         string    `json:"score"`
	RatingCount   int       `json:"ratingCount"`
	CommentCount  int       `json:"commentCount"`
	CreatedAt     time.Time `json:"createdAt"`
}

type AdminCommentRow struct {
	ID          int64     `json:"id"`
	TID         string    `json:"tid"`
	TeacherName string    `json:"teacherName"`
	Source      string    `json:"source"`
	CourseName  string    `json:"courseName"`
	Content     string    `json:"content"`
	Status      string    `json:"status"`
	ReportCount int       `json:"reportCount"`
	NetVotes    int       `json:"netVotes"`
	CreatedAt   time.Time `json:"createdAt"`
}

type AdminCourseRow struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Code         string   `json:"code"`
	College      string   `json:"college"`
	Source       string   `json:"source"`
	TeacherCount int      `json:"teacherCount"`
	AvgGPA       *float64 `json:"avgGpa,omitempty"`
}

type AdminAnnouncementRow struct {
	ID        int64     `json:"id"`
	Level     string    `json:"level"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	LinkURL   string    `json:"linkUrl"`
	Pinned    bool      `json:"pinned"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
}

// truncateUTF8 cuts s to at most max bytes without splitting a multi-byte rune. Slicing mid-rune
// produced invalid UTF-8, which PostgreSQL rejects (the event was then silently lost) for long
// Chinese course names and teacher paths.
func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}

func (s *Store) RecordAccessEvent(ctx context.Context, kind, key, label, visitorHash string) {
	key = strings.TrimSpace(key)
	label = strings.TrimSpace(label)
	key = truncateUTF8(key, 120)
	label = truncateUTF8(label, 120)
	_, _ = s.pool.Exec(ctx, `
		WITH inserted AS (
			INSERT INTO access_events (kind, target_key, target_label, visitor_hash)
			VALUES ($1, $2, $3, $4)
			RETURNING kind
		)
		INSERT INTO site_counters (key, value)
		SELECT
			CASE WHEN kind = 'visit' THEN 'visits' ELSE 'queries' END,
			count(*)
		FROM inserted
		WHERE kind IN ('visit', 'search', 'teacher', 'course')
		GROUP BY 1
		ON CONFLICT (key) DO UPDATE SET value = site_counters.value + EXCLUDED.value
	`, kind, key, label, visitorHash)
}

func (s *Store) CreateSubmission(ctx context.Context, kind string, targetTID *int64, targetLabel string, payload any, ip, voterHash string) (*Submission, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var sub Submission
	err = s.pool.QueryRow(ctx, `
		INSERT INTO submissions (kind, status, target_tid, target_label, payload, submitter_ip, voter_hash)
		VALUES ($1, 'pending', $2, $3, $4::jsonb, $5, $6)
		RETURNING id, kind, status, target_tid, target_label, payload, submitter_ip, review_note, reviewed_at, created_at
	`, kind, targetTID, strings.TrimSpace(targetLabel), string(raw), ip, voterHash).Scan(
		&sub.ID, &sub.Kind, &sub.Status, &sub.TargetTID, &sub.TargetLabel,
		&sub.Payload, &sub.SubmitterIP, &sub.ReviewNote, &sub.ReviewedAt, &sub.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &sub, nil
}

func (s *Store) ListSubmissions(ctx context.Context, status string, limit, offset int) ([]Submission, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := ""
	args := []any{}
	if status != "" && status != "all" {
		where = "WHERE status = $1"
		args = append(args, status)
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM submissions "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	query := fmt.Sprintf(`
		SELECT id, kind, status, target_tid, target_label, payload, submitter_ip, review_note, reviewed_at, created_at
		FROM submissions %s
		ORDER BY CASE WHEN status = 'pending' THEN 0 ELSE 1 END, created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Submission, 0, limit)
	for rows.Next() {
		var sub Submission
		if err := rows.Scan(
			&sub.ID, &sub.Kind, &sub.Status, &sub.TargetTID, &sub.TargetLabel,
			&sub.Payload, &sub.SubmitterIP, &sub.ReviewNote, &sub.ReviewedAt, &sub.CreatedAt,
		); err != nil {
			continue
		}
		out = append(out, sub)
	}
	return out, total, nil
}

func (s *Store) GetSubmission(ctx context.Context, id int64) (*Submission, error) {
	var sub Submission
	err := s.pool.QueryRow(ctx, `
		SELECT id, kind, status, target_tid, target_label, payload, submitter_ip, voter_hash, review_note, reviewed_at, created_at
		FROM submissions WHERE id = $1
	`, id).Scan(
		&sub.ID, &sub.Kind, &sub.Status, &sub.TargetTID, &sub.TargetLabel,
		&sub.Payload, &sub.SubmitterIP, &sub.VoterHash, &sub.ReviewNote, &sub.ReviewedAt, &sub.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &sub, nil
}

func (s *Store) MarkSubmissionReviewed(ctx context.Context, id int64, status, note string) error {
	ct, err := s.pool.Exec(ctx, `
		UPDATE submissions
		SET status = $2, review_note = $3, reviewed_at = now()
		WHERE id = $1 AND status = 'pending'
	`, id, status, strings.TrimSpace(note))
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetAdminOverview(ctx context.Context) (*AdminOverview, error) {
	ov := &AdminOverview{
		DailyTrend:       []DailyStat{},
		HotTeachersToday: []HotStatItem{},
		HotTeachers7d:    []HotStatItem{},
		HotSearches7d:    []HotStatItem{},
		HotCourses7d:     []HotStatItem{},
	}

	// Today's telemetry (local DB timezone midnight)
	_ = s.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE kind IN ('search', 'teacher', 'course')),
			count(*) FILTER (WHERE kind = 'search'),
			count(*) FILTER (WHERE kind = 'teacher'),
			count(*) FILTER (WHERE kind = 'course'),
			count(DISTINCT NULLIF(visitor_hash, '')),
			count(*) FILTER (WHERE kind = 'visit')
		FROM access_events
		WHERE created_at >= date_trunc('day', now())
	`).Scan(&ov.Today.Queries, &ov.Today.Searches, &ov.Today.TeacherViews, &ov.Today.CourseViews, &ov.Today.UV, &ov.Today.Visits)

	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM comments WHERE source = 'local' AND created_at >= date_trunc('day', now())`).Scan(&ov.Today.NewComments)
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM teacher_ratings WHERE created_at >= date_trunc('day', now())`).Scan(&ov.Today.NewRatings)
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM submissions WHERE created_at >= date_trunc('day', now())`).Scan(&ov.Today.NewSubmissions)

	// Overall database inventory
	_ = s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM teachers),
			(SELECT count(*) FROM teachers WHERE source = 'local'),
			(SELECT count(*) FROM courses),
			(SELECT count(*) FROM comments WHERE status = 'visible'),
			(SELECT count(*) FROM comments WHERE source = 'local'),
			(SELECT count(*) FROM teacher_ratings),
			(SELECT count(*) FROM submissions WHERE status = 'pending'),
			(SELECT count(*) FROM comments WHERE report_count > 0 AND status = 'visible'),
			(SELECT count(*) FROM comments WHERE status = 'hidden'),
			(SELECT count(*) FROM announcements WHERE active = TRUE),
			(SELECT COALESCE(value, 0) FROM site_counters WHERE key = 'visits'),
			(SELECT COALESCE(value, 0) FROM site_counters WHERE key = 'queries')
	`).Scan(
		&ov.Totals.Teachers,
		&ov.Totals.LocalTeachers,
		&ov.Totals.Courses,
		&ov.Totals.Comments,
		&ov.Totals.LocalComments,
		&ov.Totals.Ratings,
		&ov.Totals.PendingSubmissions,
		&ov.Totals.ReportedComments,
		&ov.Totals.HiddenComments,
		&ov.Totals.ActiveAnnouncements,
		&ov.Totals.Visits,
		&ov.Totals.Queries,
	)

	// Crawl checkpoint summary
	_ = s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM crawl_checkpoints WHERE status = 'ok'),
			(SELECT count(*) FROM crawl_checkpoints WHERE status = 'not_found'),
			(SELECT count(*) FROM courses WHERE gpa_synced = TRUE),
			(SELECT max(checked_at) FROM crawl_checkpoints)
	`).Scan(&ov.Crawl.TeachersDone, &ov.Crawl.TeachersNotFound, &ov.Crawl.CoursesDone, &ov.Crawl.LastUpdated)

	// 14-day daily trend (filled with 0 for quiet days)
	trendRows, err := s.pool.Query(ctx, `
		WITH days AS (
			SELECT generate_series(
				date_trunc('day', now()) - interval '13 days',
				date_trunc('day', now()),
				interval '1 day'
			) AS d
		)
		SELECT
			to_char(days.d, 'MM-DD'),
			count(e.id) FILTER (WHERE e.kind IN ('search', 'teacher', 'course')),
			count(e.id) FILTER (WHERE e.kind = 'search'),
			count(e.id) FILTER (WHERE e.kind = 'teacher'),
			count(e.id) FILTER (WHERE e.kind = 'course'),
			count(DISTINCT NULLIF(e.visitor_hash, ''))
		FROM days
		LEFT JOIN access_events e
			ON e.created_at >= days.d AND e.created_at < days.d + interval '1 day'
		GROUP BY days.d
		ORDER BY days.d ASC
	`)
	if err == nil {
		defer trendRows.Close()
		for trendRows.Next() {
			var ds DailyStat
			if err := trendRows.Scan(&ds.Date, &ds.Queries, &ds.Searches, &ds.TeacherViews, &ds.CourseViews, &ds.UV); err == nil {
				ov.DailyTrend = append(ov.DailyTrend, ds)
			}
		}
	}

	// Top hot teachers today
	ov.HotTeachersToday = s.queryHotItems(ctx, `
		SELECT target_key, COALESCE(NULLIF(max(target_label), ''), target_key), count(*)
		FROM access_events
		WHERE kind = 'teacher' AND target_key <> '' AND created_at >= date_trunc('day', now())
		GROUP BY target_key
		ORDER BY count(*) DESC
		LIMIT 10
	`)

	// Top hot teachers 7d
	ov.HotTeachers7d = s.queryHotItems(ctx, `
		SELECT target_key, COALESCE(NULLIF(max(target_label), ''), target_key), count(*)
		FROM access_events
		WHERE kind = 'teacher' AND target_key <> '' AND created_at >= now() - interval '7 days'
		GROUP BY target_key
		ORDER BY count(*) DESC
		LIMIT 10
	`)

	// Top hot search keywords 7d
	ov.HotSearches7d = s.queryHotItems(ctx, `
		SELECT lower(target_key), max(target_key), count(*)
		FROM access_events
		WHERE kind = 'search' AND length(trim(target_key)) > 0 AND created_at >= now() - interval '7 days'
		GROUP BY lower(target_key)
		ORDER BY count(*) DESC
		LIMIT 12
	`)

	// Top hot courses 7d
	ov.HotCourses7d = s.queryHotItems(ctx, `
		SELECT target_key, target_key, count(*)
		FROM access_events
		WHERE kind = 'course' AND target_key <> '' AND created_at >= now() - interval '7 days'
		GROUP BY target_key
		ORDER BY count(*) DESC
		LIMIT 10
	`)

	return ov, nil
}

func (s *Store) queryHotItems(ctx context.Context, sql string) []HotStatItem {
	rows, err := s.pool.Query(ctx, sql)
	if err != nil {
		return []HotStatItem{}
	}
	defer rows.Close()
	out := []HotStatItem{}
	for rows.Next() {
		var item HotStatItem
		if err := rows.Scan(&item.Key, &item.Label, &item.Count); err == nil {
			out = append(out, item)
		}
	}
	return out
}

func (s *Store) AdminListTeachers(ctx context.Context, q, source string, limit, offset int) ([]AdminTeacherRow, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	conds := []string{}
	args := []any{}
	idx := 1

	q = strings.TrimSpace(q)
	if q != "" {
		conds = append(conds, fmt.Sprintf("(name ILIKE $%d OR name_pinyin ILIKE $%d OR college ILIKE $%d OR tid::text = $%d)", idx, idx, idx, idx+1))
		args = append(args, "%"+q+"%", q)
		idx += 2
	}
	if source == "local" || source == "upstream" {
		conds = append(conds, fmt.Sprintf("source = $%d", idx))
		args = append(args, source)
		idx++
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM teachers "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT tid, name, college, title, department, email, office, research_areas, bio,
		       source, upstream_score, upstream_rating_count, local_score_sum, local_rating_count,
		       upstream_comment_count, local_comment_count, created_at
		FROM teachers %s
		ORDER BY CASE WHEN source = 'local' THEN 0 ELSE 1 END, created_at DESC, tid DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]AdminTeacherRow, 0, limit)
	for rows.Next() {
		var tid int64
		var r AdminTeacherRow
		var upScore *float64
		var locSum float64
		var upCount, locCount, upCom, locCom int
		if err := rows.Scan(
			&tid, &r.Name, &r.College, &r.Title, &r.Department, &r.Email, &r.Office, &r.ResearchAreas, &r.Bio,
			&r.Source, &upScore, &upCount, &locSum, &locCount, &upCom, &locCom, &r.CreatedAt,
		); err != nil {
			continue
		}
		r.TID = fmt.Sprintf("%d", tid)
		scoreNum, totalRatings, _, totalComments := computeEffective(upScore, upCount, nil, upCom, locSum, locCount, 0, 0, locCom)
		r.Score = formatScore(scoreNum)
		r.RatingCount = totalRatings
		r.CommentCount = totalComments
		out = append(out, r)
	}
	return out, total, nil
}

type AdminTeacherEdit struct {
	Name          string `json:"name"`
	College       string `json:"college"`
	Title         string `json:"title"`
	Department    string `json:"department"`
	Email         string `json:"email"`
	Office        string `json:"office"`
	ResearchAreas string `json:"researchAreas"`
	Bio           string `json:"bio"`
}

func (s *Store) AdminUpdateTeacher(ctx context.Context, tid int64, in AdminTeacherEdit) error {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return invalid("老师姓名不能为空")
	}
	py, initials := security.NamePinyin(name)
	mk := normalize.TeacherMatchKey(name)
	dsp := normalize.TeacherDisplayName(name)
	ct, err := s.pool.Exec(ctx, `
		UPDATE teachers SET
			name = $2,
			match_key = $3,
			display_name = $4,
			name_pinyin = $5,
			name_initials = $6,
			college = $7,
			title = $8,
			department = $9,
			email = $10,
			office = $11,
			research_areas = $12,
			bio = $13,
			updated_at = now()
		WHERE tid = $1
	`, tid, name, mk, dsp, py, initials,
		strings.TrimSpace(in.College),
		strings.TrimSpace(in.Title),
		strings.TrimSpace(in.Department),
		strings.TrimSpace(in.Email),
		strings.TrimSpace(in.Office),
		strings.TrimSpace(in.ResearchAreas),
		strings.TrimSpace(in.Bio),
	)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AdminDeleteTeacher(ctx context.Context, tid int64) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM teachers WHERE tid = $1`, tid)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AdminListComments(ctx context.Context, filter, q string, limit, offset int) ([]AdminCommentRow, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	conds := []string{}
	args := []any{}
	idx := 1

	switch filter {
	case "reported":
		conds = append(conds, "c.report_count > 0")
	case "local":
		conds = append(conds, "c.source = 'local'")
	case "hidden":
		conds = append(conds, "c.status = 'hidden'")
	}

	q = strings.TrimSpace(q)
	if q != "" {
		conds = append(conds, fmt.Sprintf("(c.content ILIKE $%d OR t.name ILIKE $%d OR c.course_name ILIKE $%d)", idx, idx, idx))
		args = append(args, "%"+q+"%")
		idx++
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM comments c
		LEFT JOIN teachers t ON t.tid = c.tid
	`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderBy := "c.created_at DESC, c.id DESC"
	if filter == "reported" {
		orderBy = "c.report_count DESC, c.created_at DESC"
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT c.id, c.tid, COALESCE(t.name, ''), c.source, c.course_name, c.content, c.status,
		       c.report_count, (c.upstream_likes + c.local_likes - c.local_dislikes), c.created_at
		FROM comments c
		LEFT JOIN teachers t ON t.tid = c.tid
		%s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, where, orderBy, idx, idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]AdminCommentRow, 0, limit)
	for rows.Next() {
		var r AdminCommentRow
		var tid int64
		if err := rows.Scan(
			&r.ID, &tid, &r.TeacherName, &r.Source, &r.CourseName, &r.Content,
			&r.Status, &r.ReportCount, &r.NetVotes, &r.CreatedAt,
		); err != nil {
			continue
		}
		r.TID = fmt.Sprintf("%d", tid)
		out = append(out, r)
	}
	return out, total, nil
}

func (s *Store) AdminSetCommentStatus(ctx context.Context, id int64, status string, clearReports bool) (int64, error) {
	if status != "visible" && status != "hidden" {
		return 0, invalid("无效的评论状态")
	}
	var tid int64
	var err error
	if clearReports {
		err = s.pool.QueryRow(ctx, `
			UPDATE comments SET status = $2, report_count = 0 WHERE id = $1 RETURNING tid
		`, id, status).Scan(&tid)
	} else {
		err = s.pool.QueryRow(ctx, `
			UPDATE comments SET status = $2 WHERE id = $1 RETURNING tid
		`, id, status).Scan(&tid)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	s.recountTeacherComments(ctx, tid)
	return tid, nil
}

func (s *Store) AdminDeleteComment(ctx context.Context, id int64) (int64, error) {
	var tid int64
	err := s.pool.QueryRow(ctx, `DELETE FROM comments WHERE id = $1 RETURNING tid`, id).Scan(&tid)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	s.recountTeacherComments(ctx, tid)
	return tid, nil
}

func (s *Store) recountTeacherComments(ctx context.Context, tid int64) {
	_, _ = s.pool.Exec(ctx, `
		UPDATE teachers SET
			local_comment_count = (SELECT count(*) FROM comments WHERE tid = $1 AND source = 'local' AND status = 'visible'),
			effective_comment_count = GREATEST(
				(SELECT count(*) FROM comments WHERE tid = $1 AND status = 'visible'),
				CASE WHEN comments_synced THEN 0 ELSE upstream_comment_count END +
				(SELECT count(*) FROM comments WHERE tid = $1 AND source = 'local' AND status = 'visible')
			),
			updated_at = now()
		WHERE tid = $1
	`, tid)
}

func (s *Store) AdminListCourses(ctx context.Context, q string, limit, offset int) ([]AdminCourseRow, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	if offset < 0 {
		offset = 0
	}
	where := ""
	args := []any{}
	idx := 1
	q = strings.TrimSpace(q)
	if q != "" {
		where = fmt.Sprintf("WHERE c.name ILIKE $%d OR c.code ILIKE $%d", idx, idx)
		args = append(args, "%"+q+"%")
		idx++
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM courses c "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT c.id, c.name, c.code, c.college, c.source,
		       count(DISTINCT tc.id),
		       AVG(COALESCE(tc.gpa_mean, CASE WHEN tc.local_gpa_count > 0 THEN tc.local_gpa_sum / tc.local_gpa_count ELSE NULL END))
		FROM courses c
		LEFT JOIN teacher_courses tc ON tc.course_id = c.id
		%s
		GROUP BY c.id
		ORDER BY CASE WHEN c.source = 'local' THEN 0 ELSE 1 END, count(DISTINCT tc.id) DESC, c.id DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]AdminCourseRow, 0, limit)
	for rows.Next() {
		var r AdminCourseRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Code, &r.College, &r.Source, &r.TeacherCount, &r.AvgGPA); err == nil {
			out = append(out, r)
		}
	}
	return out, total, nil
}

func (s *Store) AdminDeleteCourse(ctx context.Context, id int64) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `DELETE FROM courses WHERE id = $1 RETURNING name`, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return name, err
}

func (s *Store) AdminListAnnouncements(ctx context.Context) ([]AdminAnnouncementRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, level, title, body, link_url, pinned, active, created_at
		FROM announcements
		ORDER BY pinned DESC, created_at DESC, id DESC
		LIMIT 100
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminAnnouncementRow{}
	for rows.Next() {
		var r AdminAnnouncementRow
		if err := rows.Scan(&r.ID, &r.Level, &r.Title, &r.Body, &r.LinkURL, &r.Pinned, &r.Active, &r.CreatedAt); err == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *Store) AdminCreateAnnouncement(ctx context.Context, level, title, body, linkURL string, pinned, active bool) (*AdminAnnouncementRow, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, invalid("通知标题不能为空")
	}
	if level != "info" && level != "update" && level != "notice" {
		level = "update"
	}
	var r AdminAnnouncementRow
	err := s.pool.QueryRow(ctx, `
		INSERT INTO announcements (level, title, body, link_url, pinned, active)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, level, title, body, link_url, pinned, active, created_at
	`, level, title, strings.TrimSpace(body), strings.TrimSpace(linkURL), pinned, active).Scan(
		&r.ID, &r.Level, &r.Title, &r.Body, &r.LinkURL, &r.Pinned, &r.Active, &r.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) AdminUpdateAnnouncement(ctx context.Context, id int64, level, title, body, linkURL string, pinned, active bool) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return invalid("通知标题不能为空")
	}
	if level != "info" && level != "update" && level != "notice" {
		level = "update"
	}
	ct, err := s.pool.Exec(ctx, `
		UPDATE announcements
		SET level = $2, title = $3, body = $4, link_url = $5, pinned = $6, active = $7
		WHERE id = $1
	`, id, level, title, strings.TrimSpace(body), strings.TrimSpace(linkURL), pinned, active)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AdminDeleteAnnouncement(ctx context.Context, id int64) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM announcements WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
