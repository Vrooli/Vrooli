package ownership

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/platform-go/nodestate"
)

const read, write = "compute-manager:read", "compute-manager:write"

func person(source identity.AuthSource, scope string, bound bool) context.Context {
	p := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "alice", Source: source, Scopes: []string{scope}, Realm: "shared"}
	if bound {
		p.ProviderSubject, p.CanonicalSubject = "provider-id", "alice"
	}
	return identity.WithPrincipal(context.Background(), p)
}

// signedIn is what a sign-in at scenario-authenticator carries: no grants.
func signedIn(role, method string) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "owner",
		Source: identity.SourceScenarioAuthenticator, Roles: []string{role}, AuthenticationMethods: []string{method}})
}

func agent(ctx context.Context, status string) context.Context {
	return provenance.NewContext(ctx, provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: status, RunID: "run-1", Subject: "rigel"})
}

func from(ctx context.Context, at place) context.Context {
	return context.WithValue(ctx, placeKey{}, at)
}

func TestWhoMayLookAndChange(t *testing.T) {
	desktop := person(identity.SourcePersonalLocal, "", false)
	for _, tc := range []struct {
		name string
		ctx  context.Context
		// looks is whose things they see: "all", one account, or nobody.
		looks   string
		changes bool
	}{
		{"the person at this computer", desktop, "all", true},
		{"nobody signed in, here", from(context.Background(), thisComputer), "all", false},
		{"nobody signed in, at home", from(context.Background(), atHomeOnly), "all", false},
		{"nobody signed in, elsewhere", context.Background(), "", false},
		{"the owner signed in, from anywhere", signedIn("owner", "pwd"), "all", true},
		{"the owner's role without a password", signedIn("owner", ""), "", false},
		{"another account signed in", signedIn("user", "pwd"), "", false},
		{"native read", person(identity.SourceScenarioAuthenticator, read, false), "alice", false},
		{"native write", person(identity.SourceScenarioAuthenticator, write, false), "", false},
		{"another app's scope", person(identity.SourceScenarioAuthenticator, "system-monitor:read", false), "", false},
		{"no scope", person(identity.SourceScenarioAuthenticator, "", false), "", false},
		{"bound account", person(identity.SourceConsumerAccessToken, read, true), "alice", false},
		{"unbound account", person(identity.SourceConsumerAccessToken, read, false), "", false},
		{"synthetic, elsewhere", person(identity.SourceUIFailOpen, "*", false), "", false},
		{"synthetic, at home", from(person(identity.SourceUIFailOpen, "*", false), atHomeOnly), "all", false},
		{"unknown source", person(identity.SourceUnknown, "*", true), "", false},
		{"a verified agent", agent(context.Background(), provenance.VerificationVerified), "all", true},
		{"a verified agent with a person's session", agent(desktop, provenance.VerificationVerified), "all", true},
		{"an unverified agent with a person's session", agent(desktop, provenance.VerificationInvalid), "", false},
		{"an unverified agent, at home", from(agent(desktop, provenance.VerificationInvalid), atHomeOnly), "all", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			looker, err := Looker(tc.ctx)
			switch got := looker.Owner; {
			case tc.looks == "" && connect.CodeOf(err) != connect.CodePermissionDenied && connect.CodeOf(err) != connect.CodeUnauthenticated:
				t.Errorf("may look as %+v", looker)
			case tc.looks != "" && err != nil:
				t.Errorf("may not look: %v", err)
			case tc.looks == "all" && !looker.Everything, tc.looks == "alice" && (looker.Everything || got != "alice"):
				t.Errorf("looks as %+v", looker)
			}
			changer, err := Changer(tc.ctx, http.Header{})
			if (err == nil) != tc.changes || err == nil && changer.Owner == "" {
				t.Errorf("changes as %+v, %v", changer, err)
			}
			if err == nil && (changer.Agent != nil) != provenance.FromContext(tc.ctx).IsAgent() {
				t.Errorf("an agent and a person are told apart wrongly: %+v", changer)
			}
			if _, err := Owner(tc.ctx, http.Header{}); (err == nil) != (tc.changes && !provenance.FromContext(tc.ctx).IsAgent()) {
				t.Errorf("the owner's own changes: %v", err)
			}
		})
	}
	if _, err := Changer(desktop, http.Header{"X-Agent-Identity-Token": {"unread"}}); err == nil {
		t.Error("an agent's token was taken for the person")
	}
}

