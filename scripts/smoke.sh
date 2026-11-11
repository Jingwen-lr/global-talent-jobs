#!/usr/bin/env bash
# Usage: scripts/smoke.sh http://localhost:8080
set -euo pipefail
base="${1:?base url}"
curl -fsS "$base/healthz" | grep -q ok
stats="$(curl -fsS "$base/v1/stats")"
echo "$stats" | grep -q '"open_jobs"'
echo "smoke ok: $stats"
