-- Full ZJU historical & current course repository + teaching sections + catalog teachers (idempotent).

-- Allow 'catalog' source on teachers and teacher_courses alongside 'upstream' and 'local'.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'teachers_source_check'
          AND pg_get_constraintdef(oid) NOT LIKE '%catalog%'
    ) THEN
        ALTER TABLE teachers DROP CONSTRAINT teachers_source_check;
        ALTER TABLE teachers
            ADD CONSTRAINT teachers_source_check
            CHECK (source IN ('upstream', 'local', 'catalog'));
    END IF;
END $$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'teacher_courses_source_check'
          AND pg_get_constraintdef(oid) NOT LIKE '%catalog%'
    ) THEN
        ALTER TABLE teacher_courses DROP CONSTRAINT teacher_courses_source_check;
        ALTER TABLE teacher_courses
            ADD CONSTRAINT teacher_courses_source_check
            CHECK (source IN ('upstream', 'local', 'catalog'));
    END IF;
END $$;

-- Extended official course metadata from ZJU course repository (N151040) & historical offerings (N159035).
ALTER TABLE courses ADD COLUMN IF NOT EXISTS english_name TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS course_type TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS total_hours TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS prerequisites TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS allow_exempt TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS allow_makeup TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS recommended_grade TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS textbooks TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS terms_offered TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS first_term TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_courses_english_name_trgm ON courses USING gin (english_name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_courses_terms_offered ON courses USING gin (terms_offered);

-- Official teaching sections across all ZJU terms (2002-2027), deduplicated by xkkh.
CREATE TABLE IF NOT EXISTS course_sections (
    xkkh TEXT PRIMARY KEY,
    term TEXT NOT NULL,
    term_label TEXT NOT NULL DEFAULT '',
    sub_term TEXT NOT NULL DEFAULT '',
    course_code TEXT NOT NULL DEFAULT '',
    course_name TEXT NOT NULL,
    canonical_key TEXT NOT NULL DEFAULT '',
    course_id BIGINT REFERENCES courses(id) ON DELETE SET NULL,
    teacher_names TEXT[] NOT NULL DEFAULT '{}',
    teacher_tids BIGINT[] NOT NULL DEFAULT '{}',
    college TEXT NOT NULL DEFAULT '',
    credits DOUBLE PRECISION,
    weekly_hours TEXT NOT NULL DEFAULT '',
    total_hours TEXT NOT NULL DEFAULT '',
    schedule TEXT NOT NULL DEFAULT '',
    location TEXT NOT NULL DEFAULT '',
    campus TEXT NOT NULL DEFAULT '',
    exam_time TEXT NOT NULL DEFAULT '',
    midterm_time TEXT NOT NULL DEFAULT '',
    enrolled_count INT NOT NULL DEFAULT 0,
    category TEXT NOT NULL DEFAULT '',
    general_group TEXT NOT NULL DEFAULT '',
    major_target TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_course_sections_ck_term ON course_sections (canonical_key, term DESC, xkkh ASC);
CREATE INDEX IF NOT EXISTS idx_course_sections_course_id ON course_sections (course_id, term DESC);
CREATE INDEX IF NOT EXISTS idx_course_sections_teacher_tids ON course_sections USING gin (teacher_tids);
CREATE INDEX IF NOT EXISTS idx_course_sections_teacher_names ON course_sections USING gin (teacher_names);
CREATE INDEX IF NOT EXISTS idx_course_sections_term ON course_sections (term DESC);
CREATE INDEX IF NOT EXISTS idx_course_sections_code ON course_sections (course_code);
CREATE INDEX IF NOT EXISTS idx_course_sections_campus ON course_sections (campus) WHERE campus <> '';
