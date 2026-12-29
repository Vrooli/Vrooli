package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/platform-go/nodestate"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/handlers"
)

type stubAuthProvider struct {
	source    identity.AuthSource
	principal identity.Principal
}

func (p stubAuthProvider) Source() identity.AuthSource { return p.source }

func (p stubAuthProvider) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	proof := r.Header.Get("Authorization") == "Bearer fixture-token"
	if p.source == identity.SourceCloudflareAccess {
		proof = r.Header.Get("Cf-Access-Jwt-Assertion") != ""
	}
	if !proof {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.source)
	}
	principal := p.principal
	if principal.Source == "" {
		principal.Source = p.source
	}
	principal.Verified = true
	return principal, nil
}

func authPolicyForPrincipal(principal identity.Principal) *apiAuthPolicy {
	cfg := authn.Config{Providers: []authn.Provider{stubAuthProvider{source: identity.SourceScenarioAuthenticator, principal: principal}}}
	return &apiAuthPolicy{cfg: cfg, signIn: cfg}
}

func TestClassifyAPIAuthRoute(t *testing.T) {
	cases := []struct {
		method, path string
		public       bool
		effect       apiAuthEffect
	}{
		{http.MethodGet, "/health", true, ""},
		{http.MethodGet, "/api/v1/health", true, ""},
		{http.MethodPost, "/api/v1/auth/hosted/account", true, ""},
		{http.MethodGet, "/api/v1/owner/alerts", true, ""},
		{http.MethodOptions, "/api/v1/metrics/current", true, ""},
		{http.MethodGet, "/api/v1/metrics/current", false, authEffectRead},
		{http.MethodPost, "/api/v1/machines/abc/rename", false, authEffectWrite},
		{http.MethodPost, "/vrooli.compute_manager.v1.rental.RentalService/ReviewChange", false, authEffectRead},
		{http.MethodPost, "/vrooli.compute_manager.v1.rental.RentalService/ApplyChange", false, authEffectWrite},
		{http.MethodPost, "/vrooli.system_monitor.v1.tasks.TaskService/ListTasks", false, authEffectRead},
		{http.MethodPost, "/vrooli.system_monitor.v1.tasks.TaskService/PlanTask", false, authEffectDestructive},
		{http.MethodPost, "/api/v1/maintenance/metrics/retention/apply", false, authEffectDestructive},
		{http.MethodPost, "/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics", false, authEffectRead},
		{http.MethodPost, "/vrooli.system_monitor.v1.settings.SettingsService/UpdateSettings", false, authEffectWrite},
		{http.MethodPost, "/vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionApply", false, authEffectDestructive},
		{http.MethodPost, "/vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionPreview", false, authEffectRead},
		{http.MethodPost, "/vrooli.system_monitor.v1.capacity.CapacityService/SetCapacityPolicy", false, authEffectWrite},
		{http.MethodPost, "/vrooli.system_monitor.v1.scripts.ScriptsService/ExecuteScript", false, authEffectWrite},
		{http.MethodPost, "/vrooli.system_monitor.v1.alerts.AlertsService/ListAlerts", false, authEffectRead},
		{http.MethodGet, "/api/v1/alerts/alert-1/notification-outbox", false, authEffectRead},
		{http.MethodPost, "/vrooli.system_monitor.v1.unknown.Service/DoThing", false, authEffectWrite},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		got := classifyAPIAuthRoute(r)
		if got.public != tc.public || got.effect != tc.effect {
			t.Fatalf("%s %s = %+v, want public=%t effect=%q", tc.method, tc.path, got, tc.public, tc.effect)
		}
	}
}

func TestAPIAuthPolicyKeepsLocalDevelopmentOpen(t *testing.T) {
	policy := &apiAuthPolicy{production: false}
	next := policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("development read status = %d, want 200", rec.Code)
	}
}

