#!/bin/sh
set -eu
export PROXY_TLS=1
exec "$(dirname "$0")/acceptance.sh"
