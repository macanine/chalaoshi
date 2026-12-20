-- Performance indexes for the hot read paths. Idempotent (IF NOT EXISTS) and plain CREATE INDEX on
-- purpose: the runner executes the file as one multi-statement simple query, which PostgreSQL runs
-- inside an implicit transaction, and CREATE INDEX CONCURRENTLY cannot run there. The tables are
-- small (tens of thousands of rows), so the brief build lock at startup is negligible.

-- Course pages, course search/aggregation and the courses -> teacher_courses ON DELETE CASCADE all
-- filter or join on teacher_courses.course_id, which had no index (full scans of teacher_courses).
CREATE INDEX IF NOT EXISTS idx_teacher_courses_course_id ON teacher_courses (course_id);

-- Teacher detail loads courses with `teacher_tid = $1 OR (teacher_tid IS NULL AND teacher_name = $2)`
-- and the syncer links `teacher_name = $x AND teacher_tid IS NULL` rows; this lets the planner use a
-- BitmapOr instead of scanning every unlinked row.
CREATE INDEX IF NOT EXISTS idx_teacher_courses_unlinked_name ON teacher_courses (teacher_name) WHERE teacher_tid IS NULL;

-- Browse sorts that previously needed a full scan + top-N sort of teachers: default / ratings_desc and
-- comments_desc. (view_count is intentionally NOT indexed: it is bumped on every teacher view and an
-- index on it would defeat HOT updates.)
CREATE INDEX IF NOT EXISTS idx_teachers_rating_count ON teachers (effective_rating_count DESC, effective_score DESC NULLS LAST, tid ASC);
CREATE INDEX IF NOT EXISTS idx_teachers_comment_count ON teachers (effective_comment_count DESC, effective_rating_count DESC);
