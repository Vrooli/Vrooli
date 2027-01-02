package access

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAnAddressAsksWhenSetupAndOutsideBothSaySo(t *testing.T) {
	f := newWorld(t, wildcard(), application("open part", "shop.example.com/public", policy("bypass", everyone()))).finding(t)
	require.Equal(t, Asks, f.State, f.Detail)
	require.Equal(t, "all", f.Setup.Application.Name)
	require.False(t, f.Setup.Application.Own)
}

// The outside answers as if everything were fine, so that only the setup can
// give the fault away.
func TestTheSetupAloneGivesADoorAway(t *testing.T) {
	overridden := wildcard()
	overridden["destinations"] = []object{{"type": "public", "uri": "*.example.com",
		"overrides": []object{{"behavior": "public", "path_pattern": "/api/*"}}}}
	inDestinations := object{"id": "d", "name": "several", "type": "self_hosted", "domain": "other.example.com",
		"destinations": []object{{"type": "public", "uri": "other.example.com"}, {"type": "public", "uri": "shop.example.com"}},
		"policies":     []object{policy("bypass", everyone())}}
	inOldList := object{"id": "o", "name": "older", "type": "self_hosted", "domain": "other.example.com",
		"self_hosted_domains": []string{"other.example.com", "shop.example.com"},
		"policies":            []object{policy("bypass", everyone())}}
	bookmark := application("link", "shop.example.com")
	bookmark["type"] = "bookmark"

	for name, tc := range map[string]struct {
		apps []object
		says string
	}{
		"a bypass for exactly this name":       {[]object{wildcard(), application("demo", "shop.example.com", policy("bypass", everyone()))}, "demo"},
		"a bypass with the name and a star":    {[]object{wildcard(), application("demo", "shop.example.com/*", policy("bypass", everyone()))}, "demo"},
		"a second policy that lets all past":   {[]object{application("demo", "shop.example.com", policy("allow", person()), policy("bypass", everyone()))}, "bypass rule"},
		"everyone who signs in":                {[]object{wildcard(), application("demo", "shop.example.com", policy("allow", everyone()))}, "whoever they are"},
		"everyone without an identity":         {[]object{wildcard(), application("demo", "shop.example.com", policy("non_identity", everyone()))}, "without signing in"},
		"a path of its own":                    {[]object{wildcard(), application("api", "shop.example.com/api", policy("bypass", everyone()))}, "/api"},
		"a neighbour of the public path":       {[]object{wildcard(), application("near", "shop.example.com/publications", policy("bypass", everyone()))}, "/publications"},
		"a public path widened by a star":      {[]object{wildcard(), application("near", "shop.example.com/public*", policy("bypass", everyone()))}, "/public*"},
		"a path made public by an override":    {[]object{overridden}, "/api/*"},
		"the name among several destinations":  {[]object{wildcard(), inDestinations}, "several"},
		"the name in the older list":           {[]object{wildcard(), inOldList}, "older"},
		"the wildcard gone":                    {nil, "No Access application"},
		"a wildcard for another depth":         {[]object{application("deep", "*.shop.example.com", policy("allow", person()))}, "No Access application"},
		"only a link in the launcher":          {[]object{bookmark}, "No Access application"},
		"the wildcard itself open":             {[]object{application("all", "*.example.com", policy("bypass", everyone()))}, "all"},
		"a closer wildcard that is open":       {[]object{wildcard(), application("s", "s*.example.com", policy("bypass", everyone()))}, "s*.example.com"},
		"a strong and a weak one for the name": {[]object{application("good", "shop.example.com", policy("allow", person())), application("bad", "shop.example.com/*", policy("bypass", everyone()))}, "bad"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWorld(t, tc.apps...).finding(t)
			require.Equal(t, Open, f.State, f.Detail)
			require.Contains(t, f.Detail, tc.says)
			require.False(t, f.Proven, "nobody saw a stranger get in")
		})
	}
}

