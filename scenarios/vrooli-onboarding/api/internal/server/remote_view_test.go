package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers/computersv1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/signin"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
	"google.golang.org/protobuf/encoding/protojson"
)

// A browser at the existing, signed-in address reads the host's library directly.
// No joined() fixture, node identity, invitation or grant is needed. A listening
// Bridge catches accidental traffic even when it would otherwise fail silently.
func TestRemoteBrowserViewWithoutEnrollment(t *testing.T) {
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("XDG_STATE_HOME", "")
	_, door := libraryFixture(t)
	door.Modes["writer"] = operatorstate.ModeAlwaysOn
	answerProbes(t)
	testutil.Swap(t, &wiring.NeighbourAddress, func(context.Context, string) (string, error) { return "", errors.New("not running") })
	signs, bridge := newAccess(t), newListeningBridge(t)
	api := httptest.NewServer(New(signin.Config()).Handler())
	t.Cleanup(api.Close)
	guest := visitor{
		to: "127.0.0.1:" + pageServer(t, api.URL), host: ownName, origin: "https://" + ownName,
		headers: map[string]string{"Cf-Access-Jwt-Assertion": signs.proof(t, "guest"), "X-Forwarded-For": "203.0.113.9", "Cf-Connecting-Ip": "203.0.113.9", "X-Forwarded-Proto": "https"},
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		t.Fatal("host identity unavailable")
	}
	unjoined := func() {
		t.Helper()
		if _, err := os.Stat(installation.AgentStateDir()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected no worker state, stat returned %v", err)
		}
	}
	unjoined()
	const kind = "application/json"
	code, body := guest.ask(t, libraryconnect.LibraryServiceGetAppProcedure, kind, `{"target":"local","appId":"writer"}`)
	var app libraryv1.GetAppResponse
	if err := protojson.Unmarshal([]byte(body), &app); err != nil || code != http.StatusOK ||
		app.GetComputer().GetName() != host || app.GetComputer().GetTarget() != "local" || app.GetComputer().GetId() != "" ||
		!app.GetComputer().GetViaTunnel() || app.GetComputer().GetCanChange() || app.GetDetail().GetApp().GetId() != "writer" ||
		app.GetDetail().GetApp().GetState() != libraryv1.AppState_APP_STATE_ON {
		t.Fatalf("read of the serving computer's Writer entry = %d %.280s (%v)", code, body, err)
	}
	code, body = guest.ask(t, computersconnect.ComputersServiceListComputersProcedure, kind, "{}")
	var seen computersv1.ListComputersResponse
	if err := protojson.Unmarshal([]byte(body), &seen); err != nil || code != http.StatusOK || len(seen.Computers) != 1 ||
		seen.Computers[0].GetTarget() != "local" || seen.Computers[0].GetName() != host {
		t.Fatalf("unjoined machine list = %d %.280s (%v)", code, body, err)
	}
	for procedure, request := range map[string]string{
		computersconnect.ComputersServiceCreateInviteProcedure: "{}",
		computersconnect.ComputersServiceAnswerKnockProcedure:  `{"id":"knock","yes":true,"level":"LEVEL_LOOK_ONLY"}`,
		overview: `{"target":"another-computer"}`,
	} {
		if code, body := guest.ask(t, procedure, kind, request); code != http.StatusUnauthorized && code != http.StatusForbidden {
			t.Fatalf("%s = %d %.220s", procedure, code, body)
		}
	}
	delete(guest.headers, "Cf-Access-Jwt-Assertion")
	if code, body := guest.ask(t, overview, kind, `{"target":"local"}`); code != http.StatusUnauthorized {
		t.Fatalf("without proof = %d %.220s", code, body)
	}
	if asked := bridge.questions(); len(asked) > 0 {
		t.Fatalf("unexpected Bridge requests %v", asked)
	}
	if calls := door.Calls(); len(calls) > 0 {
		t.Fatalf("unexpected changes %v", calls)
	}
	unjoined()
}
