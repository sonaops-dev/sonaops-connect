#!/bin/sh
set -eu

data_files="db_admin db_migrate db_server db_auth db_gateway redis_password"
if [ "${1:-}" = --external-data ]; then
  data_files=
  shift
fi
if [ "$#" -ne 1 ]; then
  echo "Usage: $0 [--external-data] <new or empty configuration directory>" >&2
  exit 2
fi
umask 077
directory=$1
mkdir -p "$directory"
if [ -n "$(ls -A "$directory")" ]; then
  echo "Configuration directory is not empty" >&2
  exit 2
fi
chmod 0700 "$directory"
# Reserve initialization exclusively before creating or publishing any key files.
if ! mkdir "$directory/.initializing"; then
  echo "Configuration initialization already in progress" >&2
  exit 2
fi
trap 'rmdir "$directory/.initializing"' EXIT
mkdir "$directory/secrets" "$directory/auth"
chmod 0755 "$directory/auth"
for name in $data_files upstream_master_key upstream_control_token identity_control_token; do
  openssl rand -hex 32 > "$directory/secrets/$name"
  chmod 0444 "$directory/secrets/$name"
done
openssl rand -hex 12 > "$directory/secrets/admin_password"
chmod 0444 "$directory/secrets/admin_password"
seed=$(openssl rand -base64 32 | tr '/+' '_-' | tr -d '=\n')
kid=$(openssl rand -hex 12)
printf '{"active":"%s","seed":"%s","public":{}}\n' "$kid" "$seed" > "$directory/auth/signing.json"
chmod 0444 "$directory/auth/signing.json"
