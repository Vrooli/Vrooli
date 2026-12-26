#!/usr/bin/env bash
# Qualify the actual installable client and browser closure without a running
# scenario, host credentials, an external target, publication or a checkout.
set -euo pipefail
umask 077
if [[ -z ${1:-} || $# -gt 3 ]]; then
  echo 'Set OUT to a new private directory for the archive and example results.' >&2
  exit 2
fi
variant=${2:-}
release=${3:-}
if [[ -n "$variant$release" && ! ( $variant =~ ^[a-z0-9][a-z0-9-]{0,63}$ && $release =~ ^[a-f0-9]{64}$ ) ]]; then
  echo 'Supply both VARIANT and RELEASE_ID to qualify a retained worker.' >&2
  exit 2
fi
mkdir -m 700 -- "$1"
out=$(cd -- "$1" && pwd -P)
repo=$(cd -- "$(dirname -- "$0")/../../.." && pwd -P)
cd "$repo"
tmp=$(mktemp -d /tmp/verify.XXXXXXXX)
trap 'rm -rf -- "$tmp"' EXIT
mkdir "$tmp"/{api,home,plugin,run,work}
if [[ -n ${SAMPLE_DIR:-} ]]; then
  [[ "$SAMPLE_DIR" == /* ]] || { echo "Use an absolute SAMPLE_DIR." >&2; exit 2; }
  mkdir "$tmp/sample"
  for name in before.html after.html check.json; do
    file="$SAMPLE_DIR/$name"
    [[ -f "$file" && ! -L "$file" && -s "$file" && $(stat -c %s -- "$file") -le 4194304 ]] || {
      echo "Supply a regular sample file up to 4 MiB for $name." >&2
      exit 2
    }
    cp -- "$file" "$tmp/sample/"
  done
fi
(
  cd scenarios/scenario-to-plugin/api
  GOWORK=off VROOLI_PLUGIN_CLIENT_SCENARIO=device-control VROOLI_PLUGIN_CLIENT_ARCHIVE="$out/client.tar.gz" \
    go test ./handlers/pipeline -run '^TestServiceClientPackage$' -v -count=1
) | tee "$out/plugin.log"
(cd "$out" && sha256sum --check client.tar.gz.sha256)
# Use the same portable verifier a recipient can build independently.
# Only the Go test may sign a rehearsal-role manifest. Never use a live key.
release_tool=./scenarios/device-control/verification/release
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$tmp/verify-release" "$release_tool"
mkdir "$out/rehearsal"
ln "$out/client.tar.gz" "$out/rehearsal/client.tar.gz"
"$tmp/verify-release" --prepare --rehearsal --dir "$out/rehearsal" >"$out/rehearsal/release-manifest.json"
VROOLI_VERIFICATION_CLIENT_REHEARSAL="$out/rehearsal" \
  go test "$release_tool" -run '^TestPortableClientRehearsal$' -count=1 -v | tee "$out/signature.log"
env -i HOME="$tmp/home" "$tmp/verify-release" --rehearsal --dir "$out/rehearsal" \
  --public-key "$out/rehearsal-public.pem" --key-id website-verification-ephemeral-rehearsal \
  --sha256 "$(cut -d' ' -f1 "$out/client.tar.gz.sha256")" --out "$tmp/verified.tar.gz"
tar -xzf "$tmp/verified.tar.gz" -C "$tmp/plugin"
if [[ -n $release ]]; then
  address=device-control
  if [[ $variant != live ]]; then address+="@$variant"; fi
  receipt="$out/runtime-release.json"
  vrooli scenario verify-runtime "$address" "$release" --json > "$receipt"
  jq -e --arg v "$variant" --arg id "$release" \
    '.Scenario=="device-control" and .Variant==$v and .ID==$id' "$receipt" >/dev/null
  root=$(jq -er .RuntimeDir "$receipt")
  mkdir -p "$tmp/verification/runtime"
  # Always tamper with a detached copy. Retained releases stay immutable.
  cp -R --preserve=mode "$root/settings" "$tmp/"
  cp -R --preserve=mode --reflink=auto "$root/verification/runtime/$variant" "$tmp/verification/runtime/"
  go run ./scenarios/device-control/verification/assets/stage --variant "$variant" --out "$tmp" --verify-only
else
  release=sealed-fixture
  variant=sealed
  node --input-type=module -e '
    import { stageSettings } from "./scenarios/device-control/bundle/retain-runtime.mjs"
    stageSettings(process.argv[1], process.argv[2])
  ' "$repo/scenarios/device-control" "$tmp"
  go run ./scenarios/device-control/verification/assets/stage --variant "$variant" --out "$tmp"
fi
(cd scenarios/device-control/api && go test -c -o "$tmp/api/verification.test" ./internal/verification)

# Only the pinned runtime enters the browser. No configured sidecar or
# operator profile is available in this private owner fixture.
cd "$tmp"
clean=(env -i PATH=/usr/bin:/bin HOME="$tmp/home" XDG_RUNTIME_DIR="$tmp/run")
"${clean[@]}" sh plugin/verification/install.sh
"${clean[@]}" sh plugin/verification/install.sh
client="$tmp/home/.local/bin/device-control-verification"
cmp "$client" plugin/verification/bin/device-control-verification
echo 'READY repeat installation matches packaged bytes'
printf 'tamper' >> plugin/verification/bin/device-control-verification
if "${clean[@]}" sh plugin/verification/install.sh >"$tmp/mismatch" 2>&1; then
  echo 'Installer accepted a changed executable.' >&2
  exit 1
fi
echo 'READY installer refuses changed executable'
check=("${clean[@]}" VROOLI_RUNTIME_RELEASE_ID="$release" VROOLI_VARIANT="$variant"
  VROOLI_INSTALLED_VERIFICATION_CLIENT="$client"
  VROOLI_VERIFICATION_FIXTURE_OUTPUT="$tmp/work")
# Only the throwaway test binary can use this synthetic activation. Never
# substitute test values for a deployment's original lease deadline.
if jq -e '.settings.verification_require_lease == true' settings/config.json >/dev/null; then
  check+=(DEVICE_CONTROL_VERIFICATION_SLOTS=1 "DEVICE_CONTROL_VERIFICATION_DRAIN_AT=$(date -u -d '+10 minutes' +%FT%TZ)")
fi
suite=("$tmp/api/verification.test" -test.v -test.timeout=90s -test.run '^TestInstalledVerificationClient$')
"${check[@]}" "$tmp/api/verification.test" -test.v -test.run '^TestWorkerLease' | tee "$out/admission.log"
if [[ -n ${SAMPLE_DIR:-} ]]; then
  "${check[@]}" VROOLI_VERIFICATION_SAMPLE_DIR="$tmp/sample" "${suite[@]}" | tee "$out/installed.log"
  mv "$tmp/work/sample" "$out/sample"
else
  "${check[@]}" "${suite[@]}" | tee "$out/installed.log"
fi
cp -r "$tmp/work" "$out/examples"
printf '#!/bin/sh\nexit 127\n' > "verification/runtime/$variant/node"
"${check[@]}" VROOLI_EXPECT_VERIFICATION_REFUSAL=1 "${suite[@]}" | tee "$out/integrity.log"
chmod u+w settings
mv settings/config.json settings/config.removed
"${check[@]}" VROOLI_EXPECT_MISSING_SETTINGS=1 "${suite[@]}" | tee -a "$out/integrity.log"
echo 'READY sealed worker and approved HTTPS comparison'

# Optional. The commerce owner provides isolated PostgreSQL and test peers.
# Run only after the same verified package passes local worker qualification.
if [[ ${VROOLI_VERIFICATION_HOSTED_QUALIFICATION:-} == 1 ]]; then
  (
    cd "$repo/scenarios/landing-page-business-suite/api/journeytest"
    GOWORK=off VROOLI_INSTALLED_VERIFICATION_CLIENT="$client" VROOLI_VERIFICATION_FIXTURE_OUTPUT="$out/hosted" \
      go test -tags lpbs_qualification -run '^TestInstalled(VerificationPluginDiscovery|WebsiteClient)$' -count=1 -v -timeout=6m .
  ) | tee "$out/hosted.log"
fi
