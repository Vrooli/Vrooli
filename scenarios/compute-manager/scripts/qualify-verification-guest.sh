#!/usr/bin/env bash
# One offline KVM guest, a simulated provider and a real checkout worker.
# Never provisions browser assets, a remote server or a host network.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
cm=$PWD
dc=$(cd ../device-control && pwd)
orders=$(cd ../landing-page-business-suite && pwd)
[[ "$EUID" != 0 && "$(uname -sm)" == "Linux x86_64" && -w /dev/kvm ]] || {
  echo "Use an unprivileged Linux amd64 account with KVM access." >&2
  exit 2
}
for command in qemu-system-x86_64 qemu-img cloud-localds genisoimage bwrap systemd-cryptsetup ldd; do
  command -v "$command" >/dev/null
done
# This is the managed, distribution-bwrap-only policy from
# internal/apparmorprofiles. Never stage a locally customized profile.
echo 'ebc485a6fcdcf02354a678901db8b87ce92b4cb676b70d1293f5161539ff9c65  /etc/apparmor.d/vrooli-bubblewrap' | sha256sum -c -
export GOWORK=off GOPROXY=off GOSUMDB=off GOMAXPROCS=2 GOFLAGS=-p=1
version=$(cat "$dc/verification/assets/go.version")
cache=$(GOTOOLCHAIN=local go env GOMODCACHE)
if [[ -x "$cache/golang.org/toolchain@v0.0.1-$version.linux-amd64/bin/go" ]]; then
  export GOROOT="$cache/golang.org/toolchain@v0.0.1-$version.linux-amd64"
  export PATH="$GOROOT/bin:$PATH"
fi
export GOTOOLCHAIN="$version"
[[ "$(go env GOVERSION)" == "$version" ]]
S=$(mktemp -d /tmp/verification-media-XXXXXXXX)
trap 'rm -r -- "$S"' EXIT
make -C "$dc" verification-worker-package OUT="$S/worker"
sha256sum "$S/worker/verification-worker" |awk '{print "Packaged verification-worker SHA-256 " $1}'
(cd "$dc/api" && CGO_ENABLED=0 go test -c -o "$S/checkout.test" ./cmd/verification-worker)
(cd "$orders/api" && CGO_ENABLED=0 go test -tags lpbs_qualification -c -o "$S/orders.test" ./internal/commerce)
cp "$dc/api/internal/verification/fixtures/healthy.html" "$S/"
root="$S/tree"
mkdir -p "$root"/{var/tmp/dc-worker-test-guest,usr/bin,usr/share/fonts/truetype,usr/lib/x86_64-linux-gnu,etc/apparmor.d}
cp -al "$S/worker" "$root/var/tmp/dc-worker-test-guest/release"
cp -al "$S"/{checkout.test,healthy.html,orders.test} "$root/var/tmp/dc-worker-test-guest/"
cp /usr/bin/{bwrap,systemd-cryptsetup} "$root/usr/bin/"
cp /etc/apparmor.d/vrooli-bubblewrap "$root/etc/apparmor.d/"
mkdir -p "$root/etc/fonts"
printf '%s\n' '<fontconfig><dir>/usr/share/fonts</dir><cachedir>/var/cache/fontconfig</cachedir><cachedir prefix="xdg">fontconfig</cachedir></fontconfig>' >"$root/etc/fonts/fonts.conf"
mkdir -p "$root/usr/lib/systemd/user/sockets.target.wants"
cp -p /usr/lib/systemd/user/dbus.{service,socket} "$root/usr/lib/systemd/user/"
ln -s ../dbus.socket "$root/usr/lib/systemd/user/sockets.target.wants/dbus.socket"
cp -a /usr/share/fonts/truetype/dejavu "$root/usr/share/fonts/truetype/"
libs="$root/usr/lib/x86_64-linux-gnu"
runtime="$S/worker/verification/runtime/dedicated"
for file in "$runtime/chrome-headless-shell-linux64/chrome-headless-shell" "$runtime/node" /usr/bin/{bwrap,systemd-cryptsetup} /usr/lib/x86_64-linux-gnu/lib{fontconfig,freetype,nssckbi,softokn3,freebl3,freeblpriv3,sqlite3,nssdbm3}.so*; do
  [[ -e $file ]] || continue
  [[ $file != /usr/lib/* ]] || cp -L "$file" "$libs/"
  ldd "$file" | awk '/=> \/(usr\/)?lib\/x86_64-linux-gnu\// {print $3}'|while read -r lib;do
    case "${lib##*/}" in libc.so*|libdl.so*|libpthread.so*|libm.so*|ld-linux*|libgcc*|librt.so*|libresolv.so*) continue;; esac
    [[ -e "$libs/${lib##*/}" ]] || cp -L "$lib" "$libs/"
  done
done
find "$root"/{usr,etc} -type d -exec chmod 0755 {} +
chmod 0755 "$root"/{var,var/tmp,usr/bin/bwrap}
chmod 0644 "$libs"/* "$root"/etc/{fonts/fonts.conf,apparmor.d/vrooli-bubblewrap}
mkdir -p "$S/disk"
if [[ -n ${CLIENT_DIR:-} || -n ${VROOLI_X402_SDK_DIR:-} ]]; then
  bash "$cm/scripts/stage-verification-checkout.sh" "$S"
fi
tar -C "$root" -cpf "$S/disk/guest.tar" .
du -sm "$S/disk" |awk '{print "Offline guest media MiB " $1}'
cd "$cm/api"
VROOLI_VERIFICATION_GUEST_PAYLOAD="$S/disk" \
  go test -count=1 -tags compute_qualification -timeout=10m -v ./handlers/instance -run '^TestVerifiedServiceCapacityHandoff$'
