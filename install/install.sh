#!/bin/sh
# Authenticated Vrooli release installer (POSIX).
#
# This shim owns only the small pre-execution trust boundary: it obtains the
# record-verification tools, fetches the release manifest and signature, checks
# them with the embedded release public key, verifies the downloaded CLI binary
# and its freshness sidecar, and then hands those verified files to
# `vrooli node install-release`. All source, resource-artifact, node-bundle,
# PATH, and setup handling is shared Go code across Linux, macOS, and Windows.
set -eu

run_setup=0
setup_profile=
install_source=${VROOLI_INSTALL_SOURCE:-1}
install_resources=1
cli_only=0
while [ $# -gt 0 ]; do
    case "$1" in
        --run-setup) run_setup=1; shift ;;
        --profile)
            [ $# -ge 2 ] || { printf '%s\n' '--profile requires a value' >&2; exit 2; }
            [ -n "$2" ] || { printf '%s\n' '--profile must not be empty' >&2; exit 2; }
            setup_profile=$2
            shift 2
            ;;
        --profile=*)
            setup_profile=${1#--profile=}
            [ -n "$setup_profile" ] || { printf '%s\n' '--profile must not be empty' >&2; exit 2; }
            shift
            ;;
        --no-source) install_source=0; shift ;;
        --no-resources) install_resources=0; shift ;;
        --cli-only) cli_only=1; shift ;;
        -h|--help)
            printf '%s\n' 'Usage: install.sh [--run-setup] [--profile NAME] [--no-source] [--no-resources] [--cli-only]'
            printf '%s\n' 'Set VROOLI_NONINTERACTIVE=1 to disable sudo prompts (requires passwordless sudo).'
            exit 0
            ;;
        *)
            printf 'unknown install argument: %s\n' "$1" >&2
            exit 2
            ;;
    esac
done
if [ "$run_setup" = 1 ] && { [ "$install_source" = 0 ] || [ "$cli_only" = 1 ]; }; then
    printf '%s\n' '--run-setup requires source installation (do not combine it with --no-source or --cli-only)' >&2
    exit 1
fi

repository=${VROOLI_GITHUB_REPOSITORY:-Vrooli/Vrooli}
version=${VROOLI_VERSION:-latest}
if [ -n "${VROOLI_RELEASE_BASE_URL:-}" ]; then
    release_base=${VROOLI_RELEASE_BASE_URL%/}
elif [ "${version}" = latest ]; then
    release_base="https://github.com/${repository}/releases/latest/download"
else
    case "${version}" in
        edge) tag=edge ;;
        v*) tag=${version} ;;
        *) tag=v${version} ;;
    esac
    release_base="https://github.com/${repository}/releases/download/${tag}"
fi

if ! command -v curl >/dev/null 2>&1; then
    printf '%s\n' 'curl is required to install Vrooli' >&2
    exit 1
fi

has_controlling_terminal() {
    case "${VROOLI_NONINTERACTIVE:-}" in
        1|true|TRUE|yes|YES) return 1 ;;
    esac
    if [ -t 0 ]; then
        return 0
    fi
    ( : </dev/tty ) 2>/dev/null
}

run_bootstrap_privileged() {
    if [ "$(id -u)" = 0 ]; then
        "$@"
        return
    fi
    if command -v sudo >/dev/null 2>&1; then
        if has_controlling_terminal; then
            printf 'Vrooli needs administrator access to install release verification tools: %s\n' "$*"
            sudo "$@"
        else
            printf 'Vrooli needs administrator access to install release verification tools (non-interactive sudo): %s\n' "$*"
            sudo -n "$@"
        fi
        return
    fi
    printf '%s\n' 'Release verification tools are missing and sudo is unavailable' >&2
    return 1
}

install_bootstrap_tools() {
    packages=$1
    printf 'Installing required release verification tools: %s\n' "${packages}"
    if command -v apt-get >/dev/null 2>&1; then
        run_bootstrap_privileged apt-get update
        # Package names are fixed values assembled above, not user input.
        # shellcheck disable=SC2086
        run_bootstrap_privileged apt-get install -y --no-install-recommends ${packages}
    elif command -v dnf >/dev/null 2>&1; then
        # shellcheck disable=SC2086
        run_bootstrap_privileged dnf install -y ${packages}
    elif command -v yum >/dev/null 2>&1; then
        # shellcheck disable=SC2086
        run_bootstrap_privileged yum install -y ${packages}
    elif command -v zypper >/dev/null 2>&1; then
        # shellcheck disable=SC2086
        run_bootstrap_privileged zypper --non-interactive install ${packages}
    elif command -v pacman >/dev/null 2>&1; then
        # shellcheck disable=SC2086
        run_bootstrap_privileged pacman -Sy --needed --noconfirm ${packages}
    elif command -v apk >/dev/null 2>&1; then
        # shellcheck disable=SC2086
        run_bootstrap_privileged apk add --no-cache ${packages}
    else
        printf 'Cannot install release verification tools (%s): no supported package manager found\n' "${packages}" >&2
        return 1
    fi
}

if ! command -v openssl >/dev/null 2>&1; then
    if ! install_bootstrap_tools openssl; then
        printf '%s\n' 'OpenSSL is required to authenticate the Vrooli release manifest and automatic installation failed' >&2
        exit 1
    fi
fi
if ! command -v openssl >/dev/null 2>&1; then
    printf '%s\n' 'OpenSSL is required to authenticate the Vrooli release manifest and automatic installation failed' >&2
    exit 1
fi

