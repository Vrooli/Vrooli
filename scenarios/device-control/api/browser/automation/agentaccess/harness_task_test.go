package agentaccess

import (
	"cmp"
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/api-core/browserinteraction"

	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
)

func TestHarnessTaskMapsOnlyTypedBrokerActions(t *testing.T) {
	tests := []struct {
		name      string
		request   browserinteraction.Task
		wantType  basactions.ActionType
		wantURL   string
		wantError string
	}{
		{name: "navigate", request: browserinteraction.Task{Operation: "navigate", URL: "https://example.test"}, wantType: basactions.ActionType_ACTION_TYPE_NAVIGATE, wantURL: "https://example.test"},
		{name: "click", request: browserinteraction.Task{Operation: "click", Selector: "button#go"}, wantType: basactions.ActionType_ACTION_TYPE_CLICK},
		{name: "click opaque ref", request: browserinteraction.Task{Operation: "click", Ref: "e123456"}, wantType: basactions.ActionType_ACTION_TYPE_CLICK},
		{name: "fill", request: browserinteraction.Task{Operation: "fill", Selector: "input[name=q]", Value: "search"}, wantType: basactions.ActionType_ACTION_TYPE_INPUT},
		{name: "type", request: browserinteraction.Task{Operation: "type", Selector: "input[name=q]", Value: "search"}, wantType: basactions.ActionType_ACTION_TYPE_INPUT},
		{name: "hover by reference", request: browserinteraction.Task{Operation: "hover", Ref: "e3"}, wantType: basactions.ActionType_ACTION_TYPE_HOVER},
		{name: "focus by reference", request: browserinteraction.Task{Operation: "focus", Ref: "e4"}, wantType: basactions.ActionType_ACTION_TYPE_FOCUS},
		{name: "bounded scroll", request: browserinteraction.Task{Operation: "scroll", X: 900, Y: 800, DeltaY: 1600}, wantType: basactions.ActionType_ACTION_TYPE_SCROLL},
		{name: "keyboard shortcut", request: browserinteraction.Task{Operation: "keyboard", Key: "k", Modifiers: []string{"ctrl"}}, wantType: basactions.ActionType_ACTION_TYPE_KEYBOARD},
		{name: "launch forbidden", request: browserinteraction.Task{Operation: "launch"}, wantError: "unsupported browser operation"},
		{name: "close forbidden", request: browserinteraction.Task{Operation: "close"}, wantError: "unsupported browser operation"},
		{name: "evaluate forbidden", request: browserinteraction.Task{Operation: "evaluate", Value: "document.cookie"}, wantError: "unsupported browser operation"},
		{name: "selector required", request: browserinteraction.Task{Operation: "click"}, wantError: "click requires a selector or ref"},
		{name: "ref format rejected", request: browserinteraction.Task{Operation: "click", Ref: "eabc"}, wantError: "ref must be an opaque accessibility reference"},
		{name: "no mismatched fields", request: browserinteraction.Task{Operation: "navigate", URL: "https://example.test", Value: "extra"}, wantError: "navigate requires only url"},
		{name: "scroll outside bounds", request: browserinteraction.Task{Operation: "scroll", DeltaY: 10001}, wantError: "bounded"},
		{name: "keyboard unknown modifier", request: browserinteraction.Task{Operation: "keyboard", Key: "k", Modifiers: []string{"alt"}}, wantError: "ctrl or meta"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.request.Validate()
			if err != nil {
				if test.wantError == "" || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("validation = %v want %q", err, test.wantError)
				}
				return
			}
			instruction, targetURL, err := harnessTaskInstruction(test.request)
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("error=%v want substring %q", err, test.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !instruction.Telemetry.GetReceiptOnly() {
				t.Fatal("live action started implicit evidence collection")
			}
			if instruction.NodeID == "" || instruction.Action == nil || instruction.Action.Type != test.wantType || targetURL != test.wantURL {
				t.Fatalf("instruction=%+v target=%q", instruction, targetURL)
			}
			if test.request.Ref != "" {
				a := instruction.Action
				selector := cmp.Or(a.GetClick().GetSelector(), a.GetFocus().GetSelector(), a.GetHover().GetSelector(), a.GetInput().GetSelector())
				if selector != "@bas-ref:"+test.request.Ref || !instructionUsesEphemeralAccessibilityRef(instruction) {
					t.Fatalf("opaque ref was not preserved as a private sentinel: %+v", instruction.Action)
				}
			}
			if test.request.Operation == "scroll" {
				params := instruction.Action.GetScroll()
				if params == nil || params.GetX() != test.request.X || params.GetY() != test.request.Y || params.GetDeltaY() != test.request.DeltaY {
					t.Fatalf("scroll params were not mapped exactly: %+v", instruction.Action)
				}
			}
			if test.request.Operation == "keyboard" {
				params := instruction.Action.GetKeyboard()
				if params == nil || params.GetKey() != test.request.Key || params.GetAction() != basactions.KeyAction_KEY_ACTION_PRESS || len(params.GetModifiers()) != 1 {
					t.Fatalf("keyboard params were not mapped exactly: %+v", instruction.Action)
				}
			}
		})
	}
}

