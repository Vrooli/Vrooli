package agentaccess

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

const controlsFixtureURL = "https://example.test/public/form?token=private"

// Exercise the real typed socket, live consent verifier, controller and both
// HTTP surfaces. The browser peer emits a new reference on every capture.
func semanticTab(t *testing.T, version int, consent *exactOriginConsent, changedURL bool) (*Broker, *entry, <-chan TabAction) {
	t.Helper()
	tab, peer := openTypedTestTab(t, version)
	b, e := newSelectedTabInventoryBroker(t, tab, controlsFixtureURL)
	policy, err := sessionpermission.NewWithVerifiers(e.profile, nil, consent)
	if err != nil {
		t.Fatal(err)
	}
	e.policy = policy
	b.profiles = bridgeProfileResolver{profile: e.profile, authorizer: policy}
	b.evidence = bridgeNoopEvidence{}
	actions := make(chan TabAction, 12)
	go func() {
		var sequence int
		for {
			var request struct {
				Type   string    `json:"type"`
				ID     string    `json:"request_id"`
				Action TabAction `json:"action"`
			}
			if err := peer.ReadJSON(&request); err != nil {
				return
			}
			msg := map[string]any{"request_id": request.ID}
			switch request.Type {
			case "scope_check":
				msg["type"], msg["url"] = "scope_checked", controlsFixtureURL
			case "accessibility_tree":
				sequence++
				msg["type"], msg["url"] = "accessibility_tree", controlsFixtureURL
				if changedURL {
					msg["url"] = "https://example.test/public/other"
				}
				msg["controls"] = map[string]any{
					"viewport": map[string]int{"width": 1024, "height": 640, "deviceScaleFactor": 1},
					"nodes":    []any{map[string]string{"name": "Title", "role": "textbox", "ref": fmt.Sprintf("e%d", sequence), "value": "ignored-private"}},
				}
			case "act":
				actions <- request.Action
				msg["type"] = "action_complete"
			case "handoff":
				msg["type"] = "handoff_complete"
			default:
				return
			}
			if err := peer.WriteJSON(msg); err != nil {
				return
			}
		}
	}()
	return b, e, actions
}

func TestSelectedTabControlsUseOneLeaseAndNormalTaskPath(t *testing.T) {
	consent := &exactOriginConsent{origin: "https://example.test"}
	b, e, actions := semanticTab(t, 1, consent, false)
	if !slices.Contains(b.info(e).Capabilities, "observe.accessibility-tree") {
		t.Fatal("negotiated semantic control support missing")
	}
	router := chi.NewRouter()
	h := HTTPHandler{Broker: b}
	router.Get("/sessions/{sessionID}/accessibility-tree", h.accessibilityTree)
	router.Post("/sessions/{sessionID}/task", h.runHarnessTask)
	request := func(body string, owner string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method, path := http.MethodGet, "accessibility-tree"
		if body != "" {
			method, path = http.MethodPost, "task"
		}
		ctx, cancel := context.WithTimeout(withBridgeContextCaller(t.Context(), owner), 2*time.Second)
		defer cancel()
		req := httptest.NewRequestWithContext(ctx, method, "/sessions/"+e.sessionID+"/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s: got %d, want %d: %s", path, out.Code, want, out.Body)
		}
		return out
	}
	result := request("", e.callerID, http.StatusOK)
	var observed driver.AccessibilityTreeResponse
	if err := json.Unmarshal(result.Body.Bytes(), &observed); err != nil {
		t.Fatal(err)
	}
	if observed.Tree == nil || observed.SessionID != e.sessionID || observed.PageID != "" || observed.Tree.URL != consent.origin ||
		observed.Tree.NodeCount != 2 || observed.Tree.Root.Children[0].Ref != "e1" || strings.Contains(result.Body.String(), "private") || consent.calls.Load() != 2 {
		t.Fatalf("unexpected semantic observation %s", result.Body)
	}
	unowned := request("", "run:other", http.StatusNotFound).Body.String()
	e.opMu.Lock()
	e.humanControlUntil = time.Now().Add(time.Minute)
	e.opMu.Unlock()
	for _, body := range []string{"", `{"operation":"click","ref":"e1"}`} {
		if got := request(body, "run:other", http.StatusNotFound).Body.String(); got != unowned {
			t.Fatalf("foreign caller learned about an active human checkpoint: %s", got)
		}
		if got := request(body, e.callerID, http.StatusConflict).Body.String(); !strings.Contains(got, "SESSION_BUSY") {
			t.Fatalf("the owning caller needs a wait signal: %s", got)
		}
	}
	e.opMu.Lock()
	e.humanControlUntil = time.Time{}
	e.opMu.Unlock()
	for _, test := range []struct {
		op, kind string
		value    bool
	}{
		{"click", "click", false}, {"focus", "focus", false}, {"hover", "hover", false}, {"fill", "type", true}, {"type", "type", true},
	} {
		value := ""
		if test.value {
			value = "sample"
		}
		request(fmt.Sprintf(`{"operation":%q,"ref":"e1","value":%q}`, test.op, value), e.callerID, http.StatusOK)
		select {
		case action := <-actions:
			if action.Type != test.kind || action.Ref != "e1" || action.Selector != "" || action.Value != value ||
				(test.value && (action.ClearFirst == nil || *action.ClearFirst != (test.op == "fill"))) {
				t.Fatalf("unexpected action %+v", action)
			}
		default:
			t.Fatal("missing action")
		}
	}
	request(`{"operation":"locate"}`, e.callerID, http.StatusOK)
	request(`{"operation":"click","ref":"e1"}`, e.callerID, http.StatusForbidden)
	request(`{"operation":"click","ref":"e3"}`, e.callerID, http.StatusForbidden)
	tab := e.attachedTab.(*webSocketTab)
	tab.mu.Lock()
	tab.refsExpire = time.Now().Add(-time.Second)
	tab.mu.Unlock()
	request(`{"operation":"click","ref":"e2"}`, e.callerID, http.StatusForbidden)
	request("", e.callerID, http.StatusOK)
	consent.revoked.Store(true)
	request(`{"operation":"click","ref":"e3"}`, e.callerID, http.StatusForbidden)
	request("", e.callerID, http.StatusForbidden)
	if len(actions) > 0 {
		t.Fatal("denied action reached the extension")
	}
}

