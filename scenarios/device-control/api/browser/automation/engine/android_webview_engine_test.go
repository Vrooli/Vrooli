package engine

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"google.golang.org/protobuf/proto"
)

func TestAndroidWebViewEngineRequiresTargetAndLease(t *testing.T) { // [REQ:DVC-P1-007]
	pw, err := newPlaywrightEngineForHTTPDoer("http://127.0.0.1:1", http.DefaultClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	webview, err := NewAndroidWebViewEngine(pw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := webview.StartSession(context.Background(), SessionSpec{}); err == nil {
		t.Fatal("expected missing AppTarget error")
	}
	if _, err := webview.StartSession(context.Background(), SessionSpec{AppTarget: &driver.AppTarget{TargetKind: driver.TargetKindAndroidWebView}}); err == nil {
		t.Fatal("expected missing lease error")
	}
}

func TestDefaultFactoryRegistersAndroidWebViewEngine(t *testing.T) { // [REQ:DVC-P1-007]
	broker, err := session.NewManager(session.WithLogger(nil))
	if err != nil {
		t.Fatal(err)
	}
	factory, err := DefaultFactoryWithSessionManager(nil, broker)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := factory.Resolve(context.Background(), "android-webview")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Name() != "android-webview" {
		t.Fatalf("engine name = %q", resolved.Name())
	}
}

func TestAndroidWebViewOnlyAdmitsOnePageAndOrigin(t *testing.T) { // [REQ:DVC-P1-007]
	s := androidWebViewSession{origin: "https://app.test"}
	nav := func(addr string) contracts.CompiledInstruction {
		return contracts.CompiledInstruction{Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_NAVIGATE, Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{Url: addr}}}}
	}
	valid := nav("https://app.test/tickets")
	require.True(t, s.admits(valid))
	wrongPage := valid
	page := uuid.New()
	wrongPage.PageID = &page
	retry := valid
	retry.Attempt = 2
	injection := valid
	injection.PreloadHTML = "<html></html>"
	for _, instruction := range []contracts.CompiledInstruction{
		{}, wrongPage, retry, injection, nav("https://other.test/"), nav("https://user@app.test/"), nav("javascript:alert(1)"),
		{Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK, Params: &actions.ActionDefinition_Evaluate{Evaluate: &actions.EvaluateParams{}}}},
		{Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_INPUT, Params: &actions.ActionDefinition_Input{Input: &actions.InputParams{IsSensitive: proto.Bool(true)}}}},
	} {
		require.False(t, s.admits(instruction))
	}
}

func TestAndroidWebViewStartFailureReleasesOnlyTheBoundOwner(t *testing.T) {
	pw, err := newPlaywrightEngineForHTTPDoer("http://127.0.0.1:1", &mockHTTPClient{}, nil)
	require.NoError(t, err)
	web, err := NewAndroidWebViewEngine(pw)
	require.NoError(t, err)
	target := driver.AppTarget{TargetKind: driver.TargetKindAndroidWebView, TargetID: "attachment", RendererID: "page", RendererURL: "https://app.test", ContextID: "ctx", ScenarioName: "fixture", ArtifactDigest: "verified", CDPTransport: "loopback-authenticated"}
	v := driver.ValidationContext{TargetID: target.TargetID, ContextID: target.ContextID, ScenarioName: target.ScenarioName, ArtifactDigest: target.ArtifactDigest, IsolationLeaseID: "lease"}
	spec := SessionSpec{AppTarget: &target, ValidationContext: &v, ExecutionID: uuid.New(), WorkflowID: uuid.New()}
	_, err = pw.StartSession(t.Context(), spec)
	require.ErrorContains(t, err, "owner unavailable")
	claims, releases := 0, 0
	web.SetOwner(func(ctx context.Context, a driver.AppTarget, _ driver.ValidationContext) (WebViewLease, error) {
		claims++
		return WebViewLease{Context: ctx, Endpoint: "http://127.0.0.1:4567", Check: func(context.Context) error { return nil }, Release: func(c context.Context) error {
			require.NoError(t, c.Err())
			releases++
			return nil
		}}, nil
	})
	// The default engine cannot be used to route around the native owner.
	target.CDPEndpoint = "http://127.0.0.1:9222"
	_, err = pw.StartSession(t.Context(), spec)
	require.Error(t, err)
	require.Zero(t, claims)
	target.CDPEndpoint = ""
	_, err = pw.StartSession(t.Context(), spec)
	require.Error(t, err)
	require.Equal(t, 1, claims)
	require.Equal(t, 1, releases)
	require.Empty(t, target.CDPEndpoint)
}
