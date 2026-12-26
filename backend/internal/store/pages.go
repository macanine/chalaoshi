package store

import (
	"context"
	"errors"

	"chalaoshi-backend/internal/normalize"

	"github.com/jackc/pgx/v5"
)

type PageSummary struct {
	Name     string
	College  string
	Code     string
	Credits  *float64
	Category string
	Comments int
	Related  []string
}

func (s *Store) PageSummary(ctx context.Context, tid int64, course string) (PageSummary, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	var summary PageSummary
	var err error
	if tid > 0 {
		err = s.pool.QueryRow(ctx, `
			SELECT COALESCE(NULLIF(display_name, ''), name), college, effective_comment_count,
				ARRAY(
					SELECT DISTINCT COALESCE(NULLIF(c.display_name, ''), tc.course_name)
					FROM teacher_courses tc
					LEFT JOIN courses c ON c.id = tc.course_id
					WHERE tc.teacher_tid = $1
					LIMIT 5
				)
			FROM teachers WHERE tid = $1`, tid).Scan(&summary.Name, &summary.College, &summary.Comments, &summary.Related)
	} else {
		ck := normalize.CourseCanonicalKey(course)
		err = s.pool.QueryRow(ctx, `
			SELECT
				COALESCE(NULLIF(MAX(CASE WHEN c.display_name <> '' THEN c.display_name END), ''), $2),
				COALESCE(MAX(NULLIF(c.college, '')), ''),
				COALESCE(MAX(NULLIF(c.code, '')), ''),
				MAX(c.credits),
				COALESCE(MAX(NULLIF(c.category, '')), ''),
				ARRAY(
					SELECT tc.teacher_name
					FROM teacher_courses tc
					JOIN courses c2 ON c2.id = tc.course_id
					WHERE ($1 <> '' AND c2.canonical_key = $1)
					   OR c2.name = $2
					   OR UPPER(c2.code) = UPPER($2)
					   OR UPPER(c2.old_code) = UPPER($2)
					   OR UPPER($2) = ANY(c2.all_codes)
					GROUP BY tc.teacher_name
					ORDER BY MAX(tc.sample_count) DESC, tc.teacher_name
					LIMIT 5
				)
			FROM courses c
			WHERE ($1 <> '' AND c.canonical_key = $1)
			   OR c.name = $2
			   OR UPPER(c.code) = UPPER($2)
			   OR UPPER(c.old_code) = UPPER($2)
			   OR UPPER($2) = ANY(c.all_codes)
			HAVING COUNT(*) > 0`, ck, course).Scan(&summary.Name, &summary.College, &summary.Code, &summary.Credits, &summary.Category, &summary.Related)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return summary, ErrNotFound
	}
	return summary, err
}

type SitemapEntry struct {
	Kind  string
	Value string
}

func (s *Store) SitemapEntries(ctx context.Context) ([]SitemapEntry, error) {
	ctx, cancel := readCtx(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT 'teacher', tid::text FROM teachers WHERE tid > 0 AND name <> ''
		UNION ALL
		SELECT 'course', dname FROM (
			SELECT DISTINCT ON (COALESCE(NULLIF(canonical_key, ''), name))
				COALESCE(NULLIF(display_name, ''), name) AS dname
			FROM courses
			WHERE char_length(COALESCE(NULLIF(display_name, ''), name)) BETWEEN 1 AND 80
			  AND name NOT IN ('.', '..')
			ORDER BY COALESCE(NULLIF(canonical_key, ''), name), id ASC
		) dedup_courses
		ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SitemapEntry])
}
