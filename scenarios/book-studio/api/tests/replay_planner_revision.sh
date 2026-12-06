#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 ]]; then
  printf 'Usage: bash %s FIXTURE_DIRECTORY RENDERER_CONFIG\n' "$0" >&2
  exit 2
fi

scenario_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
export BOOK_STUDIO_FIXTURES="$(realpath -e -- "$1")"
renderer_config="$(realpath -e -- "$2")"
fixture="$BOOK_STUDIO_FIXTURES/studio-review/note-backed-revision"
export BOOK_STUDIO_REVISION_MANIFEST="$fixture/0.7.7/manifest.json"
export BOOK_STUDIO_REVISION_NOTE="$fixture/originating-synthetic-note.json"
BOOK_STUDIO_RENDERER_DIR="$(jq -er '.directory | strings | select(length > 0)' "$renderer_config")"
BOOK_STUDIO_EPUBCHECK_JAR="$(jq -er '.epubcheck_jar | strings | select(length > 0)' "$renderer_config")"
export BOOK_STUDIO_RENDERER_DIR BOOK_STUDIO_EPUBCHECK_JAR

for required in "$BOOK_STUDIO_FIXTURES/studio-intake-fixtures.json" \
  "$BOOK_STUDIO_REVISION_MANIFEST" "$BOOK_STUDIO_REVISION_NOTE" "$BOOK_STUDIO_EPUBCHECK_JAR"; do
  if [[ ! -r "$required" ]]; then
    printf 'Required file is unreadable: %s\n' "$required" >&2
    exit 2
  fi
done
if [[ ! -d "$BOOK_STUDIO_RENDERER_DIR" ]]; then
  printf 'Renderer directory is missing: %s\n' "$BOOK_STUDIO_RENDERER_DIR" >&2
  exit 2
fi

pnpm --dir "$scenario_dir/ui" build
export BOOK_STUDIO_BROWSER_DIST="$scenario_dir/ui/dist"
cd "$scenario_dir/api"
GOWORK=off go test -count=1 -run '^TestRetainedEditionsOverAuthenticatedHTTP$' -v