func TestAPIAuthPolicyRequiresLocalDesktopSession(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "local-session")
	if err := os.WriteFile(tokenPath, []byte("fixture-session-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", tokenPath)
	policy := newAPIAuthPolicy(&config.Config{}, nil)
	handlerSawPrincipal := false
	next := policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := identity.PrincipalFromContext(r.Context()); ok {
			handlerSawPrincipal = true
		}
		w.WriteHeader(http.StatusOK)
	}))

	anonymous := httptest.NewRecorder()
	next.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous read status = %d, want 401", anonymous.Code)
	}

	authenticated := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil)
	authenticated.RemoteAddr = "127.0.0.1:43121"
	authenticated.Header.Set("X-Vrooli-Local-Session", "fixture-session-token")
	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, authenticated)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated read status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if !handlerSawPrincipal {
		t.Fatal("authorized handler did not receive a verified principal")
	}

	// The local desktop operator is the machine owner and may use write and
	// destructive operations without coarse capability scopes.
	mutation := httptest.NewRequest(http.MethodPost, "/vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionApply", nil)
	mutation.RemoteAddr = "127.0.0.1:43121"
	mutation.Header.Set("X-Vrooli-Local-Session", "fixture-session-token")
	mutation.Header.Set("Content-Type", "application/json")
	mutationRec := httptest.NewRecorder()
	next.ServeHTTP(mutationRec, mutation)
	if mutationRec.Code != http.StatusOK {
		t.Fatalf("local destructive mutation status = %d, want 200 (body %s)", mutationRec.Code, mutationRec.Body.String())
	}

	// Health probes stay public.
	health := httptest.NewRecorder()
	next.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", health.Code)
	}
}

func TestAPIAuthPolicyEnforcesManifestCapabilities(t *testing.T) {
	readOnly := authPolicyForPrincipal(identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Scopes: []string{systemMonitorRead},
	})
	next := readOnly.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	read := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil)
	read.Header.Set("Authorization", "Bearer fixture-token")
	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, read)
	if rec.Code != http.StatusOK {
		t.Fatalf("read-scoped principal read status = %d, want 200", rec.Code)
	}

	write := httptest.NewRequest(http.MethodPost, "/vrooli.system_monitor.v1.settings.SettingsService/UpdateSettings", nil)
	write.Header.Set("Authorization", "Bearer fixture-token")
	writeRec := httptest.NewRecorder()
	next.ServeHTTP(writeRec, write)
	if writeRec.Code != http.StatusForbidden {
		t.Fatalf("read-scoped principal write status = %d, want 403", writeRec.Code)
	}

	writer := authPolicyForPrincipal(identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Scopes: []string{systemMonitorRead, systemMonitorWrite},
	})
	writeNext := writer.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	write.Header.Set("Authorization", "Bearer fixture-token")
	writeRec = httptest.NewRecorder()
	writeNext.ServeHTTP(writeRec, write)
	if writeRec.Code != http.StatusOK {
		t.Fatalf("write-scoped principal write status = %d, want 200", writeRec.Code)
	}

	// Retention apply is destructive and refuses a write-only session.
	apply := httptest.NewRequest(http.MethodPost, "/vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionApply", nil)
	apply.Header.Set("Authorization", "Bearer fixture-token")
	applyRec := httptest.NewRecorder()
	writeNext.ServeHTTP(applyRec, apply)
	if applyRec.Code != http.StatusForbidden {
		t.Fatalf("write-only destructive status = %d, want 403", applyRec.Code)
	}

	destructive := authPolicyForPrincipal(identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Scopes: []string{systemMonitorDestructive},
	})
	destructiveNext := destructive.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	applyRec = httptest.NewRecorder()
	destructiveNext.ServeHTTP(applyRec, apply)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("destructive-scoped principal apply status = %d, want 200", applyRec.Code)
	}
}

func TestAPIAuthPolicyFailsClosedInProductionWithoutProviders(t *testing.T) {
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_MODE", "")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", "")
	policy := newAPIAuthPolicy(&config.Config{Server: config.ServerConfig{Environment: "production"}}, nil)
	next := policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("production no-auth read status = %d, want 503", rec.Code)
	}

	health := httptest.NewRecorder()
	next.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("production health probe status = %d, want 200", health.Code)
	}
}

