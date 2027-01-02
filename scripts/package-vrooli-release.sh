#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
OUT="${VROOLI_RELEASE_OUT:-${ROOT}/dist/vrooli-release}"
VERSION="${VROOLI_VERSION:-}"
SIGNING_KEY="${VROOLI_RELEASE_SIGNING_KEY_FILE:-}"

PREBUILT="${VROOLI_RELEASE_PREBUILT_DIR:-}"
DRY_RUN=false
WORK_DIR=""
WORK_DIR_ID=""
NODE_BUNDLE_DIR=""
NODE_BUNDLE_DIR_ID=""
PUBLISH_DIR=""
PUBLISH_DIR_ID=""
CREATED_DIRS=()

die() {
    printf '%s\n' "$*" >&2
    exit 1
}

path_identity() {
    local path="$1"
    if stat -c '%d:%i' -- "${path}" 2>/dev/null; then
        return 0
    fi
    stat -f '%d:%i' -- "${path}" 2>/dev/null
}

reject_linked_or_unsafe_path() {
    local label="$1" raw="$2" path prefix="" part
    if [[ -z "${raw}" || "${raw}" == *$'\n'* || "${raw}" == *$'\r'* ]]; then
        die "${label} path is empty or contains unsafe characters"
    fi
    path="${raw}"
    if [[ "${path}" != /* ]]; then
        path="${PWD}/${path}"
    fi
    local IFS='/'
    local parts=()
    read -r -a parts <<< "${path}"
    for part in "${parts[@]}"; do
        [[ -z "${part}" || "${part}" == "." ]] && continue
        if [[ "${part}" == ".." ]]; then
            die "${label} path must not contain '..': ${raw}"
        fi
        prefix="${prefix}/${part}"
        if [[ -L "${prefix}" ]]; then
            die "${label} path must not traverse a symbolic link: ${prefix}"
        fi
    done
}

canonical_path() {
    local raw="$1"
    if command -v realpath >/dev/null 2>&1; then
        realpath -m -- "${raw}"
        return
    fi
    local parent base
    parent=$(dirname -- "${raw}")
    base=$(basename -- "${raw}")
    if [[ ! -d "${parent}" ]]; then
        die "realpath is required to resolve a non-existent parent: ${raw}"
    fi
    printf '%s/%s\n' "$(cd -P -- "${parent}" && pwd -P)" "${base}"
}

reject_non_directory_parent() {
    local label="$1" raw="$2" path prefix="" part
    path="$(dirname -- "${raw}")"
    local IFS='/'
    local parts=()
    read -r -a parts <<< "${path}"
    for part in "${parts[@]}"; do
        [[ -z "${part}" || "${part}" == "." ]] && continue
        prefix="${prefix}/${part}"
        if [[ -e "${prefix}" && ! -d "${prefix}" ]]; then
            die "${label} parent path component is not a directory: ${prefix}"
        fi
    done
}

ensure_output_parent() {
    local parent="$1" current="${parent}" dir
    local missing=()
    while [[ ! -e "${current}" ]]; do
        missing=("${current}" "${missing[@]}")
        if [[ "${current}" == "/" ]]; then
            break
        fi
        current="${current%/*}"
        [[ -z "${current}" ]] && current="/"
    done
    for dir in "${missing[@]}"; do
        if mkdir -- "${dir}" 2>/dev/null; then
            CREATED_DIRS+=("${dir}")
        elif [[ ! -d "${dir}" ]]; then
            die "unable to create output parent directory: ${dir}"
        fi
    done
}

remove_owned_dir() {
    local path="$1" identity="$2"
    if [[ -n "${path}" && -n "${identity}" && -d "${path}" && ! -L "${path}" ]]; then
        if [[ "$(path_identity "${path}" || true)" == "${identity}" ]]; then
            rm -rf -- "${path}"
        fi
    fi
}

cleanup() {
    local status=$?
    trap - EXIT INT TERM HUP
    remove_owned_dir "${PUBLISH_DIR}" "${PUBLISH_DIR_ID}"
    remove_owned_dir "${WORK_DIR}" "${WORK_DIR_ID}"
    remove_owned_dir "${NODE_BUNDLE_DIR}" "${NODE_BUNDLE_DIR_ID}"
    if [[ ${status} -ne 0 ]]; then
        local index
        for ((index = ${#CREATED_DIRS[@]} - 1; index >= 0; index--)); do
            rmdir -- "${CREATED_DIRS[$index]}" 2>/dev/null || true
        done
    fi
    exit "${status}"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

usage() {
    printf '%s\n' 'Usage: package-vrooli-release.sh --version <vX.Y.Z> --signing-key <private.pem> [--out <directory>] [--prebuilt <directory>]'
    printf '%s\n' '       package-vrooli-release.sh --version <vX.Y.Z> --dry-run [--out <directory>] [--prebuilt <directory>]'
    printf '%s\n' '  --prebuilt  stage CLI binaries built on another runner (darwin must be built on macOS for a working Keychain)'
    printf '%s\n' '  --dry-run   stage an unsigned, non-promotable validation bundle (no signing key required)'
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --version) VERSION=${2:?missing version}; shift 2 ;;
        --signing-key) SIGNING_KEY=${2:?missing signing key}; shift 2 ;;
        --out) OUT=${2:?missing output directory}; shift 2 ;;
        --prebuilt) PREBUILT=${2:?missing prebuilt directory}; shift 2 ;;
        --dry-run) DRY_RUN=true; shift ;;
        --help|-h) usage; exit 0 ;;
        *) printf 'unknown argument: %s\n' "$1" >&2; usage >&2; exit 2 ;;
    esac
done

if [[ "${DRY_RUN}" == "true" ]]; then
    if [[ -n "${SIGNING_KEY}" ]]; then
        printf '%s\n' '--dry-run does not accept a signing key; dry-run artifacts are unsigned and non-promotable' >&2
        exit 2
    fi
else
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
fi
if [[ -z "${VERSION}" ]]; then
    usage >&2
    exit 2
fi

reject_linked_or_unsafe_path "output" "${OUT}"
OUT_CANON="$(canonical_path "${OUT}")"
if [[ "${OUT_CANON}" == "/" || "${OUT_CANON}" == "${ROOT}" || "${ROOT}/" == "${OUT_CANON}/"* ]]; then
    die "output path would overlap or contain the repository root: ${OUT}"
fi
if [[ -e "${OUT_CANON}" || -L "${OUT_CANON}" ]]; then
    die "output path already exists; refusing to replace existing work: ${OUT}"
fi
reject_non_directory_parent "output" "${OUT_CANON}"

PREBUILT_CANON=""
if [[ -n "${PREBUILT}" ]]; then
    reject_linked_or_unsafe_path "prebuilt" "${PREBUILT}"
    PREBUILT_CANON="$(canonical_path "${PREBUILT}")"
    if [[ "${PREBUILT_CANON}" == "/" ]]; then
        die "prebuilt directory must not be the filesystem root"
    fi
    if [[ ! -d "${PREBUILT_CANON}" ]]; then
        die "prebuilt directory does not exist: ${PREBUILT}"
    fi
    if [[ "${OUT_CANON}" == "${PREBUILT_CANON}" || "${OUT_CANON}" == "${PREBUILT_CANON}/"* || "${PREBUILT_CANON}" == "${OUT_CANON}/"* ]]; then
        die "prebuilt directory must not overlap the output path"
    fi
fi

# Validate release identity, checkout revision and source cleanliness before
# building, staging or signing any bytes.
if [[ ! "${VERSION}" =~ ^[A-Za-z0-9][A-Za-z0-9._+-]*$ ]]; then
    die "release version contains unsafe characters: ${VERSION}"
fi
channel="${VROOLI_RELEASE_CHANNEL:-}"
if [[ -z "${channel}" ]]; then
    case "${VERSION}" in
        *-edge.*|*-edge|edge) channel=edge ;;
        *) channel=release ;;
    esac
fi
if [[ "${channel}" != "edge" && "${channel}" != "release" ]]; then
    die "release channel must be edge or release: ${channel}"
fi
head_revision="$(git -C "${ROOT}" rev-parse HEAD 2>/dev/null || true)"
if [[ ! "${head_revision}" =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]; then
    die "unable to resolve checkout HEAD for release provenance"
fi
revision="${VROOLI_RELEASE_REVISION:-${head_revision}}"
if [[ ! "${revision}" =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]; then
    die "unable to resolve a valid git revision for release provenance; set VROOLI_RELEASE_REVISION"
fi
if [[ "${revision}" != "${head_revision}" ]]; then
    die "release revision ${revision} does not match checkout HEAD ${head_revision}"
fi
built_at="${VROOLI_RELEASE_BUILT_AT:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
if [[ ! "${built_at}" =~ ^[0-9A-Za-z:._+-]+$ ]]; then
    die "release build timestamp contains unsafe characters: ${built_at}"
fi
if ! source_status="$(git -C "${ROOT}" status --porcelain 2>/dev/null)"; then
    die "unable to determine release source dirty state"
fi
dirty=false
if [[ -n "${source_status}" ]]; then
    dirty=true
fi
if [[ "${DRY_RUN}" != "true" && "${dirty}" == "true" ]]; then
    die "refusing to create a production release from a dirty source tree"
fi

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/vrooli-release-work.XXXXXX")" || die "unable to create a fresh release work directory"
if [[ ! -d "${WORK_DIR}" || -L "${WORK_DIR}" ]]; then
    die "unable to create a fresh release work directory"
fi
WORK_DIR_ID="$(path_identity "${WORK_DIR}")" || die "unable to identify the fresh release work directory"
NODE_BUNDLE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/vrooli-node-bundle.XXXXXX")" || die "unable to create a fresh node bundle scratch directory"
if [[ ! -d "${NODE_BUNDLE_DIR}" || -L "${NODE_BUNDLE_DIR}" ]]; then
    die "unable to create a fresh node bundle scratch directory"
fi
NODE_BUNDLE_DIR_ID="$(path_identity "${NODE_BUNDLE_DIR}")" || die "unable to identify the fresh node bundle scratch directory"

# Darwin binaries must be produced on a macOS host: the Keychain adapter needs
# cgo and the macOS SDK, and a cgo-free darwin build ships with no credential
# backend at all. The release workflow builds them in a macos job and hands them
# over here; --skip-existing then builds only the targets still missing.
if [[ -n "${PREBUILT_CANON}" ]]; then
    reject_linked_or_unsafe_path "prebuilt" "${PREBUILT}"
    if [[ ! -d "${PREBUILT_CANON}" || -L "${PREBUILT_CANON}" ]]; then
        die "prebuilt directory disappeared or became linked: ${PREBUILT}"
    fi
    staged=0
    shopt -s nullglob
    prebuilt_files=("${PREBUILT_CANON}"/vrooli_*)
    shopt -u nullglob
    for path in "${prebuilt_files[@]}"; do
        name="$(basename -- "${path}")"
        if [[ ! "${name}" =~ ^[A-Za-z0-9._-]+$ || -L "${path}" || ! -f "${path}" ]]; then
            die "prebuilt entry must be a regular, non-linked file with a safe name: ${path}"
        fi
        cp -- "${path}" "${NODE_BUNDLE_DIR}/"
        staged=$((staged + 1))
    done
    if [[ "${staged}" -eq 0 ]]; then
        die "prebuilt directory ${PREBUILT} contains no vrooli_* binaries"
    fi
    printf 'Adopted %s prebuilt release files from %s\n' "${staged}" "${PREBUILT}"
fi
# Build (or adopt already-staged) the complete node bundle for the release
# matrix through one typed contract: Vrooli CLI, Bridge CLI, node agent, and
# their shared freshness sidecars. The agent and Bridge CLI are cgo-free so a
# release-installed machine can bootstrap in prebuilt mode with no Go or git.
go run "${ROOT}/cmd/vrooli-dist" --root "${ROOT}" --node-bundle --release-layout --all --skip-existing --out-dir "${NODE_BUNDLE_DIR}" --version "${VERSION}"
go run "${ROOT}/cmd/vrooli-dist" --stage-release-node-bundle --source "${NODE_BUNDLE_DIR}" --out-dir "${WORK_DIR}"

# --node-bundle --all --release-layout verifies the complete release layout after
# adopting any prebuilt files, including the Darwin Keychain cgo linkage. The
# typed stager copies only the exact signed-release payload from private build
# scratch, leaving framework locks and build receipts out of the output.
# Resource artifacts are built by the native release tool, once, for every
# manifest that declares a prebuilt distribution. They are included in
# SHA256SUMS and the release signature below; deployed desktops never run a
# resource source build.
go run "${ROOT}/cmd/vrooli-dist" --root "${ROOT}" --resource-artifacts --out-dir "${WORK_DIR}"
for asset in \
    "packages/cli-core/install/platform.sh:vrooli-install-lib.sh" \
    "packages/cli-core/install/Platform.ps1:vrooli-install-lib.ps1" \
    "install/install.sh:install.sh" \
    "install/install.ps1:install.ps1" \
    "install/bridge-node.sh:bridge-node.sh" \
    "install/bridge-node.ps1:bridge-node.ps1" \
    "install/vrooli-release.pub:vrooli-release.pub"; do
    cp "${ROOT}/${asset%%:*}" "${WORK_DIR}/${asset##*:}"
done

if [[ "${DRY_RUN}" == "true" ]]; then
    printf '%s\n' 'This directory is an unsigned, non-promotable release dry-run. Do not publish these files.' > "${WORK_DIR}/DRY-RUN-NOT-RELEASABLE"
else
    derived_public_key="${WORK_DIR}/.derived-release-public.pem"
    openssl pkey -in "${SIGNING_KEY}" -pubout -out "${derived_public_key}" >/dev/null 2>&1
    if ! cmp -s "${derived_public_key}" "${ROOT}/install/vrooli-release.pub"; then
        printf '%s\n' 'release signing key does not match install/vrooli-release.pub' >&2
        exit 1
    fi
    rm -f "${derived_public_key}"
fi

# shellcheck source=../packages/cli-core/install/platform.sh
source "${ROOT}/packages/cli-core/install/platform.sh"

# Package the release source under one Vrooli/ prefix. Production signatures
# only ever cover tracked files from a clean checkout; local dry-runs may also
# validate the visible working tree. Prefix member names in the archive header.
# Host tar substitutions can also rewrite symlink destinations, breaking
# relative links on installation.
if [[ "${DRY_RUN}" == "true" ]]; then
    source_selection=(git -C "${ROOT}" ls-files -z -c -o --exclude-standard)
else
    source_selection=(git -C "${ROOT}" ls-files -z -c --exclude-standard)
fi
if ! "${source_selection[@]}" |
    go run "${ROOT}/cmd/vrooli-dist" --source-archive --root "${ROOT}" --output "${WORK_DIR}/vrooli-source.tar.gz"; then
    die "unable to package release source archive"
fi

release_source_digest=$(vrooli_sha256 "${WORK_DIR}/vrooli-source.tar.gz")
release_targets_json=$(go run "${ROOT}/cmd/vrooli-dist" --print-node-targets)
cat > "${WORK_DIR}/release-info.json" <<JSON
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

manifest="${WORK_DIR}/SHA256SUMS"
: > "${manifest}"
for path in "${WORK_DIR}"/*; do
    name=$(basename "${path}")
    [[ "${name}" == SHA256SUMS || "${name}" == SHA256SUMS.sig ]] && continue
    printf '%s  %s\n' "$(vrooli_sha256 "${path}")" "${name}" >> "${manifest}"
done

if [[ "${DRY_RUN}" == "true" ]]; then
    rm -f "${WORK_DIR}/SHA256SUMS.sig"
else
    openssl dgst -sha256 -sign "${SIGNING_KEY}" "${manifest}" | openssl base64 -A > "${WORK_DIR}/SHA256SUMS.sig"
    vrooli_verify_signature "${manifest}" "${WORK_DIR}/SHA256SUMS.sig" "${ROOT}/install/vrooli-release.pub"
fi

verify_mode=production
if [[ "${DRY_RUN}" == "true" ]]; then
    verify_mode=development-local
fi
go run "${ROOT}/cmd/vrooli-dist" \
    --verify-release-distribution \
    --out-dir "${WORK_DIR}" \
    --root "${ROOT}" \
    --version "${VERSION}" \
    --channel "${channel}" \
    --revision "${revision}" \
    --trust-mode "${verify_mode}"

publish_directory_atomically() {
    local source="$1" destination="$2"
    (cd "${ROOT}" && go run "${ROOT}/cmd/vrooli-dist" --publish-directory "${source}" "${destination}")
}

publish_staged_release() {
    local source="$1" destination="$2" parent entry
    local entries=()
    local source_identity destination_identity expected_inventory actual_inventory

    reject_linked_or_unsafe_path "output" "${OUT}"
    if [[ "$(canonical_path "${OUT}")" != "${destination}" ]]; then
        die "output path changed while staging: ${OUT}"
    fi
    if [[ -e "${destination}" || -L "${destination}" ]]; then
        die "output path appeared while staging; refusing to replace existing work: ${OUT}"
    fi
    reject_non_directory_parent "output" "${destination}"
    parent="$(dirname -- "${destination}")"
    ensure_output_parent "${parent}"

    reject_linked_or_unsafe_path "output" "${OUT}"
    if [[ -e "${destination}" || -L "${destination}" ]]; then
        die "output path appeared while staging; refusing to replace existing work: ${OUT}"
    fi
    PUBLISH_DIR="$(mktemp -d "${parent}/.vrooli-release-publish.XXXXXX")" || die "unable to create a fresh output publishing directory"
    if [[ ! -d "${PUBLISH_DIR}" || -L "${PUBLISH_DIR}" ]]; then
        die "unable to create a fresh output publishing directory"
    fi
    PUBLISH_DIR_ID="$(path_identity "${PUBLISH_DIR}")" || die "unable to identify the output publishing directory"
    shopt -s dotglob nullglob
    entries=("${source}"/*)
    shopt -u dotglob nullglob
    if [[ ${#entries[@]} -eq 0 ]]; then
        die "no staged release assets are available to publish"
    fi
    for entry in "${entries[@]}"; do
        mv -- "${entry}" "${PUBLISH_DIR}/" || die "unable to stage release output for publication"
    done

    reject_linked_or_unsafe_path "output" "${OUT}"
    if [[ -e "${destination}" || -L "${destination}" ]]; then
        die "output path appeared while staging; refusing to replace existing work: ${OUT}"
    fi
    source_identity="$(path_identity "${PUBLISH_DIR}" 2>/dev/null || true)"
    if [[ -z "${source_identity}" ]]; then
        die "unable to identify the staged output directory"
    fi
    shopt -s dotglob nullglob
    entries=("${PUBLISH_DIR}"/*)
    shopt -u dotglob nullglob
    expected_inventory="$(printf '%s\n' "${entries[@]##*/}" | LC_ALL=C sort)"

    if ! publish_directory_atomically "${PUBLISH_DIR}" "${destination}"; then
        die "unable to publish release output atomically without replacing existing work: ${OUT}"
    fi
    if [[ -e "${PUBLISH_DIR}" || -L "${PUBLISH_DIR}" ]]; then
        die "atomic publication did not move the staged directory; preserving concurrent output: ${OUT}"
    fi
    if [[ ! -d "${destination}" || -L "${destination}" ]]; then
        die "published release output is missing or linked: ${OUT}"
    fi
    destination_identity="$(path_identity "${destination}" 2>/dev/null || true)"
    if [[ -z "${destination_identity}" || "${destination_identity}" != "${source_identity}" ]]; then
        die "published release output is not the newly staged directory: ${OUT}"
    fi
    shopt -s dotglob nullglob
    entries=("${destination}"/*)
    shopt -u dotglob nullglob
    actual_inventory="$(printf '%s\n' "${entries[@]##*/}" | LC_ALL=C sort)"
    if [[ "${actual_inventory}" != "${expected_inventory}" ]]; then
        die "published release output inventory differs from the verified stage: ${OUT}"
    fi
    PUBLISH_DIR=""
    PUBLISH_DIR_ID=""
}

publish_staged_release "${WORK_DIR}" "${OUT_CANON}"

if [[ "${DRY_RUN}" == "true" ]]; then
    printf 'Packaged unsigned, non-promotable Vrooli release dry-run assets in %s\n' "${OUT}"
else
    printf 'Packaged signed Vrooli release assets in %s\n' "${OUT}"
fi
