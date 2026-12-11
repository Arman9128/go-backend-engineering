#!/bin/sh
# Starts Redis, PostgreSQL and the API in one container.
set -eu

redis-server --daemonize yes --save "" --appendonly no

docker-entrypoint.sh postgres &

# The image initializes the database on a socket-only server first; TCP
# answers once the real server is up with the migrations applied.
until pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; do
  sleep 0.5
done

export DB_HOST=127.0.0.1 DB_PORT=5432 DB_USER=postgres DB_NAME=postgres DB_SSLMODE=disable
export DB_PASSWORD="$POSTGRES_PASSWORD"
export REDIS_ADDR=127.0.0.1:6379 HTTP_ADDR=:8080
exec task-api
