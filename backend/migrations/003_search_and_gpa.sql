-- Search & GPA accuracy enhancements (idempotent).

-- Trigram indexes for SQL fallback search paths (college, course code, teacher display_name).
CREATE INDEX IF NOT EXISTS idx_teachers_college_trgm ON teachers USING gin (college gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_teachers_display_name_trgm ON teachers USING gin (display_name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_courses_code_trgm ON courses USING gin (code gin_trgm_ops);

-- Speeds up course-filtered comments on teacher detail pages.
CREATE INDEX IF NOT EXISTS idx_comments_tid_course ON comments (tid, course_name) WHERE status = 'visible' AND course_name <> '';

-- Preserve upstream GPA baseline so repeated local GPA reports never double-count local_gpa_sum.
ALTER TABLE teacher_courses ADD COLUMN IF NOT EXISTS upstream_gpa_mean DOUBLE PRECISION;
ALTER TABLE teacher_courses ADD COLUMN IF NOT EXISTS upstream_sample_count INT NOT NULL DEFAULT 0;

UPDATE teacher_courses
SET
    upstream_gpa_mean = gpa_mean,
    upstream_sample_count = sample_count
WHERE source = 'upstream'
  AND upstream_gpa_mean IS NULL
  AND gpa_mean IS NOT NULL;
