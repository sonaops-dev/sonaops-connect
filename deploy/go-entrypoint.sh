#!/bin/sh
set -eu

if [ -n "${DATABASE_URL_FILE:-}" ]; then
  DATABASE_URL=$(cat "$DATABASE_URL_FILE")
  : "${DATABASE_URL:?Database connection file is empty}"
else
  password=$(cat /run/secrets/db_connection)
  case "$password" in *[!0-9a-f]*|'') echo "database secret must be hexadecimal" >&2; exit 1;; esac
  DATABASE_URL="postgresql://$DB_USER:$password@postgres:5432/sonaops?sslmode=disable"
fi
export DATABASE_URL

if [ -n "${REDIS_URL_FILE:-}" ]; then
  REDIS_URL=$(cat "$REDIS_URL_FILE")
  : "${REDIS_URL:?Redis connection file is empty}"
  export REDIS_URL
elif [ -f /run/secrets/redis_connection ]; then
  password=$(cat /run/secrets/redis_connection)
  case "$password" in *[!0-9a-f]*|'') echo "Redis secret must be hexadecimal" >&2; exit 1;; esac
  export REDIS_URL="redis://:$password@redis:6379/0"
fi
if [ -f /run/secrets/bootstrap_token ]; then
  BOOTSTRAP_TOKEN=$(cat /run/secrets/bootstrap_token)
  export BOOTSTRAP_TOKEN
fi

exec "$@"
