#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
transfer_dir=$(mktemp -d "${TMPDIR:-/tmp}/sonaops-bundle-transfer.XXXXXX")
trap 'rm -rf -- "$transfer_dir"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
bundle_path="$transfer_dir/protocol.sonaops.json"

BROWSER=0 SONAOPS_BUNDLE_TRANSFER=source SONAOPS_BUNDLE_FILE="$bundle_path" ./tests/acceptance.sh
python3 - "$bundle_path" <<'PY'
import json
import sys
from pathlib import Path

bundle_path = Path(sys.argv[1])
bundle = json.loads(bundle_path.read_text())
bundle["apis"][0]["definition"]["public_request"]["query"]["in"]["default"] = "edited-on-disk"
bundle_path.write_text(json.dumps(bundle, indent=2) + "\n")
PY
BROWSER=0 SONAOPS_BUNDLE_TRANSFER=target SONAOPS_BUNDLE_FILE="$bundle_path" ./tests/acceptance.sh
