#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${VROOLI_RELEASE_OUT:-${ROOT}/dist/vrooli-release}"
VERSION="${VROOLI_VERSION:-}"
SIGNING_KEY="${VROOLI_RELEASE_SIGNING_KEY_FILE:-}"

PREBUILT="${VROOLI_RELEASE_PREBUILT_DIR:-}"

usage() {
    printf '%s\n' 'Usage: package-vrooli-release.sh --version <vX.Y.Z> --signing-key <private.pem> [--out <directory>] [--prebuilt <directory>]'
    printf '%s\n' '  --prebuilt  stage CLI binaries built on another runner (darwin must be built on macOS for a working Keychain)'
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --version) VERSION=${2:?missing version}; shift 2 ;;
        --signing-key) SIGNING_KEY=${2:?missing signing key}; shift 2 ;;
        --out) OUT=${2:?missing output directory}; shift 2 ;;
        --prebuilt) PREBUILT=${2:?missing prebuilt directory}; shift 2 ;;
        --help|-h) usage; exit 0 ;;
        *) printf 'unknown argument: %s\n' "$1" >&2; usage >&2; exit 2 ;;
    esac
done

if [[ -z "${VERSION}" || -z "${SIGNING_KEY}" ]]; then
    usage >&2
    exit 2
fi
if [[ ! -f "${SIGNING_KEY}" ]]; then
    printf 'release signing key does not exist: %s\n' "${SIGNING_KEY}" >&2
    exit 1
fi
if ! command -v openssl >/dev/null 2>&1; then
    printf '%s\n' 'OpenSSL is required to sign release artifacts' >&2
    exit 1
fi

rm -rf "${OUT}"
mkdir -p "${OUT}"

# Darwin binaries must be produced on a macOS host: the Keychain adapter needs
# cgo and the macOS SDK, and a cgo-free darwin build ships with no credential
# backend at all. The release workflow builds them in a macos job and hands them
# over here; --skip-existing then builds only the targets still missing.
if [[ -n "${PREBUILT}" ]]; then
    if [[ ! -d "${PREBUILT}" ]]; then
        printf 'prebuilt directory does not exist: %s\n' "${PREBUILT}" >&2
        exit 1
    fi
    staged=0
    for path in "${PREBUILT}"/vrooli_*; do
        [[ -e "${path}" ]] || continue
        cp "${path}" "${OUT}/"
        staged=$((staged + 1))
    done
    if [[ "${staged}" -eq 0 ]]; then
        printf 'prebuilt directory %s contains no vrooli_* binaries\n' "${PREBUILT}" >&2
        exit 1
    fi
    printf 'Adopted %s prebuilt release files from %s\n' "${staged}" "${PREBUILT}"
fi
# Build (or adopt already-staged) the complete node bundle for the release
# matrix through one typed contract: Vrooli CLI, Bridge CLI, node agent, and
# their shared freshness sidecars. The agent and Bridge CLI are cgo-free so a
# release-installed machine can bootstrap in prebuilt mode with no Go or git.
go run "${ROOT}/cmd/vrooli-dist" --root "${ROOT}" --node-bundle --release-layout --all --skip-existing --out-dir "${OUT}" --version "${VERSION}"

# --node-bundle --all --release-layout verifies the complete release layout after
# adopting any prebuilt files, including the Darwin Keychain cgo linkage.
# Resource artifacts are built by the native release tool, once, for every
# manifest that declares a prebuilt distribution. They are included in
# SHA256SUMS and the release signature below; deployed desktops never run a
# resource source build.
go run "${ROOT}/cmd/vrooli-dist" --root "${ROOT}" --resource-artifacts --out-dir "${OUT}"
for asset in \
    "packages/cli-core/install/platform.sh:vrooli-install-lib.sh" \
    "packages/cli-core/install/Platform.ps1:vrooli-install-lib.ps1" \
    "install/install.sh:install.sh" \
    "install/install.ps1:install.ps1" \
    "install/bridge-node.sh:bridge-node.sh" \
    "install/bridge-node.ps1:bridge-node.ps1" \
    "install/vrooli-release.pub:vrooli-release.pub"; do
    cp "${ROOT}/${asset%%:*}" "${OUT}/${asset##*:}"
done

