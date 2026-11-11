-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE employers (
    id              bigserial PRIMARY KEY,
    display_name    text NOT NULL,
    normalized_name text NOT NULL UNIQUE,
    domain          text,
    hq_country      text,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE boards (
    id                   bigserial PRIMARY KEY,
    employer_id          bigint NOT NULL REFERENCES employers(id),
    ats                  text NOT NULL,
    token                text NOT NULL,
    status               text NOT NULL DEFAULT 'active', -- active | quarantined
    consecutive_failures int NOT NULL DEFAULT 0,
    quarantined_until    timestamptz,
    last_ok_at           timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (ats, token)
);

CREATE TABLE jobs (
    id                    bigserial PRIMARY KEY,
    board_id              bigint NOT NULL REFERENCES boards(id),
    external_id           text NOT NULL,
    title                 text NOT NULL,
    url                   text NOT NULL,
    location_raw          text NOT NULL DEFAULT '',
    country               text,
    city                  text,
    work_mode             text NOT NULL DEFAULT 'unknown',
    role_family           text NOT NULL DEFAULT 'other',
    hire_type             text NOT NULL DEFAULT 'experienced',
    yoe_min               int,
    yoe_max               int,
    salary_min            double precision,
    salary_max            double precision,
    salary_currency       text,
    salary_period         text,
    posted_at             timestamptz,
    posted_at_source      text NOT NULL DEFAULT 'inferred',
    first_seen_at         timestamptz NOT NULL,
    last_seen_at          timestamptz NOT NULL,
    sort_at               timestamptz NOT NULL,
    status                text NOT NULL DEFAULT 'open', -- open | closed
    closed_reason         text,                          -- gone-from-feed | stale
    missed_complete_reads int NOT NULL DEFAULT 0,
    description           text NOT NULL DEFAULT '',
    description_hash      text NOT NULL DEFAULT '',
    group_key             text NOT NULL DEFAULT '',
    UNIQUE (board_id, external_id)
);
CREATE INDEX jobs_open_sort_idx ON jobs (sort_at DESC, id DESC) WHERE status = 'open';
CREATE INDEX jobs_open_country_role_idx ON jobs (country, role_family) WHERE status = 'open';
CREATE INDEX jobs_title_trgm_idx ON jobs USING gin (title gin_trgm_ops);

CREATE TABLE api_keys (
    id                bigserial PRIMARY KEY,
    email             text NOT NULL,
    key_hash          text UNIQUE,
    verify_token_hash text UNIQUE,
    verify_expires_at timestamptz,
    verified_at       timestamptz,
    daily_quota       int NOT NULL DEFAULT 1000,
    status            text NOT NULL DEFAULT 'pending', -- pending | active | revoked
    created_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_usage (
    principal text NOT NULL, -- "key:<id>" or "ip:<addr>"
    day       date NOT NULL,
    count     int  NOT NULL,
    PRIMARY KEY (principal, day)
);

CREATE TABLE crawl_runs (
    id                bigserial PRIMARY KEY,
    shard             int NOT NULL,
    shards            int NOT NULL,
    started_at        timestamptz NOT NULL,
    finished_at       timestamptz,
    boards_ok         int NOT NULL DEFAULT 0,
    boards_failed     int NOT NULL DEFAULT 0,
    boards_incomplete int NOT NULL DEFAULT 0,
    boards_skipped    int NOT NULL DEFAULT 0,
    jobs_upserted     int NOT NULL DEFAULT 0,
    jobs_closed       int NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE crawl_runs, api_usage, api_keys, jobs, boards, employers;
