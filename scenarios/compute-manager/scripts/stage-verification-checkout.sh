#!/usr/bin/env bash
# Stage only the guest's checkout fixtures. No Docker socket, account, build
# toolchain, npm cache, Go sources, host configuration or live database.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../../.."
repo=$PWD
stage=${1:?private media directory}
client=${CLIENT_DIR:?signed Linux amd64 rehearsal required}
sdk=${VROOLI_X402_SDK_DIR:?settlement SDK fixture required}
[[ $client == /* && $sdk == /* && $stage == /* ]]
root="$stage/checkout"
mkdir -p "$root"/{postgres,client,sdk} "$stage/disk"

# Verify the resource owner tree before taking just its immutable runtime.
resource=resources/postgres/resource.json
pg="$HOME/.vrooli/artifacts/postgres/16/postgres_linux_amd64"
sha=$(jq -er '.managed_service.artifact.sha256_by_platform["linux-amd64"]' "$resource")
go run -tags compute_qualification ./scenarios/compute-manager/scripts/verify-guest-postgres.go "$pg" "$sha"
echo "Verified managed PostgreSQL 16 $sha"
preload=$(jq -er '.managed_service.acquisition.targets[] | select(.when.os=="linux" and .when.arch=="amd64") | .runtime_env.LD_PRELOAD' "$resource")
(
  cd "$pg"
  # The managed package includes a relative link to its configuration
  # template. Resolve only links into this same verified tree.
  while IFS= read -r -d '' link; do
    [[ $(realpath -e -- "$link") == "$pg/"* ]]
  done < <(find usr/lib/postgresql/16 usr/share/postgresql/16 -type l -print0)
  cp -aL --parents usr/lib/postgresql/16 usr/share/postgresql/16 "$root/postgres/"
  IFS=: read -ra libs <<< "$preload"
  for lib in "${libs[@]}"; do
    path=${lib#*/}
    [[ $path == usr/lib/x86_64-linux-gnu/lib* && $path != *..* && $(realpath "$path") == "$pg/"* ]]
    cp -L --parents "$path" "$root/postgres/"
  done
)
printf '%s\n' "${preload//\$\{RESOURCE_ARTIFACT_DIR\}//opt/verification-orders/postgres}" > "$root/preload"

# The same detached release verifier guards the installed client here and
# in verification-worker-qualify. Never import the client's signing key.
go run ./scenarios/device-control/verification/release --rehearsal --dir "$client/rehearsal" \
  --public-key "$client/rehearsal-public.pem" --key-id website-verification-ephemeral-rehearsal \
  --sha256 "$(cut -d' ' -f1 "$client/client.tar.gz.sha256")" --out "$stage/verified.tar.gz"
sha256sum "$stage/verified.tar.gz" | cut -d' ' -f1 >"$root/client.sha256"
tar -xzf "$stage/verified.tar.gz" -C "$root/client"
test -d "$sdk/node_modules"
test ! -L "$sdk/node_modules"
cp -a "$sdk/node_modules" "$root/sdk/"
if find "$root/sdk" -type l -print -quit |grep -q .; then echo "Use an isolated, non-linked SDK fixture" >&2; exit 2; fi

# These are the normal per-scenario test servers from LPBS journeytest.
# Precompilation keeps the Go toolchain and repository out of the guest.
build(){
  local scenario=$1 binary=$2 tag=$3 target=$4
  mkdir -p "$root/$scenario/api"
  (
    cd "$repo/scenarios/$scenario/api"
    CGO_ENABLED=0 go test -p 1 -c -ldflags '-s -w' -tags "$tag" -o "$root/$scenario/api/$binary.test" "$target"
  )
}
build offer-desk peer '' ./handlers/serviceofferprototype
build money-ledger peer '' .
build treasury peer treasury_rehearsal .
build treasury buyer '' ./internal/rail/x402
build landing-page-business-suite orders lpbs_qualification ./journeytest
lpbs="$root/landing-page-business-suite"
mkdir -p "$lpbs"/{ui/public/services,api/journeytest/testdata}
cp -a scenarios/landing-page-business-suite/ui/public/services/website-verification "$lpbs/ui/public/services/"
cp scenarios/landing-page-business-suite/api/journeytest/testdata/x402-{client,verify}.mjs "$lpbs/api/journeytest/testdata/"
if find "$root" -type l -print -quit |grep -q .; then echo "Refusing links in guest checkout" >&2;exit 2;fi
chmod -R a+rX "$root"
tar -C "$root" -cf "$stage/disk/checkout.tar" .
du -sm "$stage/disk/checkout.tar" |awk '{print "Guest checkout media MiB " $1}'