func TestAPIAuthPolicyFailsClosedOnInvalidConfiguration(t *testing.T) {
	t.Setenv("VROOLI_AUTH_PROVIDERS", "not-a-provider")
	policy := newAPIAuthPolicy(&config.Config{}, nil)
	next := policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("invalid auth configuration status = %d, want 503", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Fatal("invalid auth configuration produced an empty error body")
	}
}

const computerCalls = "/vrooli.compute_manager.v1.computers.ComputersService/"

// at is a call made on this computer, with what change does to it.
func at(path string, change func(*http.Request)) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, nil)
	r.RemoteAddr, r.Host = "127.0.0.1:43121", "127.0.0.1:16914"
	if change != nil {
		change(r)
	}
	return r
}

func header(name, value string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set(name, value) }
}

// page is a browser that asks through this app's page server.
func page(address, origin string) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		r.Header.Set("X-Forwarded-Host", address)
		r.Header.Set("Origin", origin)
	}
}

func both(changes ...func(*http.Request)) func(*http.Request) {
	return func(r *http.Request) {
		for _, change := range changes {
			change(r)
		}
	}
}

func outside(r *http.Request) { r.Header.Set("X-Forwarded-For", "203.0.113.9") }

// Someone at this computer plans without signing in, however sign-in is set up.
// Whatever only looks as if it came from here could run any command.
func TestWithoutProofOnlyThisComputerIsThePerson(t *testing.T) {
	policies := map[string]*apiAuthPolicy{
		"no sign-in": {},
		"with one":   authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Scopes: []string{"system-monitor:*"}}),
	}
	for name, c := range map[string]struct {
		change func(*http.Request)
		want   int
	}{
		"a program here":                  {nil, 200},
		"our page":                        {page("localhost:24965", "http://localhost:24965"), 200},
		"our page inside another app":     {page("127.0.0.1:3000", "http://127.0.0.1:3000"), 200},
		"a connection from the network":   {func(r *http.Request) { r.RemoteAddr = "192.168.1.9:5000" }, 401},
		"a name pointed at this computer": {func(r *http.Request) { r.Host = "evil.example:16914" }, 401},
		"the same through the pages":      {page("evil.example:24965", "http://evil.example:24965"), 401},
		"this computer's network address": {page("192.168.1.2:24965", "http://192.168.1.2:24965"), 401},
		"the network, posing as our page": {both(page("localhost:24965", "http://localhost:24965"), header("X-Forwarded-For", "192.168.1.9")), 401},
		"a page of somebody else":         {page("localhost:24965", "https://evil.example"), 401},
		"another program's page here":     {page("localhost:24965", "http://localhost:9999"), 401},
		"a page that hides its name":      {page("localhost:24965", "null"), 401},
		"somebody else's page, directly":  {header("Origin", "https://evil.example"), 401},
		"a phone through the pages":       {header("X-Forwarded-For", "192.168.1.9"), 401},
		"a tunnel":                        {header("Cf-Connecting-Ip", "203.0.113.9"), 401},
		"a proxy we do not know":          {header("Forwarded", "for=127.0.0.1"), 401},
		"carried without proof":           {header(nodestate.CarriedHeader, "1"), 401},
	} {
		for _, path := range []string{
			taskService + "PlanTask", taskService + "UpdateTask", taskService + "StartTrial",
			taskService + "ListTasks", taskService + "GetTask", taskService + "FindPlaces",
			computerCalls + "ListComputers",
		} {
			for mode, policy := range policies {
				if code, _ := answer(policy, at(path, c.change)); code != c.want {
					t.Errorf("%s, %s, %s: %d, want %d", mode, name, path, code, c.want)
				}
			}
		}
		for _, path := range []string{capacityCalls + "QueueJob", capacityCalls + "QueueKindJob", capacityCalls + "ControlJob"} {
			if code, _ := answer(policies["no sign-in"], at(path, c.change)); code != c.want {
				t.Errorf("%s, %s: %d, want %d", name, path, code, c.want)
			}
			if code, _ := answer(policies["with one"], at(path, c.change)); code != 401 {
				t.Errorf("%s, %s where a sign-in is demanded: %d", name, path, code)
			}
		}
	}
}