func TestSetupsThatDoAsk(t *testing.T) {
	narrowed := policy("allow", everyone())
	narrowed["require"] = person()
	for name, apps := range map[string][]object{
		"a strict one of its own":          {wildcard(), application("own", "Shop.Example.com", policy("allow", person()))},
		"one that nobody may pass":         {application("shut", "shop.example.com")},
		"everyone, narrowed to a person":   {application("own", "shop.example.com", narrowed)},
		"service tokens beside people":     {application("own", "shop.example.com", policy("allow", person()), policy("non_identity", []object{{"service_token": object{"token_id": "x"}}}))},
		"everyone else is turned away":     {application("own", "shop.example.com", policy("allow", person()), policy("deny", everyone()))},
		"a strict path of its own":         {wildcard(), application("admin", "shop.example.com/admin", policy("allow", person()))},
		"a bypass for a neighbouring name": {wildcard(), application("demo", "shops.example.com", policy("bypass", everyone()))},
		"below the public path":            {wildcard(), application("p", "shop.example.com/public/icons", policy("bypass", everyone()))},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWorld(t, apps...).finding(t)
			require.Equal(t, Asks, f.State, f.Detail)
		})
	}
}

func TestAGroupIsLookedInto(t *testing.T) {
	ref := func(id string) []object { return []object{{"group": object{"id": id}}} }
	w := newWorld(t, application("own", "shop.example.com", policy("allow", ref("outer"))))
	w.cloudflare.groups = []object{{"id": "outer", "include": ref("inner")}, {"id": "inner", "include": everyone()}}
	require.Equal(t, Open, w.finding(t).State)

	w.cloudflare.groups = []object{{"id": "outer", "include": ref("inner")}, {"id": "inner", "include": person()}}
	require.Equal(t, Asks, w.finding(t).State)

	w.cloudflare.groups = []object{{"id": "outer", "include": ref("inner")}, {"id": "inner", "include": ref("outer")}}
	require.Equal(t, Asks, w.finding(t).State, "a circle ends")
}

// The real account is like this: its key may not read groups, and the wildcard
// names one.
func TestAnUnreadGroupLeavesNoDoubtAboutTheAsking(t *testing.T) {
	w := newWorld(t, familyOnly())
	w.cloudflare.fail["groups"] = http.StatusForbidden
	report := w.audit(t)
	require.Equal(t, Asks, report.Findings[0].State)
	require.Contains(t, report.Remark, "Access: Organizations, Identity Providers, and Groups")
	require.Contains(t, report.Findings[0].Setup.Application.Policies[0], "couldn't be read")

	w.cloudflare.fail["groups"] = http.StatusInternalServerError
	require.NotContains(t, w.audit(t).Remark, "permission")

	w.cloudflare.set(application("own", "shop.example.com", policy("bypass", family())))
	require.Equal(t, NotKnown, w.finding(t).State, "a bypass for a group nobody can read may be for everyone")
}

func family() []object   { return []object{{"group": object{"id": "g"}}} }
func familyOnly() object { return application("all", "*.example.com", policy("allow", family())) }

// Both signals together prove it, and at the path they agree on.
func TestOpenToEveryoneIsProvenBySetupAndStranger(t *testing.T) {
	bypass := policy("bypass", everyone())
	for name, tc := range map[string]struct {
		apps []object
		in   []string
	}{
		"a bypass for exactly this name": {[]object{wildcard(), application("demo", shop, bypass)}, []string{"/", "/health", testMadeUp}},
		"no application at all":          {nil, []string{"/"}},
		"only a path no rule expects":    {[]object{application("all", "*.example.com", bypass)}, []string{testMadeUp}},
		"a path of its own":              {[]object{wildcard(), application("api", shop+"/api", bypass)}, []string{"/api"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWorld(t, tc.apps...).letIn(tc.in...).finding(t)
			require.Equal(t, Open, f.State, f.Detail)
			require.True(t, f.Proven)
			require.Contains(t, f.Detail, tc.in[0]+": a stranger gets the app's own answer")
		})
	}
	f := newWorld(t, wildcard(), application("api", shop+"/api", bypass)).letIn("/").finding(t)
	require.False(t, f.Proven, "the open path the setup knows of isn't the one a stranger got in by")
}

