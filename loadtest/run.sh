#!/usr/bin/env bash
# Measures how many concurrent users the application serves on VPS sizes
# from the smallest up. Each size is one container with PostgreSQL, Redis
# and the API under one CPU and memory limit; cmd/loadtest drives it from
# outside the container.
#
#   loadtest/run.sh                 # every profile below
#   PROFILES="1:1g 2:4g" loadtest/run.sh
#   LOADTEST_ARGS="-steps 50,100 -logins ''" loadtest/run.sh
#
# A profile is CPUS:MEMORY. Results go to loadtest/results/.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
profiles=${PROFILES:-"1:1g 1:2g 2:2g 2:4g 4:4g"}
image=task-platform-vps:loadtest
api_port=${API_PORT:-18080}
db_port=${DB_PORT:-15432}
results="$root/loadtest/results"

work=$(mktemp -d)
container=""
cleanup() {
  if [ -n "$container" ]; then docker rm -f "$container" >/dev/null 2>&1 || true; fi
  rm -rf "$work"
}
trap cleanup EXIT

cd "$root"
echo "Building the API and the VPS image"
CGO_ENABLED=0 go build -o "$work/task-api" ./cmd/api
go build -o "$work/loadtest" ./cmd/loadtest
cp loadtest/vps/Dockerfile loadtest/vps/start.sh "$work/"
mkdir "$work/migrations"
cp migrations/*.up.sql "$work/migrations/"
docker build --quiet -t "$image" "$work" >/dev/null

mkdir -p "$results"
for profile in $profiles; do
  cpus=${profile%%:*}
  memory=${profile##*:}
  label="${cpus} vCPU, ${memory^^}B RAM"
  container="task-platform-vps-${cpus}cpu-${memory}"
  echo
  echo "=== $label ==="

  docker rm -f "$container" >/dev/null 2>&1 || true
  docker run -d --name "$container" \
    --cpus "$cpus" --memory "$memory" --memory-swap "$memory" \
    -p "127.0.0.1:$api_port:8080" -p "127.0.0.1:$db_port:5432" \
    -e POSTGRES_PASSWORD=loadtest \
    -e APP_ORIGIN=http://loadtest.local -e COOKIE_SECURE=false \
    -e TRUSTED_PROXIES=0.0.0.0/0 \
    "$image" >/dev/null

  for _ in $(seq 1 120); do
    if curl -fs "http://127.0.0.1:$api_port/health" >/dev/null 2>&1; then break; fi
    sleep 1
  done
  curl -fs "http://127.0.0.1:$api_port/health" >/dev/null || { docker logs "$container" | tail -20; exit 1; }

  # shellcheck disable=SC2086
  "$work/loadtest" \
    -api "http://127.0.0.1:$api_port" \
    -db "postgres://postgres:loadtest@127.0.0.1:$db_port/postgres?sslmode=disable" \
    -container "$container" -label "$label" \
    -json "$results/${cpus}cpu-${memory}.json" ${LOADTEST_ARGS:-} \
    | tee "$results/${cpus}cpu-${memory}.md"

  docker rm -f "$container" >/dev/null
  container=""
done