work_dir=$(mktemp -d "${TMPDIR:-/tmp}/vrooli-install.XXXXXX")
# shellcheck disable=SC2317 # invoked by the EXIT/HUP/INT/TERM trap below
cleanup() { rm -rf "${work_dir}"; }
trap cleanup EXIT HUP INT TERM

helper_asset=vrooli-install-lib.sh
manifest_asset=SHA256SUMS
signature_asset=SHA256SUMS.sig
curl -fsSL --retry 3 --retry-delay 1 -o "${work_dir}/${helper_asset}" "${release_base}/${helper_asset}"
curl -fsSL --retry 3 --retry-delay 1 -o "${work_dir}/${manifest_asset}" "${release_base}/${manifest_asset}"
curl -fsSL --retry 3 --retry-delay 1 -o "${work_dir}/${signature_asset}" "${release_base}/${signature_asset}"

if [ -n "${VROOLI_RELEASE_PUBLIC_KEY_FILE:-}" ]; then
    cp "${VROOLI_RELEASE_PUBLIC_KEY_FILE}" "${work_dir}/vrooli-release.pub"
else
cat > "${work_dir}/vrooli-release.pub" <<'VROOLI_RELEASE_PUBLIC_KEY'
-----BEGIN PUBLIC KEY-----
MIIBojANBgkqhkiG9w0BAQEFAAOCAY8AMIIBigKCAYEAzTHpnCxVTVn7wSr/ZCpl
J5U07JXI5BLwpXoz2HVljpD4Rxv3A++PQ3E6Yje0C/F7AKH6+KAToETwPxiFxOQZ
VuU9ZYJXDMOIxEvOqu0yBKaQC2o2sv+JTmoWCCmxf4ADk2JQ/zMvHZpy9tO0Z1Tg
1dGORGV9UaKd7l5Lm7Aam0VtJ6NDXuzwbTb+Ag+98xiM88MJX1RcJVdM5auwExKg
qmHsBiFIL48jRCaJYMDtk5uB7UkFw9QsqbG4PM2J7lGnf5UgyIcM7KXH5HU009rq
apqFy9dt6BlAS4xByEpOB0uf7v79zdNqRiKPhC0Zu3rT4mfslhz9TQj2q1C/zfOH
XflKh/DY9qvhlD6rXbRCrIf31PP1ZVzu4sryQxxrPEAfNsdns4mmmSSGwVkKIn+/
dOCvbCEAy83Mxt5XN66Yn94rKO/8Z2V3qer7789Fq39fJC4fkbngFkLqpG9HxSl5
xOWW4L6Cfs7uecjvPUcxOqWkcpFR3PTM9gcGdqonbagLAgMBAAE=
-----END PUBLIC KEY-----
VROOLI_RELEASE_PUBLIC_KEY
fi

openssl base64 -d -A -in "${work_dir}/${signature_asset}" -out "${work_dir}/manifest.sig"
if ! openssl dgst -sha256 -verify "${work_dir}/vrooli-release.pub" -signature "${work_dir}/manifest.sig" "${work_dir}/${manifest_asset}" >/dev/null 2>&1; then
    printf '%s\n' 'Vrooli release signature verification failed; nothing was installed' >&2
    exit 1
fi

expected_helper=
while read -r digest filename _rest; do
    filename=${filename#\*}
    if [ "${filename}" = "${helper_asset}" ]; then expected_helper=${digest}; break; fi
done < "${work_dir}/${manifest_asset}"
if [ -z "${expected_helper}" ]; then
    printf '%s\n' 'Vrooli release manifest does not authenticate the installer helper' >&2
    exit 1
fi
actual_helper=$(openssl dgst -sha256 "${work_dir}/${helper_asset}" | sed 's/^.*= //')
if [ "${actual_helper}" != "${expected_helper}" ]; then
    printf '%s\n' 'Vrooli installer helper checksum mismatch; nothing was installed' >&2
    exit 1
fi

# shellcheck source=../packages/cli-core/install/platform.sh
. "${work_dir}/${helper_asset}"
os_name=$(vrooli_detect_os)
arch_name=$(vrooli_detect_arch)
suffix=
if [ "${os_name}" = windows ]; then suffix=.exe; fi
asset="vrooli_${os_name}_${arch_name}${suffix}"
sidecar_asset="${asset}.fp"
vrooli_download "${release_base}/${asset}" "${work_dir}/${asset}"
vrooli_download "${release_base}/${sidecar_asset}" "${work_dir}/${sidecar_asset}"
vrooli_verify_checksum "${work_dir}/${manifest_asset}" "${asset}" "${work_dir}/${asset}"
vrooli_verify_checksum "${work_dir}/${manifest_asset}" "${sidecar_asset}" "${work_dir}/${sidecar_asset}"
chmod 0755 "${work_dir}/${asset}"

set -- node install-release \
    --release-base-url "${release_base}" \
    --manifest "${work_dir}/${manifest_asset}" \
    --signature "${work_dir}/${signature_asset}" \
    --public-key "${work_dir}/vrooli-release.pub" \
    --binary "${work_dir}/${asset}" \
    --sidecar "${work_dir}/${sidecar_asset}"
if [ "$install_source" = 0 ]; then set -- "$@" --no-source; fi
if [ "$install_resources" = 0 ]; then set -- "$@" --no-resources; fi
if [ "$cli_only" = 1 ]; then set -- "$@" --cli-only; fi
if [ "$run_setup" = 1 ]; then set -- "$@" --run-setup; fi
if [ -n "${setup_profile}" ]; then set -- "$@" --profile "${setup_profile}"; fi

status=0
"${work_dir}/${asset}" "$@" || status=$?
exit "${status}"