func TestARuleForOneNetworkIsNotOpenToEveryone(t *testing.T) {
	here := []object{{"ip": object{"ip": "198.51.100.0/24"}}}
	narrowed := policy("bypass", everyone())
	narrowed["require"] = []object{{"geo": object{"country_code": "PT"}}}
	for name, p := range map[string]object{
		"a network": policy("bypass", here),
		"a list":    policy("bypass", []object{{"ip_list": object{"id": "home"}}}),
		"a country": narrowed,
		"a device":  policy("non_identity", []object{{"device_posture": object{"integration_uid": "d"}}}),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, wildcard(), application("demo", shop, p))
			require.Equal(t, OpenToSome, w.finding(t).State, "also when it doesn't let this computer in")
			f := w.letIn("/", "/health", testMadeUp).finding(t)
			require.Equal(t, OpenToSome, f.State, f.Detail)
			require.False(t, f.Proven)
			require.Contains(t, f.Detail, "not to everyone")
		})
	}
}

func TestGettingInWithoutAnExplanationIsToldAndNotProven(t *testing.T) {
	f := newWorld(t, wildcard()).letIn("/").finding(t)
	require.Equal(t, OpenToSome, f.State)
	require.False(t, f.Proven)
	require.Contains(t, f.Detail, "doesn't explain why")

	w := newWorld(t, wildcard()).letIn("/")
	w.connected = false
	f = w.finding(t)
	require.Equal(t, OpenToSome, f.State)
	require.False(t, f.Proven, "the policies couldn't be read")
}

func TestAnAppsOwnRefusalCountsAsReached(t *testing.T) {
	f := newWorld(t).letIn(testMadeUp).finding(t)
	require.True(t, f.Proven)
	require.Contains(t, f.Detail, "HTTP 404")
}

// The setup is open in every case, so that only the missing proof keeps the
// finding from being acted on.
func TestWithoutEveryMarkOfAStrangerNothingIsProven(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*world)
		says   string
	}{
		"the resolver is out of reach":        {func(w *world) { w.dns.down = true }, "resolver"},
		"the name leads into a home network":  {func(w *world) { w.dns.address = "192.168.1.5" }, "private network"},
		"and into one laid over the internet": {func(w *world) { w.dns.address = "100.101.1.5" }, "private network"},
		"and to a public address at home":     {func(w *world) { w.dns.address = "2001:db8:1::5" }, "own network"},
		"a WARP client stands in between":     {func(w *world) { w.edge.trace = "warp=on\ngateway=off\n" }, "warp=on"},
		"a Gateway stands in between":         {func(w *world) { w.edge.trace = "warp=off\ngateway=on\n" }, "gateway=on"},
		"the trace says nothing":              {func(w *world) { w.edge.trace = "" }, "not told"},
		"the answer isn't Cloudflare's":       {func(w *world) { w.edge.noRay = true }, "didn't come through Cloudflare"},
		"the network is gone":                 {func(w *world) { w.edge.down = true }, "unreachable"},
		"the app here is down":                {func(w *world) { w.app.down = true }, "may be stopped"},
		"Cloudflare answers 530":              {func(w *world) { w.everywhere(cloudflares(530, "error code: 1033")) }, "in the app's place"},
		"Cloudflare limits the rate":          {func(w *world) { w.everywhere(cloudflares(429, "slow down")) }, "in the app's place"},
		"Cloudflare blocks with its page":     {func(w *world) { w.everywhere(cloudflares(403, "error code: 1020")) }, "in the app's place"},
		"the tunnel doesn't know the name":    {func(w *world) { w.everywhere(shows(404, "")) }, "isn't the app's own answer"},
		"somebody else's page":                {func(w *world) { w.everywhere(shows(200, "this domain is for sale today")) }, "isn't the app's own answer"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, wildcard(), application("demo", shop, policy("bypass", everyone()))).letIn("/", "/health", testMadeUp)
			require.True(t, w.finding(t).Proven)
			tc.change(w)
			f := w.finding(t)
			require.False(t, f.Proven)
			require.Equal(t, Open, f.State, "the setup is still told")
			require.Contains(t, f.Detail, tc.says)
		})
	}
}

func (w *world) everywhere(p *page) {
	for _, path := range []string{"/", "/health", testMadeUp} {
		w.edge.answers[shop+path] = p
	}
}

func TestAnEmptyRefusalRecognizesNobody(t *testing.T) {
	require.False(t, sameAnswer(answer{status: 404}, answer{status: 404}))
	require.True(t, sameAnswer(answer{status: 204}, answer{status: 204}))
}

