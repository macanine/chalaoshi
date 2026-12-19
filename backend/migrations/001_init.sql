CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE IF NOT EXISTS campus_signing_key (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    secret TEXT NOT NULL DEFAULT (gen_random_uuid()::text || gen_random_uuid()::text)
);
INSERT INTO campus_signing_key (singleton) VALUES (TRUE) ON CONFLICT DO NOTHING;

-- Sequence for community-created teachers (distinct from upstream tid range < 1,000,000)
CREATE SEQUENCE IF NOT EXISTS local_teacher_tid_seq START WITH 1000000 INCREMENT BY 1;

CREATE TABLE IF NOT EXISTS teachers (
    tid BIGINT PRIMARY KEY,
    name TEXT NOT NULL,
    name_pinyin TEXT NOT NULL DEFAULT '',
    name_initials TEXT NOT NULL DEFAULT '',
    college TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT 'upstream' CHECK (source IN ('upstream', 'local')),

    -- Upstream baseline snapshot (updated only by syncer; never overwrites local community data)
    upstream_score DOUBLE PRECISION,
    upstream_rating_count INT NOT NULL DEFAULT 0,
    upstream_roll_call_rate DOUBLE PRECISION,
    upstream_comment_count INT NOT NULL DEFAULT 0,

    -- Local community delta (ratings, roll-call votes, comments created on this platform)
    local_score_sum DOUBLE PRECISION NOT NULL DEFAULT 0,
    local_rating_count INT NOT NULL DEFAULT 0,
    local_roll_call_yes INT NOT NULL DEFAULT 0,
    local_roll_call_no INT NOT NULL DEFAULT 0,
    local_comment_count INT NOT NULL DEFAULT 0,

    -- Materialized combined display values for fast sorting & filtering
    effective_score DOUBLE PRECISION,
    effective_rating_count INT NOT NULL DEFAULT 0,
    effective_roll_call_rate DOUBLE PRECISION,
    effective_comment_count INT NOT NULL DEFAULT 0,

    view_count BIGINT NOT NULL DEFAULT 0,
    detail_synced BOOLEAN NOT NULL DEFAULT FALSE,
    comments_synced BOOLEAN NOT NULL DEFAULT FALSE,
    last_synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_teachers_name_trgm ON teachers USING gin (name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_teachers_pinyin_trgm ON teachers USING gin (name_pinyin gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_teachers_initials_trgm ON teachers USING gin (name_initials gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_teachers_college ON teachers (college);
CREATE INDEX IF NOT EXISTS idx_teachers_effective_score ON teachers (effective_score DESC NULLS LAST, effective_rating_count DESC);
CREATE INDEX IF NOT EXISTS idx_teachers_name_exact ON teachers (name);

CREATE TABLE IF NOT EXISTS courses (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    code TEXT NOT NULL DEFAULT '',
    college TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT 'upstream' CHECK (source IN ('upstream', 'local')),
    gpa_synced BOOLEAN NOT NULL DEFAULT FALSE,
    last_synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_courses_name_trgm ON courses USING gin (name gin_trgm_ops);

CREATE TABLE IF NOT EXISTS teacher_courses (
    id BIGSERIAL PRIMARY KEY,
    teacher_tid BIGINT REFERENCES teachers(tid) ON DELETE SET NULL,
    teacher_name TEXT NOT NULL,
    course_id BIGINT NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    course_name TEXT NOT NULL,
    gpa_text TEXT NOT NULL DEFAULT 'N/A',
    gpa_mean DOUBLE PRECISION,
    gpa_std DOUBLE PRECISION,
    sample_count_text TEXT NOT NULL DEFAULT '',
    sample_count INT NOT NULL DEFAULT 0,
    local_gpa_sum DOUBLE PRECISION NOT NULL DEFAULT 0,
    local_gpa_count INT NOT NULL DEFAULT 0,
    source TEXT NOT NULL DEFAULT 'upstream' CHECK (source IN ('upstream', 'local')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (course_name, teacher_name)
);

CREATE INDEX IF NOT EXISTS idx_teacher_courses_tid ON teacher_courses (teacher_tid);
CREATE INDEX IF NOT EXISTS idx_teacher_courses_course_name ON teacher_courses (course_name);
CREATE INDEX IF NOT EXISTS idx_teacher_courses_gpa_mean ON teacher_courses (gpa_mean DESC NULLS LAST);

CREATE TABLE IF NOT EXISTS comments (
    id BIGSERIAL PRIMARY KEY,
    tid BIGINT NOT NULL REFERENCES teachers(tid) ON DELETE CASCADE,
    source TEXT NOT NULL DEFAULT 'upstream' CHECK (source IN ('upstream', 'local')),
    upstream_id TEXT,
    course_name TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL,
    tags TEXT[] NOT NULL DEFAULT '{}',
    upstream_likes INT NOT NULL DEFAULT 0,
    local_likes INT NOT NULL DEFAULT 0,
    local_dislikes INT NOT NULL DEFAULT 0,
    author_hash TEXT NOT NULL DEFAULT '',
    report_count INT NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'visible' CHECK (status IN ('visible', 'hidden')),
    published_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_date TEXT NOT NULL DEFAULT to_char(now(), 'YYYY.MM.DD'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_comments_upstream_unique ON comments (upstream_id) WHERE upstream_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_comments_tid_time ON comments (tid, published_at DESC, id DESC) WHERE status = 'visible';
CREATE INDEX IF NOT EXISTS idx_comments_tid_rate ON comments (tid, (upstream_likes + local_likes - local_dislikes) DESC, id DESC) WHERE status = 'visible';
CREATE INDEX IF NOT EXISTS idx_comments_content_trgm ON comments USING gin (content gin_trgm_ops);

CREATE TABLE IF NOT EXISTS teacher_ratings (
    tid BIGINT NOT NULL REFERENCES teachers(tid) ON DELETE CASCADE,
    voter_hash TEXT NOT NULL,
    score SMALLINT CHECK (score IS NULL OR (score >= 1 AND score <= 10)),
    roll_call SMALLINT NOT NULL DEFAULT 0 CHECK (roll_call IN (-1, 0, 1)),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tid, voter_hash)
);

CREATE INDEX IF NOT EXISTS idx_teacher_ratings_tid ON teacher_ratings (tid);

CREATE TABLE IF NOT EXISTS comment_votes (
    comment_id BIGINT NOT NULL REFERENCES comments(id) ON DELETE CASCADE,
    voter_hash TEXT NOT NULL,
    vote SMALLINT NOT NULL CHECK (vote IN (-1, 1)),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, voter_hash)
);

CREATE TABLE IF NOT EXISTS gpa_reports (
    id BIGSERIAL PRIMARY KEY,
    course_name TEXT NOT NULL,
    teacher_name TEXT NOT NULL,
    teacher_tid BIGINT REFERENCES teachers(tid) ON DELETE SET NULL,
    gpa DOUBLE PRECISION NOT NULL CHECK (gpa >= 0 AND gpa <= 5),
    voter_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (course_name, teacher_name, voter_hash)
);

CREATE TABLE IF NOT EXISTS recent_queries (
    kind TEXT NOT NULL CHECK (kind IN ('teacher', 'course')),
    item_key TEXT NOT NULL,
    tid BIGINT,
    name TEXT NOT NULL,
    college TEXT NOT NULL DEFAULT '',
    hit_count BIGINT NOT NULL DEFAULT 1,
    last_hit_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, item_key)
);

CREATE INDEX IF NOT EXISTS idx_recent_queries_kind_time ON recent_queries (kind, last_hit_at DESC);

-- Tracks full-crawl progress so upstream scans are 100% resumable without re-probing 404 IDs
CREATE TABLE IF NOT EXISTS crawl_checkpoints (
    tid BIGINT PRIMARY KEY,
    status TEXT NOT NULL CHECK (status IN ('ok', 'not_found', 'error')),
    checked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Rich faculty profile fields (idempotent migration for existing databases)
ALTER TABLE teachers ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT '';
ALTER TABLE teachers ADD COLUMN IF NOT EXISTS department TEXT NOT NULL DEFAULT '';
ALTER TABLE teachers DROP COLUMN IF EXISTS homepage_url;
ALTER TABLE teachers ADD COLUMN IF NOT EXISTS email TEXT NOT NULL DEFAULT '';
ALTER TABLE teachers ADD COLUMN IF NOT EXISTS office TEXT NOT NULL DEFAULT '';
ALTER TABLE teachers ADD COLUMN IF NOT EXISTS research_areas TEXT NOT NULL DEFAULT '';
ALTER TABLE teachers ADD COLUMN IF NOT EXISTS bio TEXT NOT NULL DEFAULT '';

-- Site-wide announcements
CREATE TABLE IF NOT EXISTS announcements (
    id BIGSERIAL PRIMARY KEY,
    level TEXT NOT NULL DEFAULT 'info' CHECK (level IN ('info', 'update', 'notice')),
    title TEXT NOT NULL,
    body TEXT NOT NULL DEFAULT '',
    link_url TEXT NOT NULL DEFAULT '',
    pinned BOOLEAN NOT NULL DEFAULT TRUE,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO announcements (level, title, body, pinned, active)
SELECT
    'update',
    '查老师 Pro 本地全量库上线 · 浙大校园网 IP 可匿名评教、打分与补充课程',
    '查老师 Pro 正持续将全校历史教评与课程绩点沉淀至本地数据库，原站波动不再影响查询。进入任意老师详情页可按课程筛选评价或匿名贡献最新选课体验。',
    TRUE,
    TRUE
WHERE NOT EXISTS (SELECT 1 FROM announcements);

-- Community moderation queue (teachers, courses, GPA reports, profile edits require admin review)
CREATE TABLE IF NOT EXISTS submissions (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('teacher', 'course', 'gpa', 'profile')),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    target_tid BIGINT,
    target_label TEXT NOT NULL DEFAULT '',
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    submitter_ip TEXT NOT NULL DEFAULT '',
    voter_hash TEXT NOT NULL DEFAULT '',
    review_note TEXT NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_submissions_status_created ON submissions (status, created_at DESC);

-- Lightweight query & visit analytics telemetry
CREATE TABLE IF NOT EXISTS access_events (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('search', 'teacher', 'course', 'api', 'visit')),
    target_key TEXT NOT NULL DEFAULT '',
    target_label TEXT NOT NULL DEFAULT '',
    visitor_hash TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_access_events_created ON access_events (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_access_events_kind_created ON access_events (kind, created_at DESC);

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'access_events_kind_check'
          AND pg_get_constraintdef(oid) NOT LIKE '%visit%'
    ) THEN
        ALTER TABLE access_events DROP CONSTRAINT access_events_kind_check;
        ALTER TABLE access_events
            ADD CONSTRAINT access_events_kind_check
            CHECK (kind IN ('search', 'teacher', 'course', 'api', 'visit'));
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS site_counters (
    key TEXT PRIMARY KEY,
    value BIGINT NOT NULL DEFAULT 0
);
INSERT INTO site_counters (key, value)
SELECT 'visits', count(*) FROM access_events WHERE kind = 'visit'
ON CONFLICT (key) DO NOTHING;
INSERT INTO site_counters (key, value)
SELECT 'queries', count(*) FROM access_events WHERE kind IN ('search', 'teacher', 'course')
ON CONFLICT (key) DO NOTHING;

-- Canonical normalization & unified display columns (non-destructive; keeps raw upstream names intact)
ALTER TABLE courses ADD COLUMN IF NOT EXISTS canonical_key TEXT NOT NULL DEFAULT '';
ALTER TABLE courses ADD COLUMN IF NOT EXISTS display_name TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_courses_canonical_key ON courses (canonical_key);
CREATE INDEX IF NOT EXISTS idx_courses_canonical_key_trgm ON courses USING gin (canonical_key gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_courses_display_name_trgm ON courses USING gin (display_name gin_trgm_ops);

ALTER TABLE teachers ADD COLUMN IF NOT EXISTS match_key TEXT NOT NULL DEFAULT '';
ALTER TABLE teachers ADD COLUMN IF NOT EXISTS display_name TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_teachers_match_key ON teachers (match_key);

-- Canonical redirect aliases for merged duplicate teacher IDs
CREATE TABLE IF NOT EXISTS teacher_aliases (
    alias_tid BIGINT PRIMARY KEY,
    canonical_tid BIGINT NOT NULL REFERENCES teachers(tid) ON DELETE CASCADE,
    reason TEXT NOT NULL DEFAULT '',
    merged_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_teacher_aliases_canonical ON teacher_aliases (canonical_tid);