// Proof counts from anywhere, and only for what it covers.
func TestWhoMayPlanAndQueue(t *testing.T) {
	forged := header("X-Agent-Identity-Token", "forged")
	signed := header("Authorization", "Bearer fixture-token")
	open := &apiAuthPolicy{}
	signedIn := authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Scopes: []string{"system-monitor:*"}})
	reader := authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "guest", Scopes: []string{"system-monitor:read"}})
	// Nobody has to sign in, and someone did.
	mayOwner := &apiAuthPolicy{signIn: authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Roles: []string{"owner"}, AuthenticationMethods: []string{"pwd"}}).cfg}
	mayTunnel := &apiAuthPolicy{signIn: authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceCloudflareAccess, Subject: "owner", CanonicalSubject: "owner", Scopes: []string{"system-monitor:*"}}).cfg}
	mayGuest := &apiAuthPolicy{signIn: authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "guest"}).cfg}
	agent := func(status string) func(*http.Request) {
		return func(r *http.Request) {
			*r = *r.WithContext(provenance.NewContext(r.Context(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: status, RunID: "run"}))
		}
	}
	for name, c := range map[string]struct {
		policy *apiAuthPolicy
		path   string
		change func(*http.Request)
		want   int
	}{
		"signed plan":                        {signedIn, taskService + "PlanTask", signed, 200},
		"signed plan from outside":           {signedIn, taskService + "PlanTask", both(signed, outside), 200},
		"the owner's phone plans":            {mayOwner, taskService + "PlanTask", both(signed, outside), 200},
		"the owner's phone queues":           {mayOwner, capacityCalls + "QueueJob", both(signed, outside), 200},
		"the owner's tunnel identity plans":  {mayTunnel, taskService + "PlanTask", both(page("vega.example.com", "https://vega.example.com"), outside, signed), 200},
		"a guest's phone plans":              {mayGuest, taskService + "PlanTask", both(signed, outside), 403},
		"a guest at this computer plans":     {mayGuest, taskService + "PlanTask", signed, 200},
		"plan with only read":                {reader, taskService + "PlanTask", signed, 403},
		"verified agent's plan":              {open, taskService + "PlanTask", agent(provenance.VerificationVerified), 200},
		"unproven agent's plan":              {open, taskService + "PlanTask", agent("unverified"), 401},
		"forged agent's plan":                {signedIn, taskService + "PlanTask", forged, 401},
		"forged agent with a person's proof": {signedIn, taskService + "PlanTask", both(signed, forged), 401},
		"Compute Manager parks":              {open, taskService + "RestTasks", nil, 200},
		"parking from outside":               {open, taskService + "RestTasks", outside, 403},
		"the owner's phone parks past it":    {mayOwner, taskService + "RestTasks", both(signed, outside), 403},
		"an unproven agent parks":            {open, taskService + "RestTasks", agent("unverified"), 401},
		"another site's page parks":          {open, taskService + "RestTasks", header("Origin", "https://elsewhere.example"), 403},
		"readings from outside":              {open, "/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics", outside, 200},
		"readings where a sign-in is needed": {signedIn, "/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics", outside, 401},
	} {
		if code, _ := answer(c.policy, at(c.path, c.change)); code != c.want {
			t.Errorf("%s: %d, want %d", name, code, c.want)
		}
	}
}

// fromPage is a device that asks through this app's page server.
func fromPage(caller, address string) func(*http.Request) {
	return both(page(address, "http://"+address), header("X-Forwarded-For", caller))
}

// directly is a device that asks the API's own port.
func directly(caller, address string) func(*http.Request) {
	return func(r *http.Request) {
		r.RemoteAddr, r.Host = caller, address
		r.Header.Set("Origin", "http://"+address)
	}
}

