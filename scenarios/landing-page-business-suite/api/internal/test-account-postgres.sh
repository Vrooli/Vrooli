#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
tmp=$(mktemp -d)
container=
cleanup() {
  if [[ -n "$container" ]]; then docker rm -f "$container" >/dev/null; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
CGO_ENABLED=0 go test -c -o "$tmp/grants.test" ./nativegrants
CGO_ENABLED=0 go test -c -o "$tmp/mail.test" ./emaildelivery
container=$(docker run -d --rm --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine)
docker exec "$container" mkdir -p /fixture/{nativegrants,commerce,emaildelivery,administration}
docker cp "$tmp/grants.test" "$container:/fixture/nativegrants/"
docker cp "$tmp/mail.test" "$container:/fixture/emaildelivery/"
docker cp commerce/operations_schema.sql "$container:/fixture/commerce/"
docker cp administration/schema.sql "$container:/fixture/administration/"
docker exec "$container" sh -ec 'for i in $(seq 1 60); do if [ "$(cat /proc/1/comm)" = postgres ] && pg_isready -q; then exit 0; fi; sleep 1; done; exit 1'
docker exec -w /fixture/nativegrants -e HOSTED_APPROVAL_FIXTURE=1 "$container" ./grants.test -test.v -test.timeout=30s
docker exec -w /fixture/emaildelivery -e MAIL_DELIVERY_FIXTURE=1 "$container" ./mail.test -test.v -test.timeout=30s
