# global-talent-jobs

Open job data for international job seekers — every posting comes with **evidence of whether you can actually be hired**: what the posting says about visas, and (coming next) what the employer has done according to government records (US LCA/PERM, Canada LMIA) plus official policy text for China.

- Crawls official company career boards (Greenhouse, Lever, Ashby) every hour — never LinkedIn/Indeed.
- Free public API: 50 requests/day anonymously, 1,000/day with a free key.
- Go · Postgres · Kubernetes (k3s) · sqlc · GitHub Actions.

## Try it
    curl "https://<host>/v1/jobs?country=US&role=swe&hire_type=new_grad&limit=5"
    curl -X POST https://<host>/v1/keys -d '{"email":"you@example.com"}'

Send the key as `Authorization: Bearer <key>`. Keys are emailed for verification and shown once.

### `/v1/jobs` filters
`country`, `city`, `role`, `work_mode`, `hire_type`, `q`, `max_yoe`, `salary_min`, `posted_after` (RFC 3339), `limit` (1-100), `cursor` (use `next_cursor` from the previous response).

- `salary_min` matches only yearly salaries and compares the raw number against the job's own currency; there is no currency conversion.
- `work_mode` is `unknown` unless the posting gives evidence of remote/hybrid/onsite.
- Errors, including router 404/405, are `application/problem+json`.

## The `gtj` binary
- `gtj migrate [--wait 60s]` applies migrations; `--wait` (default 60s) waits for Postgres to accept connections. Migrations are serialized with a Postgres session lock, so concurrent runs are safe.
- `gtj seed` loads employers and boards.
- `gtj crawl` crawls one shard of boards (used by the Indexed CronJob; `GTJ_SHARDS` sets the shard count).
- `gtj api` serves the public API.

Environment: `GTJ_ADDR` (listen address, default `:8080`), `GTJ_BASE_URL` (used in emailed verification links), `GTJ_SHARDS`, `GTJ_TRUST_PROXY=1` (behind a trusted proxy, rate limiting uses the rightmost `X-Forwarded-For` entry).

## Run locally
    brew install go sqlc k3d kubectl colima docker && colima start
    make k3d-up k3d-deploy && make k3d-crawl-now && make smoke

## Develop
    make generate   # sqlc
    make lint
    make test       # needs Docker (testcontainers); on colima:
                    # export DOCKER_HOST=unix://$HOME/.colima/default/docker.sock
                    #        TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE=/var/run/docker.sock

CI runs lint, a sqlc drift check (regenerated output must match the committed one), race tests, and a Docker image build.

## Design
See `docs/superpowers/specs/2026-10-09-data-foundation-design.md`.

Eligibility information is not legal or immigration advice; always check the official source.
