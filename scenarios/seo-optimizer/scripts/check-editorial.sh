#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
export EDITORIAL_FIXTURES=$(mktemp -d)
trap 'if [[ -n "${container:-}" ]]; then docker stop -t 1 "$container" >/dev/null; fi; rm -rf "$EDITORIAL_FIXTURES"' EXIT
for owner in channel-manager content-desk; do
 (cd "$root/$owner/api" && go build -o "$EDITORIAL_FIXTURES/$owner" .)
done
pw=$(openssl rand -hex 16)
container=$(docker run --rm -d --env POSTGRES_PASSWORD="$pw" -p 127.0.0.1::5432 postgres:16-alpine)
port=$(docker port "$container" 5432/tcp|cut -d: -f2)
for i in $(seq 1 40); do
 if docker exec "$container" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break;fi
 sleep 0.35
done
docker exec "$container" psql -U postgres -c "CREATE ROLE workspace_client LOGIN PASSWORD '$pw'"
export SEO_TEST_ADMIN_DSN="host=127.0.0.1 port=$port user=postgres password=$pw dbname=postgres sslmode=disable"
export SEO_TEST_CLIENT_DSN="host=127.0.0.1 port=$port user=workspace_client password=$pw dbname=postgres sslmode=disable"
cd "$root/personal-planner/api"
# Reuse Planner's disposable owner, temporary keys and production runtime.
cat >"$EDITORIAL_FIXTURES/fixture.go" <<'GO'
package main
import("os";"os/exec";"testing")
func TestSEOEditorialOwner(t *testing.T){
 server,key,_:=ownedRuntime(t,"editorial-owner",nil,runtimeOptions{})
 cmd:=exec.CommandContext(t.Context(),"go","test","-count=1","-tags","editorial_e2e","-run","^TestPrivateEditorial$","-v",".")
 cmd.Dir="../../seo-optimizer/api"
 cmd.Env=append(os.Environ(),"SEO_TEST_PLANNER="+server.URL,"SEO_TEST_PLANNER_TOKEN="+appToken(t,key,"seo-optimizer"))
 cmd.Stdout=os.Stdout
 cmd.Stderr=os.Stderr
 if err:=cmd.Run();err!=nil{t.Fatal(err)}
}
GO
printf '{"Replace":{"%s/seo_owner_test.go":"%s/fixture.go"}}\n' "$PWD" "$EDITORIAL_FIXTURES" >"$EDITORIAL_FIXTURES/overlay.json"
go test -count=1 -overlay="$EDITORIAL_FIXTURES/overlay.json" -run '^TestSEOEditorialOwner$' -v .
