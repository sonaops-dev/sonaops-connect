#!/bin/sh
set -eu

if [ "$#" -ne 1 ]; then
  echo "Usage: $0 <new or empty configuration directory>" >&2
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
mkdir "$directory/secrets" "$directory/auth" "$directory/gateway"
chmod 0755 "$directory/auth"
for name in db_admin db_migrate db_server db_auth db_gateway redis_password bootstrap_token; do
  openssl rand -hex 32 > "$directory/secrets/$name"
  chmod 0444 "$directory/secrets/$name"
done
seed=$(openssl rand -base64 32 | tr '/+' '_-' | tr -d '=\n')
kid=$(openssl rand -hex 12)
printf '{"active":"%s","seed":"%s","public":{}}\n' "$kid" "$seed" > "$directory/auth/signing.json"
printf '{}\n' > "$directory/gateway/targets.json"
chmod 0444 "$directory/auth/signing.json" "$directory/gateway/targets.json"
