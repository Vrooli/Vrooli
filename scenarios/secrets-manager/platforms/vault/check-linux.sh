#!/bin/sh
# Uses only local image assets, invented credentials and volatile container state.
set -eu
bundle=$(cd "${1:?supply a Linux stage directory}" && pwd)
test -x "$bundle/secrets-manager-api"
test -f "$bundle/ui/index.html"
fixture=$(docker run -d --rm --pull never --network none --read-only --user 70:70 --cap-drop ALL \
  --security-opt no-new-privileges --tmpfs /state:rw,uid=70,gid=70,mode=0700 --tmpfs /tmp:rw,nosuid,noexec \
  -i -v "$bundle/secrets-manager-api:/app/api:ro" -v "$bundle/ui:/app/ui:ro" \
  -e HOME=/state -e APP_DATA_DIR=/state -e SECRETS_MANAGER_VAULT_ACCOUNT=70 -e SECRETS_MANAGER_AGENT_ACCOUNT=65534 \
  -e SECRETS_MANAGER_VAULT_UI=/app/ui -e API_PORT=19091 --entrypoint /bin/sh postgres:16-alpine -c 'exec sleep 180')
cleanup() {
  docker stop --time 1 "$fixture" >/dev/null
}
trap cleanup EXIT
docker exec -i "$fixture" /bin/sh -es <<'GUEST'
set -eo pipefail
url=http://127.0.0.1:19091
api=$url/api/v1
phrase='an invented passphrase'
printf '%s\n' "$phrase" | /app/api vault-init
test "$(stat -c '%a:%u' /state/custody.json)" = '600:70'
start_service(){
 /app/api vault-serve &
 service=$!
 trap 'kill "$service" 2>/dev/null || true' EXIT
 sleep 1
 wget -qO- "$url/health" | grep -q '"readiness":true'
}
stop_service(){
 kill "$service"
 wait "$service" || true
 trap - EXIT
}
unlock(){
 token=$(wget -qO- --header 'Content-Type: application/json' --post-data "{\"passphrase\":\"$phrase\"}" "$api/vaults/personal/unlock" | sed -n 's/.*"owner_token":"\([^"]*\)".*/\1/p')
 test -n "$token"
}
get(){
 wget -qO- --header "Authorization: Bearer $token" "$api/$1"
}
post(){
 wget -qO- --header "Authorization: Bearer $token" --header 'Content-Type: application/json' --post-data "$2" "$api/$1"
}
start_service
wget -qO- "$url/" > /tmp/page
grep -q private-vault /tmp/page
wget -qO- "$api/vaults/personal/status" | grep -q '"status":"locked"'
unlock
post vaults/personal/items '{"name":"Invented","type":"login","fields":{"password":"fabricated-value"}}' >/dev/null
get vaults/personal/items | grep -q Invented
post vaults/personal/lock '{}' >/dev/null
get vaults/personal/status | grep -q '"status":"locked"'
unlock
stop_service
start_service
get vaults/personal/status | grep -q '"status":"locked"'
unlock
get vaults/personal/items | grep -q Invented
stop_service
echo 'Service UID 70 verified health, UI, unlock, item persistence, lock and restart.'
GUEST

# Verify that a real second Unix identity lacks access. Check permissions
# against paths the owner confirmed exist. Do not read or print their contents.
database=$(docker exec "$fixture" find /state -name secrets-manager.sqlite -type f)
test -n "$database"
docker exec "$fixture" sh -ec 'test -r /state/custody.json && test -w "$1" && test -s "$1"' sh "$database"
docker exec -d "$fixture" /app/api vault-serve
docker exec -i "$fixture" sh -es <<'OWNER'
set -eo pipefail
api=http://127.0.0.1:19091/api/v1
sleep 1
token=$(wget -qO- --header 'Content-Type: application/json' --post-data '{"passphrase":"an invented passphrase"}' "$api/vaults/personal/unlock" | sed -n 's/.*"owner_token":"\([^"]*\)".*/\1/p')
test -n "$token"
wget -qO- --header "Authorization: Bearer $token" "$api/vaults/personal/items" | grep -q Invented
OWNER

docker exec -i --user 65534:65534 "$fixture" sh -es -- "$database" <<'WORKER'
set -eo pipefail
test "$(id -u)" = 65534
test ! -x /state
for path in /state /state/custody.json "$1"; do
  test ! -r "$path"
  test ! -w "$path"
  echo "UID 65534 denied read and write permissions on $path"
done
api=http://127.0.0.1:19091/api/v1
wget -qO- "$api/vaults/personal/status" | grep -q '"status":"locked"'
if wget -S -O /dev/null "$api/vaults/personal/items" 2>/tmp/worker-check; then
  echo "Unexpected anonymous inventory access" >&2
  exit 1
fi
grep -Eq '401 Unauthorized|403 Forbidden' /tmp/worker-check
echo 'UID 65534 sees a locked vault and cannot list items during an active owner session.'
WORKER
