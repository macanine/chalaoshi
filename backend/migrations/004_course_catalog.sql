-- Official ZJU course catalog enrichment (idempotent).
-- Adds structured course metadata columns to `courses` and creates `course_catalog`
-- to losslessly store per-term, per-code official offerings (including multi-code courses).

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'courses_source_check'
          AND pg_get_constraintdef(oid) NOT LIKE '%catalog%'
    ) THEN
        ALTER TABLE courses DROP CONSTRAINT courses_source_check;
        ALTER TABLE courses
            ADD CONSTRAINT courses_source_check
            CHECK (source IN ('upstream', 'local', 'catalog'));
    END IF;
END $$;

ALTER TABLE courses ADD COLUMN IF NOT EXISTS old_code TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS all_codes TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS credits DOUBLE PRECISION;
ALTER TABLE courses ADD COLUMN IF NOT EXISTS weekly_hours TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS category TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS general_group TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS general_badge TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS cert_types TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS program_tags TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS has_prerequisite BOOLEAN;
ALTER TABLE courses ADD COLUMN IF NOT EXISTS latest_term TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS sub_term TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_courses_old_code_trgm ON courses USING gin (old_code gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_courses_all_codes ON courses USING gin (all_codes);
CREATE INDEX IF NOT EXISTS idx_courses_college_trgm ON courses USING gin (college gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_courses_category ON courses (category) WHERE category <> '';
CREATE INDEX IF NOT EXISTS idx_courses_general_group ON courses (general_group) WHERE general_group <> '';
CREATE INDEX IF NOT EXISTS idx_courses_cert_types ON courses USING gin (cert_types);
CREATE INDEX IF NOT EXISTS idx_courses_program_tags ON courses USING gin (program_tags);

CREATE TABLE IF NOT EXISTS course_catalog (
    id BIGSERIAL PRIMARY KEY,
    term TEXT NOT NULL,
    term_label TEXT NOT NULL DEFAULT '',
    code TEXT NOT NULL,
    old_code TEXT NOT NULL DEFAULT '',
    display_code TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    canonical_key TEXT NOT NULL DEFAULT '',
    course_id BIGINT REFERENCES courses(id) ON DELETE SET NULL,
    credits DOUBLE PRECISION,
    weekly_hours TEXT NOT NULL DEFAULT '',
    college TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT '',
    general_group TEXT NOT NULL DEFAULT '',
    general_badge TEXT NOT NULL DEFAULT '',
    cert_types TEXT[] NOT NULL DEFAULT '{}',
    program_tags TEXT[] NOT NULL DEFAULT '{}',
    has_prerequisite BOOLEAN NOT NULL DEFAULT FALSE,
    sub_term TEXT NOT NULL DEFAULT '',
    source_tabs TEXT[] NOT NULL DEFAULT '{}',
    fetched_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (term, code)
);

CREATE INDEX IF NOT EXISTS idx_course_catalog_canonical_key ON course_catalog (canonical_key);
CREATE INDEX IF NOT EXISTS idx_course_catalog_course_id ON course_catalog (course_id);
CREATE INDEX IF NOT EXISTS idx_course_catalog_code ON course_catalog (code);
CREATE INDEX IF NOT EXISTS idx_course_catalog_old_code ON course_catalog (old_code) WHERE old_code <> '';
CREATE INDEX IF NOT EXISTS idx_course_catalog_college ON course_catalog (college) WHERE college <> '';
CREATE INDEX IF NOT EXISTS idx_course_catalog_category ON course_catalog (category) WHERE category <> '';
CREATE INDEX IF NOT EXISTS idx_course_catalog_cert_types ON course_catalog USING gin (cert_types);
CREATE INDEX IF NOT EXISTS idx_course_catalog_program_tags ON course_catalog USING gin (program_tags);
