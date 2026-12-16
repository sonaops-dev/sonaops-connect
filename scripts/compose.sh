#!/bin/sh
# Apply the repository's Compose topology with project-local networking and credentials.
set -eu
cd "$(dirname "$0")/.."

project=${COMPOSE_PROJECT_NAME:-sonaops-connect}
env_file=
data_mode=bundled
extra_files=
while [ "$#" -gt 0 ]; do
  case "$1" in
    -p|--project-name) project=${2:?Project name required}; shift 2 ;;
    --env-file) env_file=${2:?Environment file required}; shift 2 ;;
    -f|--file)
      file=${2:?Compose file required}
      # Newlines are delimiters for the extra file argument list.
      case "$file" in *'
'*) echo "Invalid Compose file path" >&2; exit 2 ;; esac
      extra_files=$extra_files'
'$file
      shift 2
      ;;
    --external-data) data_mode=external; shift ;;
    *) break ;;
  esac
done
case "$project" in
  ''|[!a-z0-9]*|*[!a-z0-9_-]*) echo "Invalid Compose project name" >&2; exit 2 ;;
esac
if [ "$#" -eq 0 ]; then
  echo "Usage: $0 [-p project] [--env-file file] [--external-data] <compose command>" >&2
  exit 2
fi
command=$1
export CONFIG_DIR=${CONFIG_DIR:-.local/$project/config}

if [ "$command" = remove-networks ]; then
  # These networks are external in Compose, so down can retain them across stops.
  for id in $(docker network ls --filter "label=io.sonaops.project=$project" --format '{{.ID}}'); do
    docker network rm "$id" >/dev/null
  done
  exit 0
fi

fail() {
  printf '%s\n' "$1" >&2
  exit 1
}

prepare_network() {
  local name internal ownership seed attempt slot subnet network_error created
  name=$1
  internal=$2
  shift 2
  if ! docker network inspect "$name" >/dev/null 2>&1; then
    set -- --driver bridge --label "io.sonaops.project=$project" "$@"
    if [ "$internal" = true ]; then
      set -- --internal "$@"
    fi
    # Six project bridges need small independent ranges, including in test
    # deployments that coexist with running previews.
    seed=$(printf '%s' "$name" | openssl dgst -sha256 | awk '{print substr($NF,1,6)}')
    attempt=0
    created=false
    while [ "$attempt" -lt 32 ]; do
      slot=$(( (0x$seed + attempt) % 65536 ))
      subnet="10.$((240 + slot / 4096)).$((slot / 16 % 256)).$((slot % 16 * 16))/28"
      if network_error=$(docker network create --subnet "$subnet" "$@" "$name" 2>&1); then
        created=true
        break
      fi
      if docker network inspect "$name" >/dev/null 2>&1; then
        created=true
        break
      fi
      case "$network_error" in
        *overlap*|*Overlap*) attempt=$((attempt + 1)) ;;
        *) fail "$network_error" ;;
      esac
    done
    [ "$created" = true ] || fail "No available project subnet for $name"

  fi
  ownership=$(docker network inspect --format '{{index .Labels "io.sonaops.project"}} {{.Driver}} {{.Internal}}' "$name")
  [ "$ownership" = "$project bridge $internal" ] || fail "Unexpected configuration for network $name"
}

network_cidrs() {
  docker network inspect --format '{{range .IPAM.Config}}{{println .Subnet}}{{end}}' "$1" |
    awk 'NF {printf "%s%s", separator, $0; separator=","}'
}

network_ipv4() {
  docker network inspect --format '{{range .IPAM.Config}}{{println .Subnet}}{{end}}' "$1" |
    awk '/^[0-9]+\./ {print; exit}'
}

edge_address() {
  # Pick a high host address in the allocated subnet to avoid the low address pool
  # used by other ingress containers. Docker enforces uniqueness for the static IP.
  printf '%s\n' "$1" | awk -F '[./]' '
    NF == 5 && $5 >= 8 && $5 <= 29 {
      base = ((($1 * 256 + $2) * 256 + $3) * 256 + $4)
      ip = base + 2 ^ (32 - $5) - 2
      printf "%d.%d.%d.%d\n", int(ip / 16777216), int(ip / 65536) % 256, int(ip / 256) % 256, ip % 256
      found = 1
    }
    END {if (!found) exit 1}
  '
}

