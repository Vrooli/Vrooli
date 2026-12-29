package policygate

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	repoconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo/repo_v1connect"
)

func TestOnlyWebsitesAreKeptOut(t *testing.T) {
	name, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	const api = "127.0.0.1:18710"
	type headers map[string]string
	for caller, test := range map[string]struct {
		host    string
		headers headers
		passes  bool
	}{
		"a program here":                     {api, nil, true},
		"the page here":                      {api, headers{"X-Forwarded-For": "127.0.0.1", "X-Forwarded-Host": "localhost:21400", "Origin": "http://localhost:21400"}, true},
		"another app's page here":            {api, headers{"Origin": "http://localhost:24965"}, true},
		"the TV":                             {api, headers{"X-Forwarded-For": "192.168.1.20", "X-Forwarded-Host": "192.168.1.2:21400", "Origin": "http://192.168.1.2:21400"}, true},
		"the TV inside Portal":               {api, headers{"X-Forwarded-For": "192.168.1.20", "X-Forwarded-Host": "192.168.1.2:24965"}, true},
		"a phone by its public address here": {api, headers{"X-Forwarded-Host": "[2001:db8::2]:21400", "Origin": "http://[2001:db8::2]:21400"}, true},
		"a phone by this computer's name":    {api, headers{"X-Forwarded-Host": name + ":21400", "Origin": "http://" + name + ":21400"}, true},
		"a phone by its name in the network": {api, headers{"X-Forwarded-Host": name + ".local:21400"}, true},
		"a device that asks the API itself":  {"192.168.1.2:18710", nil, true},
		"the owner in the tunnel":            {api, headers{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Host": "git.example.com", "Cf-Access-Jwt-Assertion": "x"}, true},
		"the tunnel with its page's origin":  {api, headers{"X-Forwarded-Host": "git.example.com", "Origin": "https://git.example.com"}, true},
		"the tunnel straight to the API":     {"git.example.com", nil, true},
		"a guest in the tunnel":              {api, headers{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Host": "portal.example.com", "Cf-Access-Jwt-Assertion": "guest"}, true},

		"a website's name that points here":      {"evil.example:18710", headers{"Origin": "http://evil.example:18710"}, false},
		"such a name without an origin":          {"evil.example:18710", nil, false},
		"such a name through a page server":      {api, headers{"X-Forwarded-For": "127.0.0.1", "X-Forwarded-Host": "evil.example:21400"}, false},
		"such a name on the TV":                  {api, headers{"X-Forwarded-For": "192.168.1.20", "X-Forwarded-Host": "evil.example:21400"}, false},
		"one that claims to be the tunnel":       {"evil.example:18710", headers{"X-Forwarded-Host": "git.example.com", "X-Forwarded-For": "203.0.113.9", "Cf-Access-Jwt-Assertion": "x"}, false},
		"one made to look like this computer":    {api, headers{"X-Forwarded-Host": name + ".evil.example:21400"}, false},
		"one made to look like an address":       {api, headers{"X-Forwarded-Host": "192.168.1.2.evil.example:21400"}, false},
		"a website's page":                       {api, headers{"Origin": "https://evil.example"}, false},
		"the page of a website without a name":   {api, headers{"Origin": "http://203.0.113.9"}, false},
		"a page that hides whose it is":          {api, headers{"Origin": "null"}, false},
		"a website in the tunnel user's browser": {api, headers{"X-Forwarded-Host": "git.example.com", "Origin": "https://evil.example"}, false},
	} {
		t.Run(caller, func(t *testing.T) {
			for _, call := range []string{repoconnect.RepoServiceDeletePathProcedure, repoconnect.RepoServiceGetRepoStatusProcedure, "/api/v1/agent/run", "/health"} {
				r := httptest.NewRequest(http.MethodPost, call, nil)
				r.Host = test.host
				for header, value := range test.headers {
					r.Header.Set(header, value)
				}
				reached, w := false, httptest.NewRecorder()
				KeepWebsitesOut(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })).ServeHTTP(w, r)
				if want := test.passes || call == "/health"; reached != want || !want && w.Code != http.StatusForbidden {
					t.Errorf("%s: reached %v, %d", call, reached, w.Code)
				}
			}
		})
	}
}
