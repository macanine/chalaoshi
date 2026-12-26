package store

import (
	"context"
	"time"
)

// SearchTeacherRow is a compact row loaded into the in-memory search engine snapshot.
type SearchTeacherRow struct {
	TID           int64
	Name          string
	DisplayName   string
	College       string
	Title         string
	Department    string
	ResearchAreas string
	Source        string
	Score         *float64
	RatingCount   int
	CommentCount  int
	RollCallRate  *float64
}

// SearchCourseRow is a compact raw course row loaded into the in-memory search engine snapshot.
type SearchCourseRow struct {
	ID              int64
	Name            string
	EnglishName     string
	CanonicalKey    string
	DisplayName     string
	Code            string
	OldCode         string
	AllCodes        []string
	College         string
	Credits         *float64
	WeeklyHours     string
	Category        string
	GeneralGroup    string
	GeneralBadge    string
	CertTypes       []string
	ProgramTags     []string
	HasPrerequisite *bool
	Status          string
	LatestTerm      string
	SubTerm         string
	Source          string
}

// SearchLinkRow links a teacher and a course with GPA/sample stats for snapshot indexing.
type SearchLinkRow struct {
	TeacherTID  *int64
	CourseID    int64
	CourseName  string
	GPAMean     *float64
	SampleCount int
}

// SearchSnapshotData holds the raw database rows needed to build an immutable search snapshot.
type SearchSnapshotData struct {
	Teachers []SearchTeacherRow
	Courses  []SearchCourseRow
	Links    []SearchLinkRow
}

// LoadSearchSnapshot reads all teachers, courses, and teacher-course links in three lean sequential
// table scans (no joins, no aggregations, ~30ms for ~10k teachers + ~5.5k courses).
func (s *Store) LoadSearchSnapshot(ctx context.Context) (*SearchSnapshotData, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	out := &SearchSnapshotData{
		Teachers: make([]SearchTeacherRow, 0, 12000),
		Courses:  make([]SearchCourseRow, 0, 6000),
		Links:    make([]SearchLinkRow, 0, 24000),
	}

	tRows, err := s.pool.Query(ctx, `
		SELECT tid, name, COALESCE(NULLIF(display_name, ''), name), college, title, department,
		       research_areas, source, effective_score, effective_rating_count,
		       effective_comment_count, effective_roll_call_rate
		FROM teachers
	`)
	if err != nil {
		return nil, err
	}
	for tRows.Next() {
		var r SearchTeacherRow
		if err := tRows.Scan(
			&r.TID, &r.Name, &r.DisplayName, &r.College, &r.Title, &r.Department,
			&r.ResearchAreas, &r.Source, &r.Score, &r.RatingCount,
			&r.CommentCount, &r.RollCallRate,
		); err != nil {
			tRows.Close()
			return nil, err
		}
		out.Teachers = append(out.Teachers, r)
	}
	tRows.Close()
	if err := tRows.Err(); err != nil {
		return nil, err
	}

	cRows, err := s.pool.Query(ctx, `
		SELECT id, name, english_name, COALESCE(NULLIF(canonical_key, ''), name),
		       COALESCE(NULLIF(display_name, ''), name),
		       code, old_code, COALESCE(all_codes, '{}'), college,
		       credits, weekly_hours, category, general_group, general_badge,
		       COALESCE(cert_types, '{}'), COALESCE(program_tags, '{}'),
		       has_prerequisite, status, latest_term, sub_term, source
		FROM courses
	`)
	if err != nil {
		return nil, err
	}
	for cRows.Next() {
		var r SearchCourseRow
		if err := cRows.Scan(
			&r.ID, &r.Name, &r.EnglishName, &r.CanonicalKey, &r.DisplayName,
			&r.Code, &r.OldCode, &r.AllCodes, &r.College,
			&r.Credits, &r.WeeklyHours, &r.Category, &r.GeneralGroup, &r.GeneralBadge,
			&r.CertTypes, &r.ProgramTags,
			&r.HasPrerequisite, &r.Status, &r.LatestTerm, &r.SubTerm, &r.Source,
		); err != nil {
			cRows.Close()
			return nil, err
		}
		out.Courses = append(out.Courses, r)
	}
	cRows.Close()
	if err := cRows.Err(); err != nil {
		return nil, err
	}

	lRows, err := s.pool.Query(ctx, `
		SELECT teacher_tid, course_id, course_name, gpa_mean, sample_count
		FROM teacher_courses
	`)
	if err != nil {
		return nil, err
	}
	for lRows.Next() {
		var r SearchLinkRow
		if err := lRows.Scan(&r.TeacherTID, &r.CourseID, &r.CourseName, &r.GPAMean, &r.SampleCount); err != nil {
			lRows.Close()
			return nil, err
		}
		out.Links = append(out.Links, r)
	}
	lRows.Close()
	if err := lRows.Err(); err != nil {
		return nil, err
	}

	return out, nil
}