func without(name string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Del(name) }
}

// openAtHome are the changes a device at home may make without signing in. A
// new one stays out of this list until somebody decides about it.
var openAtHome = []string{
	"PUT /api/v1/investigations/scripts/{id}",
	"POST /api/v1/investigations/scripts/{id}/execute",
	"POST /api/v1/investigations/runs/prune",
	"POST /api/v1/machines/{id}/monitor-access",
	"POST /api/v1/machines/{id}/rename",
	"POST /api/v1/machines/{id}/permissions",
	"POST /api/v1/machines/{id}/forget",
	"POST /debug/pprof/symbol",
	"POST /vrooli.system_monitor.v1.alerts.AlertsService/AcknowledgeAlert",
	"POST /vrooli.system_monitor.v1.capacity.CapacityService/SetCapacityPolicy",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/AddInvestigationStep",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/ResetCooldown",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/StopAgent",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/TriggerInvestigation",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/UpdateCooldownPeriod",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/UpdateInvestigationFindings",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/UpdateInvestigationProgress",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/UpdateInvestigationStatus",
	"POST /vrooli.system_monitor.v1.investigations.InvestigationsService/UpdateTrigger",
	"POST /vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsCompactionApply",
	"POST /vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionApply",
	"POST /vrooli.system_monitor.v1.reports.ReportsService/GenerateReport",
	"POST /vrooli.system_monitor.v1.scripts.ScriptsService/ExecuteScript",
	"POST /vrooli.system_monitor.v1.scripts.ScriptsService/PruneRuns",
	"POST /vrooli.system_monitor.v1.scripts.ScriptsService/UpdateScript",
	"POST /vrooli.system_monitor.v1.settings.SettingsService/ResetSettings",
	"POST /vrooli.system_monitor.v1.settings.SettingsService/SetMaintenanceState",
	"POST /vrooli.system_monitor.v1.settings.SettingsService/UpdateSettings",
}

// Every change this app serves is either in that list or closed to a phone.
func TestAPhoneAtHomeChangesOnlyWhatIsDecided(t *testing.T) {
	phone := fromPage("192.168.1.9", "192.168.1.2:24965")
	seen := map[string]bool{}
	for _, call := range everyCall(t) {
		method, path, _ := strings.Cut(call, " ")
		r := at(strings.ReplaceAll(path, "{id}", "one"), phone)
		r.Method = method
		route := classifyAPIAuthRoute(r)
		if route.public || route.effect == authEffectRead {
			continue
		}
		seen[call] = true
		code, _ := answer(&apiAuthPolicy{}, r)
		if open := slices.Contains(openAtHome, call); open != (code == http.StatusOK) {
			t.Errorf("%s: %d, decided as open: %v", call, code, open)
		}
	}
	for _, call := range openAtHome {
		if !seen[call] {
			t.Errorf("%s is in the list and nobody serves it", call)
		}
	}
	for _, path := range []string{
		taskService + "ListTasks", taskService + "PlanTask", computerCalls + "ListComputers",
		"/vrooli.compute_manager.v1.rental.RentalService/ApplyChange",
	} {
		if code, _ := answer(&apiAuthPolicy{}, at(path, phone)); code != http.StatusUnauthorized {
			t.Errorf("%s from a phone at home: %d", path, code)
		}
	}
	if code, _ := answer(&apiAuthPolicy{}, at(taskService+"RestTasks", phone)); code != http.StatusForbidden {
		t.Errorf("a phone at home parks: %d", code)
	}
}