func TestTheStrangerGoesWhereThePublicResolverSaysWithNothingOnIt(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.invalid:1")
	w := newWorld(t, wildcard()).letIn("/")
	w.finding(t)
	require.Contains(t, w.dns.asked, "1.1.1.1")
	require.NotEmpty(t, w.edge.dialed)
	for _, address := range w.edge.dialed {
		require.Equal(t, "198.51.100.7:443", address)
	}
	for _, r := range w.edge.asked {
		require.Equal(t, http.MethodGet, r.Method)
		for name := range r.Header {
			require.Contains(t, []string{"Accept", "Accept-Encoding", "Cache-Control", "User-Agent"}, name)
		}
	}

	req, err := http.NewRequest(http.MethodGet, "https://"+shop+"/", nil)
	require.NoError(t, err)
	client := plainClient(time.Second, w.edge.dial, nil)
	require.Nil(t, client.Jar)
	require.Nil(t, client.Transport.(*http.Transport).Proxy)
	require.ErrorIs(t, client.CheckRedirect(req, nil), http.ErrUseLastResponse)
}

func TestTwoVisitsShareNoClient(t *testing.T) {
	w := newWorld(t, wildcard())
	s := w.service().deps.Stranger
	a, b := s.arrive(context.Background(), shop), s.arrive(context.Background(), shop)
	require.NotSame(t, a.client, b.client)
	require.NotSame(t, a.client.Transport, b.client.Transport)
}

func TestASignInThatIsNotOursIsNoProofOfAnything(t *testing.T) {
	for name, where := range map[string]string{
		"another team's":               "https://theirs.cloudflareaccess.com/cdn-cgi/access/login/x",
		"one that only begins like it": "https://ours.cloudflareaccess.com.example.net/cdn-cgi/access/login/x",
		"ours, but without encryption": "http://ours.cloudflareaccess.com/cdn-cgi/access/login/x",
		"a login path on the app":      "https://shop.example.com/cdn-cgi/access/login/x",
		"another page of our own team": "https://ours.cloudflareaccess.com/elsewhere",
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, wildcard())
			w.edge.answers[shop+"/"] = to(where)
			require.Equal(t, NotKnown, w.finding(t).State)
		})
	}
}

func TestPoliciesAreSaidInPlainWordsInTheirOrder(t *testing.T) {
	first := policy("allow", append(person(), object{"group": object{"id": "g"}}))
	first["exclude"] = []object{{"geo": object{"country_code": "XX"}}}
	w := newWorld(t, application("own", shop, first, policy("bypass", []object{{"ip": object{"ip": "198.51.100.7/32"}}})))
	w.cloudflare.groups = []object{{"id": "g", "name": "Family", "include": []object{{"email_domain": object{"domain": "example.org"}}}}}
	require.Equal(t, []string{
		"No sign-in or access log: whoever comes from the network 198.51.100.7/32.",
		`Allowed after sign-in: a@example.com or the group "Family" (everyone with an address at example.org); except whoever comes from the country XX.`,
	}, w.finding(t).Setup.Application.Policies)
}

func TestWhatCannotBeEstablishedIsNotKnown(t *testing.T) {
	for name, change := range map[string]func(*world){
		"the network is down":           func(w *world) { w.edge.down = true },
		"the server is ill":             func(w *world) { w.edge.answers[shop+"/"] = shows(502, "bad gateway") },
		"a refusal without a sign-in":   func(w *world) { w.edge.answers[shop+"/"] = shows(403, "") },
		"Cloudflare isn't connected":    func(w *world) { w.connected = false; w.teamByHand = testTeam },
		"Cloudflare refuses the list":   func(w *world) { w.cloudflare.fail["apps"] = 403 },
		"Cloudflare doesn't answer":     func(w *world) { w.cloudflare.fail["apps"] = -1 },
		"our own team domain is hidden": func(w *world) { w.cloudflare.fail["organizations"] = 403 },
		"the policies are hidden":       func(w *world) { delete(w.cloudflare.apps[0], "policies"); w.cloudflare.fail["apps/id-all"] = 403 },
		"a kind nobody has heard of":    func(w *world) { w.cloudflare.apps[0]["type"] = "end_user" },
		"a decision nobody has heard of": func(w *world) {
			w.cloudflare.apps[0]["policies"] = []object{policy("perhaps", person())}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, wildcard())
			change(w)
			f := w.finding(t)
			require.Equal(t, NotKnown, f.State, f.Detail)
			require.NotEmpty(t, f.Detail)
			require.NotContains(t, f.Detail, "acct")
			require.NotContains(t, f.Detail, "token")
		})
	}
}

