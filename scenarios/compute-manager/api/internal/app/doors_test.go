package app

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/browsersession"
	"github.com/vrooli/api-core/identity"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing/routing_v1connect"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// granted is an account with every grant this app has, that is not the owner.
// An account can come by such a grant without the owner knowing.
type granted struct{}

func (granted) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }
func (granted) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "somebody", Source: identity.SourceScenarioAuthenticator, AuthenticationMethods: []string{"pwd"}, Scopes: []string{"compute-manager:read", "compute-manager:write"}}, nil
}

// looks are calls that change nothing, besides those named Get, List or Review.
var looks = map[string]string{
	"AccountsService/CheckAccount": "it asks the provider whether the key still works, and writes down the answer",
	"MeterService/Usage":           "it is what this account's own rentals used",
	"MeterService/Reservations":    "it is what this account's own rentals hold",
	"MeterService/Ceiling":         "it is what this account may hold",
}

// beside is what is mounted next to the domains, and what guards it there.
var beside = map[string]string{
	"/" + routingconnect.RoutingServiceName + "/":             "only while developing, and the shared package asks who may route test traffic",
	browsersession.DoorPath:                                   "it is the sign-in itself",
	pairingconnect.PairingServiceListPairingRequestsProcedure: "Bridge checks the caller's own proof",
	pairingconnect.PairingServiceIssuePairingCodeProcedure:    "Bridge checks the caller's own proof",
	pairingconnect.PairingServiceApprovePairingProcedure:      "Bridge checks the caller's own proof",
	tasksconnect.TaskServiceListTasksProcedure:                "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServiceGetTaskProcedure:                  "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServiceListKindsProcedure:                "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServiceEstimateProcedure:                 "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServiceFindPlacesProcedure:               "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServiceFindRentalChangeProcedure:         "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServiceGetTrialProcedure:                 "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServicePlanTaskProcedure:                 "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServiceUpdateTaskProcedure:               "TestWhoMaySeeAndPlanTasksFromHere",
	tasksconnect.TaskServiceStartTrialProcedure:               "TestWhoMaySeeAndPlanTasksFromHere",
}

// Everything that changes something is walked, so a new call without the
// owner's proof fails here and nobody has to remember to test it.
func TestNothingChangesWithoutTheOwner(t *testing.T) {
	bridge := http.NewServeMux()
	bridge.Handle(onboardconnect.NewOnboardServiceHandler(onboardconnect.UnimplementedOnboardServiceHandler{}))
	app := run(t, bridge, granted{})

	if status, body := app.post(t, "/vrooli.compute_manager.v1.rental.RentalService/ListOperations"); status != http.StatusOK {
		t.Fatalf("this account cannot even look, so being refused proves nothing: %d %s", status, body)
	}

	changes := 0
	for _, d := range app.doors(t) {
		if d.looks {
			continue
		}
		changes++
		if status, body := app.post(t, d.path); status != http.StatusUnauthorized && status != http.StatusForbidden {
			t.Errorf("%s answered %d without the owner: %s", d.path, status, body)
		}
	}
	if changes < 20 {
		t.Errorf("only %d changes were tried, so the walk misses some", changes)
	}
	for _, pattern := range app.site.beside {
		if beside[pattern] == "" {
			t.Errorf("%s is mounted, and nothing here says what guards it", pattern)
		}
	}
}

// openAtHome are the calls a device in the home network may make without a
// sign-in. A new one stays closed until somebody decides about it.
var openAtHome = []string{
	"AccountsService/GetLimit", "AccountsService/ListAccounts", "AccountsService/ListAgentAllowances", "AccountsService/ReviewDisconnect",
	"ActivityService/GetNotices", "ActivityService/ListActivity",
	"ComputersService/GetComputer", "ComputersService/ListComputers",
	"CostsService/GetMonth",
	"RentalService/GetOperation", "RentalService/GetReceipt", "RentalService/GetSpendCosts", "RentalService/ListEnded", "RentalService/ListOffers", "RentalService/ListOperations", "RentalService/ReviewChange",
	"WatchService/GetWatcher", "WatchService/ListCandidates",
}