// A device at home is told from everything that only looks like one. Each row
// is tried on something private to read and on something that runs a command.
func TestWhoIsAtHome(t *testing.T) {
	name, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	name, _, _ = strings.Cut(name, ".")
	const phone, here = "192.168.1.9", "192.168.1.2:24965"
	for name, c := range map[string]struct {
		change    func(*http.Request)
		look, act int
	}{
		"a phone":                          {fromPage(phone, here), 200, 200},
		"a phone, by this computer's name": {fromPage(phone, name+":24965"), 200, 200},
		"a phone, by its .local name":      {fromPage(phone, strings.ToUpper(name)+".local:24965"), 200, 200},
		"a phone over IPv6":                {fromPage("fe80::1", "[fd00::2]:24965"), 200, 200},
		"this computer's network address":  {fromPage("127.0.0.1", here), 200, 200},
		"a phone at the API's port":        {directly("192.168.1.9:5000", "192.168.1.2:16914"), 200, 200},
		"a program of another device":      {both(directly("192.168.1.9:5000", "192.168.1.2:16914"), without("Origin")), 200, 401},
		"a page that is not named":         {both(fromPage(phone, here), without("Origin")), 200, 401},

		"a foreign name":                         {fromPage(phone, "evil.example:24965"), 401, 401},
		"a foreign name at the API's port":       {directly("192.168.1.9:5000", "evil.example:16914"), 401, 401},
		"a foreign name that starts like ours":   {fromPage(phone, name+".evil.example:24965"), 401, 401},
		"a foreign name shaped like a number":    {fromPage(phone, "192.168.1.2.evil.example:24965"), 401, 401},
		"a public number":                        {fromPage(phone, "203.0.113.2:24965"), 401, 401},
		"two names":                              {both(fromPage(phone, here), header("X-Forwarded-Host", here+", evil.example")), 401, 401},
		"a foreign page":                         {both(fromPage(phone, here), header("Origin", "https://evil.example")), 401, 401},
		"a foreign page at the API's port":       {both(directly("192.168.1.9:5000", "192.168.1.2:16914"), header("Origin", "https://evil.example")), 401, 401},
		"a page of another device at home":       {both(fromPage(phone, here), header("Origin", "http://192.168.1.7:24965")), 401, 401},
		"a page of another app here":             {both(fromPage(phone, here), header("Origin", "http://192.168.1.2:9999")), 401, 401},
		"a page that hides its name":             {both(fromPage(phone, here), header("Origin", "null")), 401, 401},
		"a public caller":                        {fromPage("203.0.113.9", here), 401, 401},
		"a public caller at the API's port":      {directly("203.0.113.9:5000", "192.168.1.2:16914"), 401, 401},
		"two callers in one header":              {fromPage("192.168.1.9, 203.0.113.9", here), 401, 401},
		"two callers at home":                    {fromPage("192.168.1.9, 192.168.1.8", here), 401, 401},
		"two callers in two headers":             {both(fromPage(phone, here), func(r *http.Request) { r.Header.Add("X-Forwarded-For", phone) }), 401, 401},
		"a caller nobody could name":             {fromPage("unknown", here), 401, 401},
		"a caller without the name it asked for": {both(fromPage(phone, here), without("X-Forwarded-Host")), 401, 401},
		"a tunnel":                               {both(fromPage(phone, here), header("Cf-Connecting-Ip", "203.0.113.9")), 401, 401},
		"a tunnel's visitor":                     {both(fromPage(phone, here), header("Cf-Ray", "8f0")), 401, 401},
		"a proxy we do not know":                 {both(fromPage(phone, here), header("Forwarded", "for=192.168.1.9")), 401, 401},
		"another proxy we do not know":           {both(fromPage(phone, here), header("Via", "1.1 proxy")), 401, 401},
		"a stranger who states a caller at home": {both(fromPage(phone, here), without("Origin"), func(r *http.Request) { r.RemoteAddr = "203.0.113.9:5000" }), 401, 401},
		"a device that claims to be here":        {both(directly("192.168.1.9:5000", "localhost:16914")), 401, 401},
		"carried from another computer":          {both(fromPage(phone, here), header(nodestate.CarriedHeader, "1")), 401, 401},
	} {
		logs := at("/api/v1/logs", c.change)
		logs.Method = http.MethodGet
		script := at("/api/v1/investigations/scripts/one/execute", c.change)
		typed := at("/vrooli.system_monitor.v1.scripts.ScriptsService/ExecuteScript", c.change)
		for r, want := range map[*http.Request]int{logs: c.look, script: c.act, typed: c.act} {
			if code, _ := answer(&apiAuthPolicy{}, r); code != want {
				t.Errorf("%s, %s: %d, want %d", name, r.URL.Path, code, want)
			}
		}
		if fromHome(logs) != (c.look == http.StatusOK) {
			t.Errorf("%s: at home %v", name, fromHome(logs))
		}
		// Whoever set up a sign-in gets it, at home too.
		demanded := authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "owner"})
		if code, _ := answer(demanded, script); code != http.StatusUnauthorized {
			t.Errorf("%s, where a sign-in is demanded: %d", name, code)
		}
	}
}

