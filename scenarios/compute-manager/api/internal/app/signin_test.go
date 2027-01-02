package app

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/platform-go/nodestate"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
	"google.golang.org/protobuf/types/known/durationpb"
)

// authenticator publishes a key and signs what its sign-ins carry.
type authenticator struct {
	key  *rsa.PrivateKey
	jwks string
}

func newAuthenticator(t *testing.T) authenticator {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"k","kty":"RSA","alg":"RS256","n":%q,"e":"AQAB"}]}`, base64.RawURLEncoding.EncodeToString(key.N.Bytes()))
	}))
	t.Cleanup(server.Close)
	return authenticator{key, server.URL}
}

func (a authenticator) token(lifetime time.Duration, methods ...string) string {
	return a.tokenOf(map[string]any{"sub": "owner-account", "roles": []string{"owner"}, "amr": methods, "exp": time.Now().Add(lifetime).Unix()})
}

func (a authenticator) tokenOf(claims map[string]any) string {
	encode := func(v any) string {
		raw, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	all := map[string]any{"iss": "scenario-authenticator", "aud": "scenario-authenticator:default", "exp": time.Now().Add(time.Hour).Unix()}
	maps.Copy(all, claims)
	input := encode(map[string]string{"alg": "RS256", "kid": "k"}) + "." + encode(all)
	sum := sha256.Sum256([]byte(input))
	signature, _ := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, sum[:])
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// app is how one app of the installation reads the owner's sign-in.
func (a authenticator) app(audience string) authn.Config {
	return authn.Config{Providers: []authn.Provider{authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Audience: audience, JWKSURL: a.jwks})}}.WithOwnerSignIn("system-monitor")
}

// browser sends the session cookie it holds at that moment.
func browser(cookie *string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if *cookie != "" {
				req.Header().Set("Cookie", "vrooli_access_token="+*cookie)
			}
			return next(ctx, req)
		}
	}))
}

func TestOneSignInRentsFromBothAppsAndSurvivesExpiryMidReview(t *testing.T) {
	signIns := newAuthenticator(t)
	bridge := http.NewServeMux()
	bridge.Handle(onboardconnect.NewOnboardServiceHandler(bridgeKey{key: newPublicKey(t)}))
	app := run(t, bridge, signIns.app("").Providers[0])

	// System Monitor passes its Plan page's calls on with the same cookie.
	monitor := &authn.Relay{Auth: signIns.app("scenario-authenticator:system-monitor"),
		Resolve: func(context.Context, string) (string, error) { return app.url, nil },
		Routes:  []authn.RelayRoute{{Target: "compute-manager", Procedure: rentalconnect.RentalServiceApplyChangeProcedure, Capability: "compute-manager:write"}}}
	monitorSite := httptest.NewServer(monitor)
	t.Cleanup(monitorSite.Close)

	cookie := ""
	rentals := rentalconnect.NewRentalServiceClient(app.client, app.url, browser(&cookie))
	accounts := accountsconnect.NewAccountsServiceClient(app.client, app.url, browser(&cookie))
	change := &rentalv1.Change{}
	var digest string
	review := func() {
		t.Helper()
		offers, err := rentals.ListOffers(t.Context(), connect.NewRequest(&rentalv1.ListOffersRequest{Duration: durationpb.New(2 * time.Hour)}))
		if err != nil || len(offers.Msg.GetOffers()) == 0 {
			t.Fatalf("%v %v", offers, err)
		}
		change.Action = &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: offers.Msg.GetOffers()[0].GetId(), Name: "Harbor", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(2 * time.Hour)}}}
		seen, err := rentals.ReviewChange(t.Context(), connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: change}))
		if err != nil || seen.Msg.GetReview().GetGate() != rentalv1.Gate_GATE_UNSPECIFIED {
			t.Fatalf("%v %v", seen, err)
		}
		digest = seen.Msg.GetReview().GetDigest()
	}

	cookie = signIns.token(time.Hour, "pwd")
	if _, err := accounts.Connect(t.Context(), connect.NewRequest(&accountsv1.ConnectRequest{ProviderId: "hetzner", Permission: accountsv1.Permission_PERMISSION_RENT})); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.SetLimit(t.Context(), connect.NewRequest(&accountsv1.SetLimitRequest{Monthly: &sharedv1.Money{Currency: "EUR", Micros: 50_000_000}})); err != nil {
		t.Fatal(err)
	}

	// The review is made before signing in, and the press is one and the same.
	cookie = ""
	review()
	key := uuid.NewString()
	press := func(client rentalconnect.RentalServiceClient) error {
		_, err := client.ApplyChange(t.Context(), connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: digest, IdempotencyKey: key}))
		return err
	}
	for name, c := range map[string]struct {
		cookie string
		want   connect.Code
	}{
		"nobody signed in":               {"", connect.CodeUnauthenticated},
		"a sign-in that ran out":         {signIns.token(-time.Minute, "pwd"), connect.CodeUnauthenticated},
		"a token had without a password": {signIns.token(time.Hour), connect.CodePermissionDenied},
	} {
		cookie = c.cookie
		if err := press(rentals); connect.CodeOf(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(app.cloud.Machines()) != 0 {
		t.Fatal("a server was rented without proof")
	}

	cookie = signIns.token(time.Hour, "pwd")
	if err := press(rentalconnect.NewRentalServiceClient(app.client, monitorSite.URL, browser(&cookie))); err != nil {
		t.Fatalf("from the Plan page: %v", err)
	}
	if err := press(rentals); err != nil {
		t.Fatalf("the same press from Compute Manager: %v", err)
	}
	eventually(t, "one server is on", func() bool { return len(app.cloud.Machines()) == 1 })
}

// monitor stands in for System Monitor, which takes a call without proof from
// this computer's own address as the person here, and pays with the caller's
// proof or not at all.
type monitor struct {
	tasksconnect.UnimplementedTaskServiceHandler
	auth authn.Config
	// free and paid count what was planned, and looks who saw the tasks.
	free, paid, looks int
}

func (m *monitor) ListTasks(context.Context, *connect.Request[tasksv1.ListTasksRequest]) (*connect.Response[tasksv1.ListTasksResponse], error) {
	m.looks++
	return connect.NewResponse(&tasksv1.ListTasksResponse{Tasks: []*tasksv1.Task{{Id: "t1"}}}), nil
}

func (m *monitor) PlanTask(_ context.Context, req *connect.Request[tasksv1.PlanTaskRequest]) (*connect.Response[tasksv1.PlanTaskResponse], error) {
	if req.Msg.GetRentalDigest() == "" {
		m.free++
		return connect.NewResponse(&tasksv1.PlanTaskResponse{}), nil
	}
	press := &http.Request{Header: req.Header()}
	resolve := func(context.Context, string) (string, error) { return "http://127.0.0.1:1", nil }
	if _, err := m.auth.LocalClientFor(press, "compute-manager", rentalconnect.RentalServiceApplyChangeProcedure, "compute-manager:write", resolve); err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	m.paid++
	return connect.NewResponse(&tasksv1.PlanTaskResponse{}), nil
}

// tunnel is Cloudflare Access, which vouches for whoever it let in.
type tunnel struct{}

func (tunnel) Source() identity.AuthSource { return identity.SourceCloudflareAccess }
func (tunnel) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	who := r.Header.Get("Cf-Access-Jwt-Assertion")
	if who == "" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceCloudflareAccess)
	}
	return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: who, Source: identity.SourceCloudflareAccess}, nil
}

// A computer's page shows its tasks and plans on it, at this app's address.
func TestWhoMaySeeAndPlanTasksFromHere(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	signIns := newAuthenticator(t)
	tasks := &monitor{auth: signIns.app("scenario-authenticator:system-monitor")}
	mux := http.NewServeMux()
	mux.Handle(tasksconnect.NewTaskServiceHandler(tasks))
	there := httptest.NewServer(mux)
	t.Cleanup(there.Close)
	resolve := func(_ context.Context, name string) (string, error) {
		if name != "system-monitor" {
			return "", errors.New("no such app: " + name)
		}
		return there.URL, nil
	}
	site := http.NewServeMux()
	auth := signIns.app("")
	auth.Providers = append(slices.DeleteFunc(auth.Providers, func(p authn.Provider) bool { return p.Source() == identity.SourceCloudflareAccess }), tunnel{})
	for who, scope := range map[string]string{"owner": "compute-manager:*", "guest": "compute-manager:read"} {
		auth.OwnerBindings = append(auth.OwnerBindings, authn.OwnerBinding{Source: identity.SourceCloudflareAccess, Subject: who, CanonicalSubject: who, Scopes: []string{scope}})
	}
	(&App{Host: &Host{Auth: auth, Resolve: resolve}}).signIn(site)
	server := httptest.NewServer(front(site))
	t.Cleanup(server.Close)

	owner := signIns.token(time.Hour, "pwd")
	granted := signIns.tokenOf(map[string]any{"sub": "somebody", "roles": []string{"user"}, "amr": []string{"pwd"}, "scope": "system-monitor:read system-monitor:write compute-manager:read compute-manager:write"})
	// Its grant is good for everything else that is passed on.
	holds := httptest.NewRequest(http.MethodPost, "/", nil)
	holds.Header.Set("Cookie", "vrooli_access_token="+granted)
	if _, err := signIns.app("").LocalClientFor(holds, "system-monitor", tasksconnect.TaskServicePlanTaskProcedure, "system-monitor:write", resolve); err != nil {
		t.Fatalf("the other account holds nothing, so it proves nothing: %v", err)
	}
	guest := signIns.tokenOf(map[string]any{"sub": "guest", "roles": []string{"user"}, "amr": []string{"pwd"}, "scope": "compute-manager:read"})
	network := map[string]string{"X-Forwarded-For": "192.168.1.9", "X-Forwarded-Host": "192.168.1.2:3000"}
	for name, c := range map[string]struct {
		cookie           string
		header           map[string]string
		look, free, paid bool
	}{
		"nobody signed in, here":              {look: true, free: true},
		"nobody signed in, on our page here":  {header: map[string]string{"X-Forwarded-For": "127.0.0.1", "X-Forwarded-Host": "localhost:3000", "Origin": "http://localhost:3000"}, look: true, free: true},
		"nobody signed in, on another page":   {header: map[string]string{"X-Forwarded-Host": "localhost:3000", "Origin": "https://attacker.example"}},
		"nobody signed in, in the network":    {header: network},
		"a sign-in that ran out, here":        {cookie: signIns.token(-time.Minute, "pwd"), look: true, free: true},
		"a sign-in that ran out, elsewhere":   {cookie: signIns.token(-time.Minute, "pwd"), header: network},
		"the owner, here":                     {cookie: owner, look: true, free: true, paid: true},
		"the owner, in the network":           {cookie: owner, header: network, look: true, free: true, paid: true},
		"the owner, through their tunnel":     {header: map[string]string{"Cf-Access-Jwt-Assertion": "owner", "X-Forwarded-Host": "compute.example.com"}, look: true},
		"the owner, on another page here":     {cookie: owner, header: map[string]string{"X-Forwarded-Host": "localhost:3000", "Origin": "https://attacker.example"}},
		"the owner's tunnel, on our page":     {header: map[string]string{"Cf-Access-Jwt-Assertion": "owner", "X-Forwarded-Host": "compute.example.com", "Origin": "https://compute.example.com"}, look: true},
		"the owner's tunnel, on another page": {header: map[string]string{"Cf-Access-Jwt-Assertion": "owner", "X-Forwarded-Host": "compute.example.com", "Origin": "https://attacker.example"}},
		"a guest, through the tunnel":         {header: map[string]string{"Cf-Access-Jwt-Assertion": "guest", "X-Forwarded-Host": "compute.example.com"}},
		"a guest who may read, here":          {cookie: guest, look: true},
		"a guest who may read, elsewhere":     {cookie: guest, header: network},
		"another account, here":               {cookie: granted, look: true},
		"another account, in the network":     {cookie: granted, header: network},
		"a token had without a password":      {cookie: signIns.token(time.Hour), look: true},
		"such a token, in the network":        {cookie: signIns.token(time.Hour), header: network},
		"an agent, here":                      {header: map[string]string{"X-Agent-Identity-Token": "a"}},
		"an agent with the owner's cookie":    {cookie: owner, header: map[string]string{"X-Agent-Identity-Token": "a"}},
		"an agent's operation":                {header: map[string]string{"X-Agent-Operation-Token": "a"}},
		"brought here from another computer":  {header: map[string]string{nodestate.CarriedHeader: "1"}},
		"signed there, from another computer": {header: map[string]string{nodestate.CallerHeader: "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			client := tasksconnect.NewTaskServiceClient(server.Client(), server.URL, browser(&c.cookie), sending(c.header))
			plan := func(digest string) bool {
				t.Helper()
				free, paid := tasks.free, tasks.paid
				_, err := client.PlanTask(t.Context(), connect.NewRequest(&tasksv1.PlanTaskRequest{RentalDigest: digest}))
				planned := tasks.free+tasks.paid > free+paid
				if planned != (err == nil) {
					t.Fatalf("planned %v, and the answer is %v", planned, err)
				}
				return planned
			}
			before := tasks.looks
			_, err := client.ListTasks(t.Context(), connect.NewRequest(&tasksv1.ListTasksRequest{}))
			if look := tasks.looks > before; look != c.look || look != (err == nil) {
				t.Errorf("looked %v: %v", look, err)
			}
			if free, paid := plan(""), plan("r2-1"); free != c.free || paid != c.paid {
				t.Errorf("free %v, paid %v", free, paid)
			}
		})
	}

	// Everything the pages ask for gets there, and nothing else does.
	open := tasksconnect.NewTaskServiceClient(server.Client(), server.URL)
	if list, err := open.ListTasks(t.Context(), connect.NewRequest(&tasksv1.ListTasksRequest{})); err != nil || len(list.Msg.GetTasks()) != 1 {
		t.Errorf("looking: %v %v", list, err)
	}
	for name, call := range map[string]func() error{
		"UpdateTask": func() error {
			_, err := open.UpdateTask(t.Context(), connect.NewRequest(&tasksv1.UpdateTaskRequest{}))
			return err
		},
		"StartTrial": func() error {
			_, err := open.StartTrial(t.Context(), connect.NewRequest(&tasksv1.StartTrialRequest{}))
			return err
		},
		"GetTrial": func() error {
			_, err := open.GetTrial(t.Context(), connect.NewRequest(&tasksv1.GetTrialRequest{}))
			return err
		},
	} {
		if err := call(); connect.CodeOf(err) != connect.CodeUnimplemented || !strings.Contains(err.Error(), "TaskService") {
			t.Errorf("%s did not reach System Monitor: %v", name, err)
		}
	}
}

func sending(header map[string]string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			for key, value := range header {
				req.Header().Set(key, value)
			}
			return next(ctx, req)
		}
	}))
}