// forApps says that only other apps call this, so no person's sign-in helps.
func forApps(path string) bool {
	return strings.Contains(path, ".InstanceService/") || strings.HasPrefix(path, "/api/v1/provider-invoices")
}

// The home network looks and changes nothing. Everybody further away does
// neither without a sign-in. They all reach the API through the page server,
// which names them.
func TestWhatIsOpenWithoutASignIn(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	bridge := http.NewServeMux()
	bridge.Handle(onboardconnect.NewOnboardServiceHandler(onboardconnect.UnimplementedOnboardServiceHandler{}))
	app := run(t, bridge, signedIn{})
	public := map[string]string{
		"/health":                       "whether it runs",
		"/api/v1/health":                "whether it runs",
		"/api/v1/capabilities/describe": "which apps it needs",
	}
	doors := app.doors(t)
	for _, path := range app.site.beside {
		if path != browsersession.DoorPath && !strings.HasSuffix(path, "/") {
			doors = append(doors, door{method: http.MethodPost, path: path})
		}
	}
	phone := map[string]string{"X-Forwarded-For": "192.168.1.9", "X-Forwarded-Host": "192.168.1.2:3000", "Origin": "http://192.168.1.2:3000"}
	var open []string
	for _, d := range doors {
		if public[d.path] != "" {
			continue
		}
		closed := func(who string, header map[string]string) bool {
			status, body := app.ask(t, d, header)
			shut := status == http.StatusUnauthorized || status == http.StatusForbidden
			if !shut && who != "" {
				t.Errorf("%s %s answered %d to %s: %s", d.method, d.path, status, who, body)
			}
			return shut
		}
		if status, _ := app.ask(t, d, phone); status == http.StatusForbidden && !forApps(d.path) {
			t.Errorf("%s tells a phone at home that a sign-in would not help", d.path)
		}
		if !closed("", phone) {
			open = append(open, d.path[strings.LastIndex(d.path, ".")+1:])
		}
		closed("an address outside", map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Host": "192.168.1.2:3000"})
		closed("a tunnel's visitor", map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Host": "compute.example.com", "Cf-Connecting-Ip": "203.0.113.9"})
		closed("a foreign name", map[string]string{"X-Forwarded-For": "192.168.1.9", "X-Forwarded-Host": "evil.example"})
	}
	slices.Sort(open)
	if !slices.Equal(open, openAtHome) {
		t.Errorf("open to a phone at home:\n%v\ndecided as open:\n%v", open, openAtHome)
	}
}

// A full or broken disk makes every query fail in the database's own words. The
// person reads a sentence of ours, whichever page they are on.
func TestABrokenDatabaseIsNotReadOutOnAnyPage(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	bridge := http.NewServeMux()
	bridge.Handle(onboardconnect.NewOnboardServiceHandler(onboardconnect.UnimplementedOnboardServiceHandler{}))
	app := run(t, bridge, signedIn{})
	for _, table := range app.tables(t) {
		if _, err := app.Host.DB.Primary().ExecContext(t.Context(), `ALTER TABLE "`+table+`" RENAME TO "lost_`+table+`"`); err != nil {
			t.Fatal(err)
		}
	}
	failed := 0
	for _, d := range app.doors(t) {
		if !d.looks || d.method != http.MethodPost {
			continue
		}
		status, body := app.post(t, d.path)
		if status != http.StatusOK {
			failed++
		}
		for _, own := range []string{"no such table", "SQL", "sqlite", "lost_"} {
			if strings.Contains(body, own) {
				t.Errorf("%s says %s", d.path, body)
				break
			}
		}
	}
	if failed < 8 {
		t.Errorf("only %d calls missed the database, so this proves little", failed)
	}
}

// The browser adds the owner's cookie to whatever asks. So a page of somebody
// else must get nowhere: not to a change, and not to a look either.
func TestAPageOfSomebodyElseGetsNowhere(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	bridge := http.NewServeMux()
	bridge.Handle(onboardconnect.NewOnboardServiceHandler(onboardconnect.UnimplementedOnboardServiceHandler{}))
	signIns := newAuthenticator(t)
	app := run(t, bridge, signIns.app("").Providers[0])
	cookie := "vrooli_access_token=" + signIns.token(time.Hour, "pwd")
	here := strings.TrimPrefix(app.url, "http://")

	const allowances = "/vrooli.compute_manager.v1.accounts.AccountsService/SetAgentAllowance"
	if status, body := app.ask(t, door{method: http.MethodPost, path: allowances}, map[string]string{"Cookie": cookie, "Origin": app.url}); status == http.StatusUnauthorized || status == http.StatusForbidden {
		t.Fatalf("the owner's own page cannot do it either, so being refused proves nothing: %d %s", status, body)
	}
	doors := app.doors(t)
	for _, pattern := range app.site.beside {
		doors = append(doors, door{method: http.MethodPost, path: pattern})
	}
	for _, d := range doors {
		for name, header := range map[string]map[string]string{
			"another site":                 {"Origin": "https://attacker.example"},
			"another app on this computer": {"Origin": "http://localhost:1"},
			"a page without a name":        {"Origin": "null"},
			"a form":                       {"Origin": "https://attacker.example", "Content-Type": "text/plain"},
			"another site, by the tunnel":  {"Origin": "https://attacker.example", "X-Forwarded-Host": "compute.example.com"},
			"one that names our address":   {"Origin": "https://attacker.example", "X-Forwarded-Host": here},
		} {
			header["Cookie"] = cookie
			if status, body := app.ask(t, d, header); status != http.StatusForbidden || !strings.Contains(body, "this page may not ask that") {
				t.Errorf("%s: %s %s answered %d %s", name, d.method, d.path, status, body)
			}
		}
	}
	if len(doors) < 50 {
		t.Errorf("only %d addresses were tried, so the walk misses some", len(doors))
	}
}

// onlyLooks says whether a call, written as Service/Name, changes nothing.
func onlyLooks(call string) bool {
	_, name, _ := strings.Cut(call, "/")
	return strings.HasPrefix(name, "Get") || strings.HasPrefix(name, "List") || strings.HasPrefix(name, "Review") || looks[call] != ""
}

// door is one address of the app. A call that only looks changes nothing.
type door struct {
	method, path string
	looks        bool
}

// doors finds every address in what is mounted, so a new one cannot be
// forgotten here.
func (app *running) doors(t *testing.T) (out []door) {
	t.Helper()
	add := func(d door) {
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	err := app.site.domains.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		path, err := route.GetPathTemplate()
		if err != nil {
			return err
		}
		if service := serviceAt(path); service != nil {
			for i := range service.Methods().Len() {
				name := string(service.Methods().Get(i).Name())
				add(door{http.MethodPost, "/" + string(service.FullName()) + "/" + name, onlyLooks(string(service.Name()) + "/" + name)})
			}
			return nil
		}
		if route.GetHandler() == nil {
			return nil // It only groups the routes below it.
		}
		methods, err := route.GetMethods()
		if err != nil {
			methods = []string{http.MethodPost}
		}
		for _, method := range methods {
			add(door{method, strings.ReplaceAll(path, "{id}", "any"), method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (app *running) post(t *testing.T, path string) (int, string) {
	t.Helper()
	return app.ask(t, door{method: http.MethodPost, path: path}, nil)
}

func (app *running) ask(t *testing.T, d door, header map[string]string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), d.method, app.url+d.path, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	for name, value := range header {
		request.Header.Set(name, value)
	}
	response, err := app.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

func (app *running) tables(t *testing.T) (names []string) {
	t.Helper()
	rows, err := app.Host.DB.Primary().QueryContext(t.Context(), `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

// serviceAt is the service a route serves, whole or one call of it.
func serviceAt(path string) (found protoreflect.ServiceDescriptor) {
	name, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
	if err != nil {
		return nil
	}
	found, _ = d.(protoreflect.ServiceDescriptor)
	return found
}
