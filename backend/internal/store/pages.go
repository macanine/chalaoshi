package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type PageSummary struct {
	Name     string
	College  string
	Comments int
	Related  []string
}

func (s *Store) PageSummary(ctx context.Context, tid int64, course string) (PageSummary, error) {
	var summary PageSummary
	var err error
	if tid > 0 {
		err = s.pool.QueryRow(ctx, `
			SELECT name, college, effective_comment_count,
				ARRAY(SELECT course_name FROM teacher_courses WHERE teacher_tid = $1 ORDER BY sample_count DESC, course_name LIMIT 5)
			FROM teachers WHERE tid = $1`, tid).Scan(&summary.Name, &summary.College, &summary.Comments, &summary.Related)
	} else {
		err = s.pool.QueryRow(ctx, `
			SELECT name, college,
				ARRAY(SELECT teacher_name FROM teacher_courses WHERE course_name = $1 ORDER BY sample_count DESC, teacher_name LIMIT 5)
			FROM courses WHERE name = $1`, course).Scan(&summary.Name, &summary.College, &summary.Related)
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
	rows, err := s.pool.Query(ctx, `
		SELECT 'teacher', tid::text FROM teachers WHERE tid > 0 AND name <> ''
		UNION ALL
		SELECT 'course', name FROM courses WHERE char_length(name) BETWEEN 1 AND 80 AND name NOT IN ('.', '..')
		ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SitemapEntry])
}
