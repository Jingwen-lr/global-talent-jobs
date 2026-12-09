# global-talent-jobs

**An open database of job postings for international job seekers, with a free API.**

## In plain words

- **The problem.** If you need a work visa, most job boards waste your time: postings are stale, duplicated, or copied from other sites, and they rarely say who is eligible.
- **What this does.** Every hour it reads job postings straight from companies' own career pages (never LinkedIn or Indeed), cleans them up, and works out the location, remote or on-site, role type, whether it is a new-grad role, years of experience asked for, and salary. Anyone can then search them through a free API.
- **What is built.** The crawler, the clean-up step and the API, covered by 65 tests that run on every change. It runs on a local Kubernetes cluster with the commands below; there is no public instance.
- **Next.** Visa evidence for each employer from government records (US LCA and PERM filings, Canada LMIA), and what each posting says about sponsorship.

Everything below is for engineers.

## Technical summary

- Crawls official company career boards (Greenhouse, Lever, Ashby) every hour as a sharded Kubernetes Indexed CronJob, with a circuit breaker per board and a rule that a job is only closed after complete reads stop showing it.
- Public API with cursor pagination, ETags, per-IP and per-key daily quotas (50 requests/day anonymously, 1,000/day with a free key), and email-verified keys.
- Go · Postgres · Kubernetes (k3s) · sqlc · GitHub Actions.

## API

There is no public host yet. After `make k3d-up k3d-deploy` the API is on your own machine; replace `$HOST` with its address.

    curl "$HOST/v1/jobs?country=US&role=swe&hire_type=new_grad&limit=5"
    curl -X POST $HOST/v1/keys -d '{"email":"you@example.com"}'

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

CI runs lint, a sqlc drift check (regenerated output must match the committed one), race tests, and a Docker image build.

## Run locally
    brew install go sqlc k3d kubectl colima docker && colima start
    make k3d-up k3d-deploy && make k3d-crawl-now && make smoke

## Develop
    make generate   # sqlc
    make lint
    make test       # needs Docker (testcontainers); on colima:
                    # export DOCKER_HOST=unix://$HOME/.colima/default/docker.sock
                    #        TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE=/var/run/docker.sock

Eligibility information is not legal or immigration advice; always check the official source.