# Package the exact visible working tree (tracked + untracked non-ignored) under
# one Vrooli/ prefix. Tagged CI runs are clean; local dry-runs may be dirty, and
# the archive must still match the binary fingerprint they just built.
# Prefix member names in the archive header. Host tar substitutions can also
# rewrite symlink destinations, breaking relative links on installation.
git -C "${ROOT}" ls-files -z -c -o --exclude-standard |
    go run "${ROOT}/cmd/vrooli-dist" --source-archive --root "${ROOT}" --output "${OUT}/vrooli-source.tar.gz"

derived_public_key="${OUT}/.derived-release-public.pem"
openssl pkey -in "${SIGNING_KEY}" -pubout -out "${derived_public_key}" >/dev/null 2>&1
if ! cmp -s "${derived_public_key}" "${ROOT}/install/vrooli-release.pub"; then
    printf '%s\n' 'release signing key does not match install/vrooli-release.pub' >&2
    exit 1
fi
rm -f "${derived_public_key}"

# shellcheck source=../packages/cli-core/install/platform.sh
source "${ROOT}/packages/cli-core/install/platform.sh"

# Authenticated release provenance: defines the exact version/revision/source
# digest/target matrix the signed manifest covers so `vrooli node status` and
# the release installer can report and verify what was installed.
if [[ ! "${VERSION}" =~ ^[A-Za-z0-9][A-Za-z0-9._+-]*$ ]]; then
    printf 'release version contains unsafe characters: %s\n' "${VERSION}" >&2
    exit 1
fi
channel="${VROOLI_RELEASE_CHANNEL:-}"
if [[ -z "${channel}" ]]; then
    case "${VERSION}" in
        *-edge.*|*-edge|edge) channel=edge ;;
        *) channel=release ;;
    esac
fi
if [[ "${channel}" != "edge" && "${channel}" != "release" ]]; then
    printf 'release channel must be edge or release: %s\n' "${channel}" >&2
    exit 1
fi
revision="${VROOLI_RELEASE_REVISION:-}"
if [[ -z "${revision}" ]]; then
    revision=$(git -C "${ROOT}" rev-parse HEAD 2>/dev/null || true)
fi
if [[ ! "${revision}" =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]; then
    printf 'unable to resolve a valid git revision for release provenance; set VROOLI_RELEASE_REVISION\n' >&2
    exit 1
fi
dirty=false
if [[ -n "$(git -C "${ROOT}" status --porcelain 2>/dev/null || true)" ]]; then
    dirty=true
fi
built_at="${VROOLI_RELEASE_BUILT_AT:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
if [[ ! "${built_at}" =~ ^[0-9A-Za-z:._+-]+$ ]]; then
    printf 'release build timestamp contains unsafe characters: %s\n' "${built_at}" >&2
    exit 1
fi
release_source_digest=$(vrooli_sha256 "${OUT}/vrooli-source.tar.gz")
release_targets_json=$(go run "${ROOT}/cmd/vrooli-dist" --print-node-targets)
cat > "${OUT}/release-info.json" <<JSON
{
  "schema_version": 1,
  "version": "${VERSION}",
  "channel": "${channel}",
  "revision": "${revision}",
  "dirty": ${dirty},
  "built_at": "${built_at}",
  "source_sha256": "${release_source_digest}",
  "targets": ${release_targets_json}
}
JSON

manifest="${OUT}/SHA256SUMS"
: > "${manifest}"
for path in "${OUT}"/*; do
    name=$(basename "${path}")
    [[ "${name}" == SHA256SUMS || "${name}" == SHA256SUMS.sig ]] && continue
    printf '%s  %s\n' "$(vrooli_sha256 "${path}")" "${name}" >> "${manifest}"
done

openssl dgst -sha256 -sign "${SIGNING_KEY}" "${manifest}" | openssl base64 -A > "${OUT}/SHA256SUMS.sig"
vrooli_verify_signature "${manifest}" "${OUT}/SHA256SUMS.sig" "${ROOT}/install/vrooli-release.pub"

# --node-bundle --all succeeded above, which proves every supported target's
# CLI/bridge/agent/support bundle exists in the output directory.
printf 'Packaged signed Vrooli release assets in %s\n' "${OUT}"
