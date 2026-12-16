#!/bin/sh
# Transfer immutable shared-schema dependencies between two fresh deployments.
set -eu
cd "$(dirname "$0")/.."
umask 077
transfer_dir=$(mktemp -d "${TMPDIR:-/tmp}/sonaops-m7-bundle-transfer.XXXXXX")
cleanup_transfer() {
  transfer_status=$?
  trap - EXIT
  if [ "$transfer_status" -ne 0 ] && [ "${KEEP_FAILED_ACCEPTANCE:-0}" = 1 ]; then
    printf 'Retained M7 bundle transfer artifacts: %s\n' "$transfer_dir" >&2
  else
    python3 - "$transfer_dir" <<'PY'
import shutil
import sys
shutil.rmtree(sys.argv[1])
PY
  fi
  exit "$transfer_status"
}
trap cleanup_transfer EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
bundle_path="$transfer_dir/schemas.sonaops.json"

BROWSER=0 SONAOPS_M7_BUNDLE_TRANSFER=source SONAOPS_M7_BUNDLE_FILE="$bundle_path" ./tests/acceptance.sh
BROWSER=0 SONAOPS_M7_BUNDLE_TRANSFER=target SONAOPS_M7_BUNDLE_FILE="$bundle_path" ./tests/acceptance.sh