func TestScreenshotTargetsUseOnlyBoundedStableTestIDs(t *testing.T) {
	for _, test := range []struct {
		value string
		valid bool
	}{{"scene-canvas-pixels", true}, {"scene:canvas.v2", true}, {"", false}, {"canvas' [x]", false}, {strings.Repeat("a", 101), false}} {
		if got := browserinteraction.ValidTestID(test.value); got != test.valid {
			t.Errorf("browserinteraction.ValidTestID(%q)=%t want %t", test.value, got, test.valid)
		}
	}
}

func TestHarnessTaskReturnsSessionBoundLPBSReceiptWithoutCallerLookupFields(t *testing.T) {
	b, e, _ := closedEvidenceFixture(t)
	b.caller = bridgeCaller(e.callerID)
	e.identityToken = "signed-run"
	e.settlementResult = BrowserSettlementResult{Status: "settled", Receipt: []byte(`{"reservation_id":"lpbs-1","status":"settled","browser_session_minutes":2,"browser_actions":4,"browser_bytes":8192}`)}
	run := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/browser/sessions/"+e.sessionID+"/task", strings.NewReader(body))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("sessionID", e.sessionID)
		ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
		req = req.WithContext(WithBrowserAgentCredentials(ctx, e.identityToken, e.grantReceipt))
		response := httptest.NewRecorder()
		(&HTTPHandler{Broker: b}).runHarnessTask(response, req)
		return response
	}
	response := run(`{"operation":"receipt"}`)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"settlement_status":"settled"`) || !strings.Contains(response.Body.String(), `"reservation_id":"lpbs-1"`) {
		t.Fatalf("session receipt response = %d %s", response.Code, response.Body.String())
	}
	forged := run(`{"operation":"receipt","business_account_id":"other","reservation_id":"other"}`)
	if forged.Code != 400 {
		t.Fatalf("caller lookup fields status = %d, want 400: %s", forged.Code, forged.Body.String())
	}
}

func TestEphemeralAccessibilityRefsCannotBecomeDeterministicFlowSelectors(t *testing.T) {
	instruction, _, err := harnessTaskInstruction(browserinteraction.Task{Operation: "click", Ref: "e123"})
	if err != nil {
		t.Fatal(err)
	}
	if !instructionUsesEphemeralAccessibilityRef(instruction) {
		t.Fatal("opaque ref action could be promoted as a stable selector")
	}
	selectorAction, _, err := harnessTaskInstruction(browserinteraction.Task{Operation: "click", Selector: "button[data-testid=continue]"})
	if err != nil {
		t.Fatal(err)
	}
	if instructionUsesEphemeralAccessibilityRef(selectorAction) {
		t.Fatal("ordinary typed selector incorrectly marked as ephemeral")
	}
}

func TestSelectedTabScroll(t *testing.T) {
	i, _, err := harnessTaskInstruction(browserinteraction.Task{Operation: "scroll", X: 14, Y: 30, DeltaX: -10, DeltaY: 10000})
	if err != nil {
		t.Fatal(err)
	}
	got, url, err := bridgeAction(i)
	if err != nil || url != "" || got != (TabAction{Type: "scroll", X: 14, Y: 30, DeltaX: -10, DeltaY: 10000}) {
		t.Fatalf("scroll = %+v %q %v", got, url, err)
	}
	*i.Action.GetScroll().DeltaY = 10001
	if _, _, err := bridgeAction(i); err == nil {
		t.Fatal("accepted out of bounds typed scroll")
	}
}