export EDGE_NETWORK=$project-edge INGRESS_NETWORK=$project-ingress
export CONTROL_NETWORK=$project-control IDENTITY_NETWORK=$project-identity EGRESS_NETWORK=$project-egress
export DATA_NETWORK=${SONAOPS_DATA_NETWORK:-$project-data}

case "$command" in
  up|create|run|start|restart)
    # Check for a complete local credential set before allowing Docker to start.
    if [ "$data_mode" = bundled ]; then
      if [ ! -e "$CONFIG_DIR/secrets" ] && [ ! -e "$CONFIG_DIR/auth" ]; then
        if docker volume inspect "${project}_pgdata" >/dev/null 2>&1 ||
          docker volume inspect "${project}_redisdata" >/dev/null 2>&1; then
          fail "Data volumes exist for $project. Restore the original credentials in $CONFIG_DIR."
        fi
        scripts/init-config.sh "$CONFIG_DIR"
      fi
      data_files="db_admin db_migrate db_server db_auth db_gateway redis_password"
    else
      data_files="external_db_migrate external_db_server external_db_auth external_db_gateway external_redis"
    fi
    for credential in $data_files upstream_master_key upstream_control_token identity_control_token admin_password; do
      [ -f "$CONFIG_DIR/secrets/$credential" ] && [ -s "$CONFIG_DIR/secrets/$credential" ] ||
        fail "Missing credential $credential. Restore the original file in $CONFIG_DIR/secrets."
    done
    [ -f "$CONFIG_DIR/auth/signing.json" ] && [ -s "$CONFIG_DIR/auth/signing.json" ] ||
      fail "Missing signing keys. Restore the original file in $CONFIG_DIR/auth."
    ;;
esac

prepare_network "$EDGE_NETWORK" false
prepare_network "$INGRESS_NETWORK" true
prepare_network "$CONTROL_NETWORK" true
prepare_network "$IDENTITY_NETWORK" true
prepare_network "$EGRESS_NETWORK" false --ipv6
if [ -z "${SONAOPS_DATA_NETWORK:-}" ]; then
  if [ "$data_mode" = bundled ]; then
    prepare_network "$DATA_NETWORK" true
  else
    prepare_network "$DATA_NETWORK" false
  fi
else
  [ "$data_mode" = external ] || fail "An external data bridge requires external data mode."
  [ "$(docker network inspect --format '{{.Driver}}' "$DATA_NETWORK")" = bridge ] ||
    fail "External data network must be an existing bridge."
fi
CONTROL_SUBNET=$(network_ipv4 "$CONTROL_NETWORK")
IDENTITY_SUBNET=$(network_ipv4 "$IDENTITY_NETWORK")
export CONTROL_SUBNET IDENTITY_SUBNET
PROXY_IP=$(edge_address "$(network_ipv4 "$INGRESS_NETWORK")") ||
  fail "Docker must allocate at least a /29 IPv4 ingress bridge."
export PROXY_IP

PLATFORM_NETWORK_CIDRS=
for network in "$EDGE_NETWORK" "$INGRESS_NETWORK" "$DATA_NETWORK" "$CONTROL_NETWORK" "$IDENTITY_NETWORK" "$EGRESS_NETWORK"; do
  cidrs=$(network_cidrs "$network")
  [ -n "$cidrs" ] || fail "Docker did not allocate a subnet for $network."
  PLATFORM_NETWORK_CIDRS=${PLATFORM_NETWORK_CIDRS:+$PLATFORM_NETWORK_CIDRS,}$cidrs
done
export PLATFORM_NETWORK_CIDRS

# Preserve Compose options and file paths, including ordinary spaces.
if [ -n "$extra_files" ]; then
  command_args=$#
  saved_ifs=$IFS
  IFS='
'
  set -f
  for file in $extra_files; do
    set -- "$@" -f "$file"
  done
  set +f
  IFS=$saved_ifs
  # Move the appended global -f arguments ahead of the Compose subcommand.
  while [ "$command_args" -gt 0 ]; do
    command_args=$((command_args - 1))
    arg=$1
    shift
    set -- "$@" "$arg"
  done
fi
if [ "$data_mode" = external ]; then
  set -- -f deploy/compose.external-data.yaml "$@"
fi
set -- -f compose.yaml "$@"
if [ -n "$env_file" ]; then
  set -- --env-file "$env_file" "$@"
fi
exec docker compose -p "$project" "$@"
