package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"api-library/cli/internal/testutil"
)

func TestRegistryBoundary(t *testing.T) {
	const fixture = `{"metadata":{"nextCursor":"org.example/server:2"},"servers":[
 {"server":{"name":"org.example/server","version":"2","description":"private-text","packages":[{"name":"private-package"}],"remotes":[{"url":"https://private.invalid"}]},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":true}}},
 {"server":{"name":"org.example/server","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}},
 {"server":{"name":"org.example/old","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":false}}},
 {"server":{"name":"org.example/archived","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"deleted"}}},
 {"server":{"name":"org.example/bad","version":".."},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}},
 {"server":{"name":"org.example/evil\u001b","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}}
 ]}`
	calls := 0
	transport := testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		q := req.URL.Query()
		if req.Method != "GET" || req.URL.Scheme+"://"+req.URL.Host+req.URL.Path != registryURL || q.Get("search") != "fire & water" || q.Get("limit") != "6" || q.Get("cursor") != "a+b" || q.Get("version") != "latest" || len(req.Header) > 0 {
			t.Fatal("unexpected registry request")
		}
		return testutil.JSON(200, fixture), nil
	})
	args := []string{"fire & water", "--limit", "6", "--cursor", "a+b"}
	var out bytes.Buffer
	if err := runRegistry(append(args, "--json"), &out, transport); err != nil {
		t.Fatal(err)
	}
	var page registryPage
	if strings.Contains(out.String(), "private") || json.Unmarshal(out.Bytes(), &page) != nil || len(page.Results) != 1 || page.Trust != "unreviewed" || page.Next != "org.example/server:2" {
		t.Fatal(out.String())
	}
	row := page.Results[0]
	if row.Record != registryURL+"/org.example%2Fserver/versions/2" || !row.Hosted || !row.Packaged {
		t.Fatal(row)
	}
	out.Reset()
	if err := runRegistry(args, &out, transport); err != nil || !strings.Contains(out.String(), "unreviewed") || !strings.Contains(out.String(), "--cursor org.example/server:2") {
		t.Fatal(err, out.String())
	}
	for _, bad := range [][]string{nil, {"test", "--limit", "0"}, {"test", "--cursor", "bad\nvalue"}, {strings.Repeat("q", 257)}} {
		if runRegistry(bad, &out, transport) == nil {
			t.Fatal("bad arguments accepted")
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}
func TestRegistryFailsClosed(t *testing.T) {
	for _, body := range []string{"redirect", "error", "rate", `{"servers":null}`, `{"servers":[{},{}]}`, strings.Repeat("x", maxPageBytes+1)} {
		calls := 0
		err := runRegistry([]string{"query", "--limit", "1"}, io.Discard, testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			status := 200
			switch body {
			case "redirect":
				status = 307
			case "rate":
				status = 429
			case "error":
				return nil, errors.New("private")
			}
			resp := testutil.JSON(status, body)
			resp.Header.Set("Location", "https://private.invalid")
			return resp, nil
		}))
		if err == nil || strings.Contains(err.Error(), "private") || calls != 1 {
			t.Fatal(err, calls)
		}
	}
}
