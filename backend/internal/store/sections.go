package store

import (
	"context"
	"strconv"

	"chalaoshi-backend/internal/normalize"

	"github.com/jackc/pgx/v5"
)

func scanCourseSection(rows pgx.Rows) (CourseSection, error) {
	var (
		s    CourseSection
		tids []int64
	)
	if err := rows.Scan(
		&s.Xkkh, &s.Term, &s.TermLabel, &s.SubTerm,
		&s.CourseCode, &s.CourseName, &s.TeacherNames, &tids,
		&s.College, &s.Credits, &s.WeeklyHours,
		&s.Schedule, &s.Location, &s.Campus,
		&s.ExamTime, &s.MidtermTime, &s.Enrolled, &s.MajorTarget,
	); err != nil {
		return s, err
	}
	s.TeacherNames = nonNil(s.TeacherNames)
	if len(tids) > 0 {
		s.TeacherTIDs = make([]string, len(tids))
		for i, id := range tids {
			s.TeacherTIDs[i] = strconv.FormatInt(id, 10)
		}
	}
	return s, nil
}

// loadCourseSectionSummary returns all distinct terms (newest first), total section count,
// and the teaching sections for the requested term (or latest term when term == "").
func (s *Store) loadCourseSectionSummary(ctx context.Context, canonicalKey, term string, limit int) ([]SectionTermOption, int, []CourseSection, error) {
	if canonicalKey == "" {
		return nil, 0, nil, nil
	}
	if limit <= 0 || limit > 300 {
		limit = 120
	}

	tRows, err := s.pool.Query(ctx, `
		SELECT term, term_label, COUNT(*)::int
		FROM course_sections
		WHERE canonical_key = $1
		GROUP BY term, term_label
		ORDER BY term DESC
	`, canonicalKey)
	if err != nil {
		return nil, 0, nil, err
	}
	var terms []SectionTermOption
	total := 0
	for tRows.Next() {
		var opt SectionTermOption
		if err := tRows.Scan(&opt.Term, &opt.TermLabel, &opt.Count); err != nil {
			tRows.Close()
			return nil, 0, nil, err
		}
		total += opt.Count
		terms = append(terms, opt)
	}
	tRows.Close()
	if err := tRows.Err(); err != nil {
		return nil, 0, nil, err
	}
	if len(terms) == 0 {
		return nil, 0, nil, nil
	}

	selectedTerm := term
	if selectedTerm == "" {
		selectedTerm = terms[0].Term
	}

	var rows pgx.Rows
	if selectedTerm == "all" {
		rows, err = s.pool.Query(ctx, `
			SELECT xkkh, term, term_label, sub_term,
			       course_code, course_name, COALESCE(teacher_names, '{}'), COALESCE(teacher_tids, '{}'),
			       college, credits, weekly_hours,
			       schedule, location, campus,
			       exam_time, midterm_time, enrolled_count, major_target
			FROM course_sections
			WHERE canonical_key = $1
			ORDER BY term DESC, enrolled_count DESC, xkkh ASC
			LIMIT $2
		`, canonicalKey, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT xkkh, term, term_label, sub_term,
			       course_code, course_name, COALESCE(teacher_names, '{}'), COALESCE(teacher_tids, '{}'),
			       college, credits, weekly_hours,
			       schedule, location, campus,
			       exam_time, midterm_time, enrolled_count, major_target
			FROM course_sections
			WHERE canonical_key = $1 AND term = $2
			ORDER BY enrolled_count DESC, xkkh ASC
			LIMIT $3
		`, canonicalKey, selectedTerm, limit)
	}
	if err != nil {
		return terms, total, nil, err
	}
	defer rows.Close()

	sections := make([]CourseSection, 0, 16)
	for rows.Next() {
		sec, err := scanCourseSection(rows)
		if err != nil {
			return terms, total, nil, err
		}
		sections = append(sections, sec)
	}
	return terms, total, sections, rows.Err()
}

// GetCourseSections returns teaching sections for a course (by name or code) filtered by term.
func (s *Store) GetCourseSections(ctx context.Context, courseName, term string, limit int) (SectionsPage, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	ck := normalize.CourseCanonicalKey(courseName)

	// Resolve canonical_key if caller passed a course code
	var resolvedCK string
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(canonical_key, ''), name)
		FROM courses
		WHERE ($1 <> '' AND canonical_key = $1)
		   OR name = $2
		   OR UPPER(code) = UPPER($2)
		   OR UPPER(old_code) = UPPER($2)
		   OR UPPER($2) = ANY(all_codes)
		ORDER BY (canonical_key = $1) DESC, id ASC
		LIMIT 1
	`, ck, courseName).Scan(&resolvedCK)
	if err == nil && resolvedCK != "" {
		ck = resolvedCK
	}

	terms, total, sections, err := s.loadCourseSectionSummary(ctx, ck, term, limit)
	if err != nil {
		return SectionsPage{}, err
	}
	activeTerm := term
	if activeTerm == "" && len(terms) > 0 {
		activeTerm = terms[0].Term
	}
	return SectionsPage{
		Term:     activeTerm,
		Terms:    nonNil(terms),
		Total:    total,
		Sections: nonNil(sections),
	}, nil
}

// loadTeacherSectionSummary returns all distinct terms taught by a teacher (newest first),
// total section count, and teaching sections for the requested term (or latest term).
func (s *Store) loadTeacherSectionSummary(ctx context.Context, tid int64, term string, limit int) ([]SectionTermOption, int, []CourseSection, error) {
	if tid <= 0 {
		return nil, 0, nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 60
	}

	tRows, err := s.pool.Query(ctx, `
		SELECT term, term_label, COUNT(*)::int
		FROM course_sections
		WHERE $1 = ANY(teacher_tids)
		GROUP BY term, term_label
		ORDER BY term DESC
	`, tid)
	if err != nil {
		return nil, 0, nil, err
	}
	var terms []SectionTermOption
	total := 0
	for tRows.Next() {
		var opt SectionTermOption
		if err := tRows.Scan(&opt.Term, &opt.TermLabel, &opt.Count); err != nil {
			tRows.Close()
			return nil, 0, nil, err
		}
		total += opt.Count
		terms = append(terms, opt)
	}
	tRows.Close()
	if err := tRows.Err(); err != nil {
		return nil, 0, nil, err
	}
	if len(terms) == 0 {
		return nil, 0, nil, nil
	}

	selectedTerm := term
	if selectedTerm == "" {
		selectedTerm = terms[0].Term
	}

	var rows pgx.Rows
	if selectedTerm == "all" {
		rows, err = s.pool.Query(ctx, `
			SELECT xkkh, term, term_label, sub_term,
			       course_code, course_name, COALESCE(teacher_names, '{}'), COALESCE(teacher_tids, '{}'),
			       college, credits, weekly_hours,
			       schedule, location, campus,
			       exam_time, midterm_time, enrolled_count, major_target
			FROM course_sections
			WHERE $1 = ANY(teacher_tids)
			ORDER BY term DESC, enrolled_count DESC, xkkh ASC
			LIMIT $2
		`, tid, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT xkkh, term, term_label, sub_term,
			       course_code, course_name, COALESCE(teacher_names, '{}'), COALESCE(teacher_tids, '{}'),
			       college, credits, weekly_hours,
			       schedule, location, campus,
			       exam_time, midterm_time, enrolled_count, major_target
			FROM course_sections
			WHERE $1 = ANY(teacher_tids) AND term = $2
			ORDER BY enrolled_count DESC, xkkh ASC
			LIMIT $3
		`, tid, selectedTerm, limit)
	}
	if err != nil {
		return terms, total, nil, err
	}
	defer rows.Close()

	sections := make([]CourseSection, 0, 12)
	for rows.Next() {
		sec, err := scanCourseSection(rows)
		if err != nil {
			return terms, total, nil, err
		}
		sections = append(sections, sec)
	}
	return terms, total, sections, rows.Err()
}

// GetTeacherSections returns teaching sections for a teacher filtered by term.
func (s *Store) GetTeacherSections(ctx context.Context, tid int64, term string, limit int) (SectionsPage, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	terms, total, sections, err := s.loadTeacherSectionSummary(ctx, tid, term, limit)
	if err != nil {
		return SectionsPage{}, err
	}
	activeTerm := term
	if activeTerm == "" && len(terms) > 0 {
		activeTerm = terms[0].Term
	}
	return SectionsPage{
		Term:     activeTerm,
		Terms:    nonNil(terms),
		Total:    total,
		Sections: nonNil(sections),
	}, nil
}
