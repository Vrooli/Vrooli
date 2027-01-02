#!/bin/bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cd "$here/../../../../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GOWORK="$tmp/go.work"
(cd "$tmp"; go work init)
go work use ./api ./cli
printf '{"Replace":{"%s/cli/domains/catalog/commission_storage_test.go":"%s/storage_test.go"}}' "$PWD" "$here" > "$tmp/overlay.json"
go test -v -overlay "$tmp/overlay.json" ./cli/domains/catalog -run '^TestCommissionSQLite$' -count=1
