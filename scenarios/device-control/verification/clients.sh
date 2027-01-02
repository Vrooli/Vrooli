#!/usr/bin/env bash
# Build offline, target-specific service clients. Never replace the ordinary
# Linux client in the checkout or include a browser or server in a plugin.
set -euo pipefail
umask 077
if [[ ${1:-} != /* || ${3:-0} != [01] ]]; then
  echo 'Use a fresh absolute OUT, optional CLIENT_TARGET and REHEARSAL=0 or 1.' >&2
  exit 2
fi
dest=$1
selected=${2:-}
rehearsal=${3:-0}
repo=$(cd -- "$(dirname -- "$0")/../../.." && pwd -P)
cd "$repo"
scenario=scenarios/device-control
source_dir=$scenario/verification
release=./$source_dir/release
temp=$(mktemp -d)
trap 'rm -r -- "$temp"' EXIT
build=(-trimpath -buildvcs=false -ldflags='-s -w')
export CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0
go build "${build[@]}" -o "$temp/verifier" "$release"
"$temp/verifier" --targets >"$temp/targets"
if [[ -n $selected ]] && ! cut -d' ' -f1 "$temp/targets" | grep -Fxq -- "$selected"; then
  echo 'Unknown CLIENT_TARGET. Choose one of these targets.' >&2
  cut -d' ' -f1 "$temp/targets" >&2
  exit 2
fi
(
  cd scenarios/scenario-to-plugin/api
  GOWORK=off go build "${build[@]}" -o "$temp/compose" ./cmd/compose-client
)
# All targets start with the same skill, CLI, guide and declaration.
stage=$temp/input
mkdir -p "$stage"/{.vrooli,cli,verification/bin,skills/verify-website}
for asset in cli/manifest.json skills/verify-website/SKILL.md verification/{install.sh,INSTALL.md} .vrooli/service.json; do
  [[ $(realpath "$scenario/$asset") == "$repo/$scenario/$asset" ]] || exit 1
  cp -- "$scenario/$asset" "$stage/$asset"
done
mkdir -m 700 -- "$dest"
while read -r target os arch binary; do
  [[ -z $selected || $target == "$selected" ]] || continue
  out=$dest/$target
  root=$temp/$target
  stage=$root/$scenario
  mkdir "$out"
  mkdir -p "$root/scenarios"
  cp -R -- "$temp/input" "$stage"
  # Project just the declared executable's native filename into the
  # private source tree. A drifted declaration must fail composition.
  jq -e --arg bin "$binary" '
    select(.plugin.standalone.runtime_binaries == ["verification/bin/device-control-verification"] and
           .plugin.mcp.command == "./" + .plugin.standalone.runtime_binaries[0]) |
    .plugin.standalone.runtime_binaries = [$bin] | .plugin.mcp.command = "./" + $bin
  ' "$temp/input/.vrooli/service.json" >"$stage/.vrooli/service.json"
  suffix=
  [[ $binary != *.exe ]] || suffix=.exe
  GOOS=$os GOARCH=$arch go build "${build[@]}" -o "$stage/$binary" "./$source_dir/mcp"
  GOOS=$os GOARCH=$arch go build "${build[@]}" -o "$out/verify-release$suffix" "$release"
  "$temp/compose" --root "$root" --scenario device-control >"$out/client.tar.gz"
  (cd "$out" && sha256sum client.tar.gz >client.tar.gz.sha256 && sha256sum "verify-release$suffix" >verify-release.sha256)
  if [[ $rehearsal == 1 ]]; then
    mkdir "$out/rehearsal"
    ln "$out/client.tar.gz" "$out/rehearsal/client.tar.gz"
    "$temp/verifier" --target "$target" --prepare --rehearsal --dir "$out/rehearsal" >"$out/rehearsal/release-manifest.json"
    VROOLI_VERIFICATION_CLIENT_TARGET=$target VROOLI_VERIFICATION_CLIENT_REHEARSAL="$out/rehearsal" \
      go test "$release" -count=1 -run '^TestPortableClientRehearsal$' -v | tee "$out/signature.log"
    if [[ $os/$arch == "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" ]]; then
      VROOLI_VERIFICATION_CLIENT_CHECK=$out VROOLI_VERIFICATION_CLIENT_SHA256=$(cut -d' ' -f1 "$out/client.tar.gz.sha256") \
        go test "$release" -count=1 -run '^TestInstalledServiceClient$' -v | tee "$out/native.log"
      echo "$target signed rehearsal and native client check passed."
      continue
    fi
  else
    "$temp/verifier" --target "$target" --prepare --dir "$out" >"$out/release-manifest.json"
  fi
  echo "$target archive checked, native execution requires a separate host check."
done <"$temp/targets"