func TestSelectedTabControlsRequireNegotiationAndFreshConsent(t *testing.T) {
	for _, test := range []struct {
		name             string
		version          int
		revoked, changed bool
	}{
		{"old extension", 0, false, false}, {"unknown protocol", 2, false, false},
		{"revoked during read", 1, true, false}, {"document changed", 1, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			consent := &exactOriginConsent{origin: "https://example.test", revokeAfterFirst: test.revoked}
			b, e, _ := semanticTab(t, test.version, consent, test.changed)
			if test.version != 1 && slices.Contains(b.info(e).Capabilities, "observe.accessibility-tree") {
				t.Fatal("unnegotiated support")
			}
			ctx, cancel := context.WithTimeout(withBridgeContextCaller(t.Context(), e.callerID), 2*time.Second)
			defer cancel()
			result, err := b.AccessibilityTree(ctx, e.sessionID)
			if err == nil || result != nil || e.attachedTab.(*webSocketTab).hasReference("e1") {
				t.Fatalf("released unverified observation: %v", err)
			}
		})
	}
}

func TestSelectedTabDisabledConfirmationCarriesNoAction(t *testing.T) {
	var data tabControls
	if err := json.Unmarshal([]byte(`{"viewport":{"width":800,"height":600,"deviceScaleFactor":1},"nodes":[{"role":"button","name":"Connected","disabled":true}]}`), &data); err != nil {
		t.Fatal(err)
	}
	tree, refs, err := data.checkedTree(controlsFixtureURL)
	if err != nil || len(refs) != 0 || len(tree.Root.Children) != 1 {
		t.Fatalf("read-only confirmation should be observable: %v", err)
	}
	node := tree.Root.Children[0]
	if node.Ref != "" || node.Name != "Connected" || !slices.Equal(node.States, []string{"disabled"}) {
		t.Fatalf("invalid confirmation: %#v", node)
	}
}

func TestSelectedTabTreeRejectsInvalidWireControls(t *testing.T) {
	for _, nodes := range []string{`null`, `[{"role":"password","name":"secret"}]`, `[{"role":"link","ref":"button"}]`,
		`[{"role":"button","name":"Connected","disabled":true,"ref":"e12"}]`, `[{"role":"textbox","disabled":true}]`,
		`[{"role":"link","ref":"e1"},{"role":"button","ref":"e1"}]`, `[{"role":"button","name":"a\nb"}]`} {
		var data tabControls
		if err := json.Unmarshal([]byte(`{"viewport":{"width":800,"height":600,"deviceScaleFactor":1},"nodes":`+nodes+`}`), &data); err != nil {
			t.Fatal(err)
		}
		if _, _, err := data.checkedTree(controlsFixtureURL); err == nil {
			t.Fatal("accepted invalid extension control data")
		}
	}
}
