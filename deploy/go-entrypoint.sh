#!/bin/sh
set -eu

password=$(cat /run/secrets/db_password)
case "$password" in *[!0-9a-f]*|'') echo "database secret must be hexadecimal" >&2; exit 1;; esac
export DATABASE_URL="postgresql://$DB_USER:$password@postgres:5432/sonaops?sslmode=disable"

if [ -f /run/secrets/redis_password ]; then
  password=$(cat /run/secrets/redis_password)
  case "$password" in *[!0-9a-f]*|'') echo "Redis secret must be hexadecimal" >&2; exit 1;; esac
  export REDIS_URL="redis://:$password@redis:6379/0"
fi
if [ -f /run/secrets/bootstrap_token ]; then
  BOOTSTRAP_TOKEN=$(cat /run/secrets/bootstrap_token)
  export BOOTSTRAP_TOKEN
fi

exec "$@"