// A device at home looks as the person at this computer does. It changes nothing,
// and other apps are not asked for it.
func TestWhereACallerMayLookAndChangeFrom(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	for name, tc := range map[string]struct {
		remote, host string
		header       map[string]string
		looks, here  bool
	}{
		"this browser":              {"127.0.0.1:5", "localhost:3000", nil, true, true},
		"through this app's pages":  {"127.0.0.1:5", "127.0.0.1:9", map[string]string{"X-Forwarded-Host": "localhost:3000", "X-Forwarded-For": "::1"}, true, true},
		"a phone at home":           {"127.0.0.1:5", "127.0.0.1:9", map[string]string{"X-Forwarded-Host": "192.168.1.2:3000", "X-Forwarded-For": "192.168.1.9", "Origin": "http://192.168.1.2:3000"}, true, false},
		"a phone at the API's port": {"192.168.1.9:5", "192.168.1.2:9", map[string]string{"Origin": "http://192.168.1.2:9"}, true, false},

		"a device that says it is this one": {"192.168.1.4:5", "localhost:3000", nil, false, false},
		"a caller whose address is gone":    {"127.0.0.1:5", "127.0.0.1:9", map[string]string{"X-Forwarded-Host": "192.168.1.2:3000", "X-Forwarded-For": "unknown"}, false, false},
		"an address outside":                {"203.0.113.9:5", "192.168.1.2:9", nil, false, false},
		"a tunnel":                          {"127.0.0.1:5", "compute.example.com", nil, false, false},
		"a tunnel through a page":           {"127.0.0.1:5", "127.0.0.1:9", map[string]string{"X-Forwarded-Host": "compute.example.com", "X-Forwarded-For": "203.0.113.4"}, false, false},
		"a tunnel hiding its name":          {"127.0.0.1:5", "localhost", map[string]string{"Cf-Connecting-Ip": "203.0.113.9"}, false, false},
		"a tunnel's visitor at home":        {"127.0.0.1:5", "127.0.0.1:9", map[string]string{"X-Forwarded-Host": "192.168.1.2:3000", "X-Forwarded-For": "192.168.1.9", "Cf-Ray": "8f0"}, false, false},
		"a proxy with a far hop":            {"127.0.0.1:5", "localhost", map[string]string{"X-Forwarded-For": "127.0.0.1, 203.0.113.9"}, false, false},
		"a rebound name":                    {"127.0.0.1:5", "evil.example", map[string]string{"X-Forwarded-Host": "localhost"}, false, false},
		"a rebound name at home":            {"127.0.0.1:5", "127.0.0.1:9", map[string]string{"X-Forwarded-Host": "evil.example", "X-Forwarded-For": "192.168.1.9"}, false, false},
		"carried here by Bridge":            {"127.0.0.1:5", "127.0.0.1:9", map[string]string{nodestate.CarriedHeader: "1"}, false, false},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr, r.Host = tc.remote, tc.host
		for k, v := range tc.header {
			r.Header.Set(k, v)
		}
		looks := false
		AtHome(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { looks = placeOf(r.Context()) != elsewhere })).ServeHTTP(nil, r)
		if looks != tc.looks {
			t.Errorf("%s: looks %v", name, looks)
		}
		if (ChangesHere(r) == nil) != tc.here || (LooksHere(r) == nil) != tc.here {
			t.Errorf("%s: as the person here: %v, %v", name, ChangesHere(r), LooksHere(r))
		}
	}
}

// The packaged app shows its pages from an address of its own and sends its
// proof in a header. A page of somebody else can only use what the browser adds.
func TestOnlyOurPagesUseWhatTheBrowserAdds(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	for name, c := range map[string]struct {
		header map[string]string
		passes bool
	}{
		"no page at all":                       {nil, true},
		"our page":                             {map[string]string{"Origin": "http://example.com"}, true},
		"another page":                         {map[string]string{"Origin": "https://attacker.example"}, false},
		"another page, with the cookie":        {map[string]string{"Origin": "https://attacker.example", "Cookie": "vrooli_access_token=x"}, false},
		"a page without a name":                {map[string]string{"Origin": "null"}, false},
		"the packaged app, with its own proof": {map[string]string{"Origin": "http://127.0.0.1:4000", "X-Vrooli-Local-Session": "x"}, true},
	} {
		passed := false
		r := httptest.NewRequest(http.MethodPost, "/x.Tasks/List", nil)
		r.Header.Set("Content-Type", "application/json")
		for k, v := range c.header {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		OurPages(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { passed = true })).ServeHTTP(w, r)
		if passed != c.passes || !passed && w.Code != http.StatusForbidden {
			t.Errorf("%s: passed %v, %d", name, passed, w.Code)
		}
	}
}
