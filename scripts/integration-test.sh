#!/usr/bin/env bash
# Runs Go tests against the local PostgreSQL and Redis with the connection
# settings from .env, without printing them. Arguments go to `go test` after
# -race -count=1:
#   scripts/integration-test.sh ./cmd/... ./internal/...
#   scripts/integration-test.sh -v ./internal/outbox/
set -euo pipefail
cd "$(dirname "$0")/.."

if [ ! -f .env ]; then
  echo "integration-test: .env not found in $(pwd)" >&2
  exit 2
fi

# Only the settings the tests need; values never reach the command line.
while IFS='=' read -r key value; do
  export "$key=$value"
done < <(grep -E '^(DB_[A-Z_]+|REDIS_ADDR|APP_ORIGIN|COOKIE_SECURE|HTTP_ADDR|WORKER_COUNT)=' .env)

export POSTGRES_INTEGRATION=1 REDIS_INTEGRATION=1
exec go test -race -count=1 "$@"
