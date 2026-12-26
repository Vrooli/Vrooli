#!/bin/bash
# Run only from an administrator-controlled copy of the reviewed package.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
die(){ printf '%s\n' "$*" >&2; exit 1; }
[[ ${1:-} == --install && $# == 3 ]] || die "Usage: install-unix.sh --install AGENT_UID PORT"
agent=$2
port=$3
[[ $agent =~ ^[1-9][0-9]*$ && $port =~ ^[1-9][0-9]{3,4}$ ]] || die 'Supply the numeric agent UID and port.'
(( port >= 1024 && port <= 65535 )) || die 'Choose an unprivileged TCP port.'
[[ $(id -u "$agent") == "$agent" ]] || die 'Agent account must exist.'
[[ $EUID == 0 ]] || die 'An administrator must approve account creation.'
cd "$(dirname "$0")"
[[ -f secrets-manager-api && -f ui/index.html ]] || die 'Missing reviewed binary or UI.'
[[ -z $(find . -type l -print) ]] || die 'Package cannot contain symbolic links.'
os=$(uname -s)
case "$os" in
 Linux)
  name=vrooli-vault
  dir=/var/lib/vrooli-vault
  root=/usr/local/libexec/vrooli-vault
  launch=/etc/systemd/system/vrooli-vault.service
  command -v systemd-sysusers >/dev/null
  command -v runuser >/dev/null
  [[ -d /run/systemd/system && ! -e /etc/vrooli/vault.env ]] || die 'Requires systemd and a fresh installation.'
  ;;
 Darwin)
  name=_vrooli_vault
  dir=/private/var/db/vrooli-vault
  root='/Library/Application Support/VrooliVault'
  launch=/Library/LaunchDaemons/com.vrooli.vault.plist
  ;;
 *) die 'Supported hosts are Linux with systemd and macOS.' ;;
esac
[[ ! -e $dir && ! -e $root && ! -e $launch ]] || die 'Existing installation detected. Preserve the original data directory.'
if id "$name" >/dev/null 2>&1; then die 'Refusing to adopt an existing account.'; fi
IFS= read -r -s -p 'New vault passphrase (12 to 72 UTF-8 bytes): ' phrase </dev/tty
printf '\n'
IFS= read -r -s -p 'Confirm passphrase: ' again </dev/tty
printf '\n'
[[ $phrase == "$again" ]] || die 'Passphrases differ.'
unset again
bytes=$(printf '%s' "$phrase" | wc -c)
((bytes >= 12 && bytes <= 72)) || die 'Passphrase length outside bounds.'
if [[ $os == Linux ]]; then
 systemd-sysusers "$PWD/vrooli-vault.sysusers"
 systemd-tmpfiles --create "$PWD/vrooli-vault.tmpfiles"
 service=(runuser -u "$name" --)
else
 next=$(dscl . -list /Users UniqueID | awk '{a[$2]=1}END{for(i=401;i<500;i++) if(!a[i]){print i;exit}}')
 [[ -n $next ]] || die 'No free service UID.'
 dscl . -create "/Users/$name"
 dscl . -create "/Users/$name" UniqueID "$next"
 dscl . -create "/Users/$name" PrimaryGroupID 1
 dscl . -create "/Users/$name" UserShell /usr/bin/false
 dscl . -create "/Users/$name" IsHidden 1
 dscl . -create "/Users/$name" NFSHomeDirectory "$dir"
 install -d -m 0700 -o "$name" "$dir"
 chmod -N "$dir"
 service=(sudo -u "$name" --)
fi
uid=$(id -u "$name")
[[ $uid != "$agent" ]] || die 'Accounts must be distinct.'
install -d -m 0755 "$root"
install -m 0755 secrets-manager-api "$root/secrets-manager-api"
cp -R ui "$root/ui"
chmod -R a+rX,go-w "$root/ui"
printf '%s\n' "$phrase" | "${service[@]}" env -i HOME="$dir" APP_DATA_DIR="$dir" SECRETS_MANAGER_VAULT_ACCOUNT="$uid" SECRETS_MANAGER_AGENT_ACCOUNT="$agent" "$root/secrets-manager-api" vault-init
unset phrase
if [[ $os == Linux ]]; then
 if [[ ! -d /etc/vrooli ]]; then install -d -m 0755 /etc/vrooli; fi
 printf 'API_PORT=%s\nSECRETS_MANAGER_VAULT_ACCOUNT=%s\nSECRETS_MANAGER_AGENT_ACCOUNT=%s\n' "$port" "$uid" "$agent" >/etc/vrooli/vault.env
 install -m 0644 vrooli-vault.service "$launch"
 systemctl daemon-reload
 systemctl enable --now vrooli-vault.service
else
 sed -e "s/@UID@/$uid/g" -e "s/@AGENT@/$agent/g" -e "s/@PORT@/$port/g" com.vrooli.vault.plist >"$launch"
 chmod 0644 "$launch"
 plutil -lint "$launch"
 launchctl bootstrap system "$launch"
fi
printf 'Vault installed. Verify http://127.0.0.1:%s/health before opening http://127.0.0.1:%s/\n' "$port" "$port"