func TestTheTeamDomainSetByHandServesWhenCloudflareHidesIt(t *testing.T) {
	w := newWorld(t, wildcard())
	w.cloudflare.fail["organizations"] = 403
	w.teamByHand = "ours.cloudflareaccess.com"
	require.Equal(t, Asks, w.finding(t).State)
}

func TestPoliciesMissingFromTheListAreFetched(t *testing.T) {
	short := application("demo", "shop.example.com")
	delete(short, "policies")
	w := newWorld(t, wildcard(), short)
	w.cloudflare.single["id-demo"] = application("demo", "shop.example.com", policy("bypass", everyone()))
	require.Equal(t, Open, w.finding(t).State)
}

func TestOneSilentApplicationHidesOnlyItsOwnAddresses(t *testing.T) {
	silent := application("silent", "quiet.example.com")
	delete(silent, "policies")
	w := newWorld(t, wildcard(), silent)
	w.addresses = append(w.addresses, Address{Host: "quiet.example.com", Published: true, InManifest: true})
	require.Equal(t, Counts{Asks: 1, NotKnown: 1}, w.audit(t).Counts())
}

func TestEveryPageOfApplicationsCounts(t *testing.T) {
	apps := []object{wildcard()}
	for i := range 250 {
		apps = append(apps, application("other"+string(rune('a'+i%26))+time.Duration(i).String(), "elsewhere.example.net", policy("allow", person())))
	}
	apps = append(apps, application("demo", "shop.example.com", policy("bypass", everyone())))
	w := newWorld(t, apps...)
	require.Equal(t, Open, w.finding(t).State)

	w.cloudflare.serverLimit = 20
	require.Equal(t, Open, w.finding(t).State, "also when Cloudflare gives shorter pages than asked for")
}

// Which application wins between a path under the wildcard and one for the
// exact name isn't documented, so the outside decides.
func TestAPathUnderTheWildcardIsSettledFromOutside(t *testing.T) {
	w := newWorld(t,
		application("own", "shop.example.com", policy("allow", person())),
		application("hook", "*.example.com/hook/*", policy("bypass", everyone())))
	require.Equal(t, Asks, w.finding(t).State)
	require.Equal(t, OpenToSome, w.letIn("/hook/x").finding(t).State)
}

func TestThePublicPathIsAskedOnlyWhereItShouldBeOpen(t *testing.T) {
	w := newWorld(t, wildcard())
	require.Nil(t, w.finding(t).Public)
	w.addresses[0].PublicOpen = true
	f := w.finding(t)
	require.Equal(t, Asks, f.Public.State, "it asks although it should be open")
	require.Equal(t, Asks, f.State)
	w.letIn("/public/")
	f = w.finding(t)
	require.Equal(t, Open, f.Public.State)
	require.Equal(t, Asks, f.State, "an open /public is no fault")
}

func TestASwitchedOffRouteIsJudgedAndNotVisited(t *testing.T) {
	w := newWorld(t, wildcard(), application("demo", "shop.example.com", policy("bypass", everyone())))
	w.addresses[0].Published = false
	w.addresses = append(w.addresses,
		Address{Host: "a.example.com", Published: true, InManifest: true},
		Address{Host: "b.example.net", Target: "http://localhost:4001", Published: true})
	report := w.audit(t)
	require.Equal(t, Counts{Asks: 1, Open: 1, WouldBeOpen: 1}, report.Counts())
	require.Equal(t, "b.example.net", report.Findings[0].Address.Host, "what is open comes first")
	for _, r := range w.edge.asked {
		require.NotEqual(t, shop, r.Host)
	}
}

func TestAnAuditOnlyReadsTheAccount(t *testing.T) {
	w := newWorld(t, wildcard(), application("demo", shop, policy("bypass", everyone())))
	w.finding(t)
	require.NotEmpty(t, w.cloudflare.asked)
	for _, asked := range w.cloudflare.asked {
		require.Regexp(t, "^GET ", asked)
	}
}
