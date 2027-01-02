#!/usr/bin/env bats

setup() {
  cd "$BATS_TEST_DIRNAME/.."
}

@test "an absent desktop candidate blocks journey qualification before any build" {
  run env J10_NEXT_APPIMAGE="$BATS_TEST_TMPDIR/missing" bash scripts/qualify-journeys.sh "$BATS_TEST_TMPDIR/output"
  [ "$status" -eq 2 ]
  [[ "$output" == *"J10_NEXT_APPIMAGE must name the generated desktop artifact"* ]]
}

@test "the evidence launcher preserves the exact reviewed route and propagates capture failure" {
  # Record argument boundaries without launching a browser or making requests.
  local bin="$BATS_TEST_TMPDIR/commands"
  mkdir "$bin"
  cat > "$bin/node" <<'STUB'
#!/usr/bin/env bash
while [[ $# -gt 1 ]]; do
  case "$1" in
    --width|--detail-route|--revision|--output-dir) printf '%s=%s\n' "$1" "$2" ;;
  esac
  shift
done
exit 7
STUB
  chmod +x "$bin/node"
  local route='/apps/aquila?utm_source=youtube&utm_medium=organic_social&utm_campaign=private&utm_content=pl_G8MumkG3LARfD_rvhou7yA#web'
  run env PATH="$bin:$PATH" LPBS_DETAIL_ROUTE="$route" LPBS_CAPTURE_WIDTH=390 LPBS_EXPECTED_REVISION=fixture \
    bash scripts/capture-public-evidence.sh http://127.0.0.1:1 "$BATS_TEST_TMPDIR/private receipts" control
  [ "$status" -eq 7 ]
  [[ "$output" == *"--output-dir=$BATS_TEST_TMPDIR/private receipts"* ]]
  [[ "$output" == *"--detail-route=$route"* ]]
  [[ "$output" == *"--revision=fixture"* ]]
  [[ "$output" == *"--width=390"* ]]
}

@test "the rehearsal cannot replace an existing delivery or accept a network target" {
  run bash scripts/rehearse-placements.sh "$BATS_TEST_TMPDIR"
  [ "$status" -eq 2 ]
  run bash scripts/rehearse-placements.sh "$BATS_TEST_TMPDIR/private" --publish
  [ "$status" -eq 2 ]
  [ ! -e "$BATS_TEST_TMPDIR/private" ]
}