// The network reaches the API only where a device at home needs no sign-in.
func TestWhereTheAPIListens(t *testing.T) {
	for name, c := range map[string]struct {
		policy  *apiAuthPolicy
		network bool
	}{
		"no sign-in":            {&apiAuthPolicy{}, true},
		"with one":              {authPolicyForPrincipal(identity.Principal{}), false},
		"production":            {&apiAuthPolicy{production: true}, false},
		"a broken sign-in file": {&apiAuthPolicy{configErr: errors.New("broken")}, false},
	} {
		srv := newHTTPServer(&config.Config{Server: config.ServerConfig{APIPort: "0"}}, nil, c.policy.opensToHome())
		listener, err := net.Listen("tcp", srv.Addr)
		if err != nil {
			t.Fatal(err)
		}
		if network := !listener.Addr().(*net.TCPAddr).IP.IsLoopback(); network != c.network {
			t.Errorf("%s: listens on %v", name, listener.Addr())
		}
		_ = listener.Close()
	}
}

// The app behind this one sees every call come from this computer. Somebody
// elsewhere must not look like the person here because this app passed them on.
func TestNobodyElsewhereIsPassedOnAsThePersonHere(t *testing.T) {
	reached := 0
	behind := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	t.Cleanup(behind.Close)
	relay := handlers.NewAppRelay(authn.Config{}, func(context.Context, string) (string, error) { return behind.URL, nil }, seesAsThePersonHere)
	person := func(source identity.AuthSource, scope string) *apiAuthPolicy {
		return &apiAuthPolicy{signIn: authn.Config{
			Providers:     []authn.Provider{stubAuthProvider{source: source, principal: identity.Principal{Kind: identity.ActorHuman, Subject: "someone"}}},
			OwnerBindings: []authn.OwnerBinding{{Source: source, Subject: "someone", CanonicalSubject: "someone", Scopes: []string{scope}}},
		}}
	}
	guest := person(identity.SourceScenarioAuthenticator, "system-monitor:*")
	visitor := person(identity.SourceCloudflareAccess, systemMonitorRead)
	owner := person(identity.SourceCloudflareAccess, "system-monitor:*")
	signed := both(outside, header("Authorization", "Bearer fixture-token"))
	tunnel := both(outside, header("Cf-Access-Jwt-Assertion", "fixture"))
	const path = "/vrooli.compute_manager.v1.computers.ComputersService/ListComputers"
	for name, c := range map[string]struct {
		policy *apiAuthPolicy
		r      *http.Request
		want   bool
	}{
		"the person here":                   {&apiAuthPolicy{}, at(path, nil), true},
		"nobody, from the network":          {&apiAuthPolicy{}, at(path, outside), false},
		"a guest from the network":          {guest, at(path, signed), false},
		"a visitor of the tunnel":           {visitor, at(path, tunnel), false},
		"the owner through the tunnel":      {owner, at(path, tunnel), true},
		"a web page of somebody else, here": {&apiAuthPolicy{}, at(path, header("Origin", "https://example.org")), false},
	} {
		reached = 0
		c.policy.middleware(relay).ServeHTTP(httptest.NewRecorder(), c.r)
		if (reached == 1) != c.want {
			t.Errorf("%s: passed on %d times, want %t", name, reached, c.want)
		}
	}
}
