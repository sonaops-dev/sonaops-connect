#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
spec=$(mktemp)
trap 'rm -f "$spec"' EXIT
go run ./cmd/export-management-openapi > "$spec"
pnpm exec openapi-typescript "$spec" --output web/shared/src/managementAPI.generated.ts
