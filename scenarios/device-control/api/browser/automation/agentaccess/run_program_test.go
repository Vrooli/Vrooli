package agentaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	workflow "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/workflow/validator"
	"google.golang.org/protobuf/proto"
)

// The broker tests use the same two managed grants and lease-checking driver as
// the session isolation matrix. SQLite revision and partition checks live with
// the Workbench storage adapter.
type testPrograms map[[2]uuid.UUID][]*workflow.WorkflowDefinitionV2

func (p testPrograms) ReadRunProgram(_ context.Context, run, id uuid.UUID, v int32) (*workflow.WorkflowDefinitionV2, error) {
	h := p[[2]uuid.UUID{run, id}]
	if v < 1 || int(v) > len(h) {
		return nil, errRunProgram
	}
	return h[v-1], nil
}
func (p testPrograms) CheckRunProgram(_ context.Context, a, b *workflow.WorkflowDefinitionV2) error {
	return validator.ValidatePromotionChecks(a, b)
}
func (p testPrograms) SaveRunProgram(_ context.Context, run, id uuid.UUID, v int32, d *workflow.WorkflowDefinitionV2) (int32, error) {
	k := [2]uuid.UUID{run, id}
	h := p[k]
	if int(v) != len(h) {
		return 0, errRunProgram
	}
	p[k] = append(h, d)
	return v + 1, nil
}

func TestRunProgramAuthenticatedRepairReplayAndRevocation(t *testing.T) {
	b, _, infos, states, callers := newCrossRunHarness(t, "managed")
	store := testPrograms{}
	b.SetRunProgramStore(store)
	handler := HTTPHandler{Broker: b}
	router := chi.NewRouter()
	handler.RegisterRoutes(router)
	contextFor := func(run string) context.Context { return crossRunContext(callers[run], "profile:"+run) }
	session := infos["A"].SessionID
	ctx := contextFor("A")
	closeRuns := func() {
		for _, key := range []string{"A", "B"} {
			_ = b.Close(contextFor(key), infos[key].SessionID)
		}
	}
	defer closeRuns()
	if _, err := b.Observe(ctx, session, ObserveRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Act(ctx, session, ActRequest{Instruction: parityClick("#original")}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Observe(ctx, session, ObserveRequest{}); err != nil {
		t.Fatal(err)
	}
	post := func(user, target, grant, path, data string, ok bool) string {
		t.Helper()
		req := httptest.NewRequestWithContext(contextFor(user), http.MethodPost, "/sessions/"+infos[target].SessionID+"/"+path, strings.NewReader(data))
		req.Header.Set("X-Agent-Identity-Token", "signed:"+callers[user])
		req.Header.Set(browserGrantHeader, "grant:"+callers[grant])
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if (out.Code >= 200 && out.Code < 300) != ok {
			t.Fatalf("%s %s got %d %s", user, path, out.Code, out.Body.String())
		}
		return out.Body.String()
	}
	const promote = `{"name":"Observe badge","assertions":[{"type":"ACTION_TYPE_ASSERT","assert":{"selector":"#page","mode":"ASSERTION_MODE_VISIBLE"}},{"type":"ACTION_TYPE_ASSERT","assert":{"selector":"#badge","mode":"ASSERTION_MODE_VISIBLE"}}]}`
	post("A", "A", "A", "trace/promote", `{"project_id":"unapproved",`+promote[1:], false)
	if len(store) > 0 {
		t.Fatal("denied project silently created a private workflow")
	}
	saved := post("A", "A", "A", "trace/promote", promote, true)
	var v1 traceDraftHTTPResponse
	if err := json.Unmarshal([]byte(saved), &v1); err != nil || v1.WorkflowVersion != 1 || !strings.HasPrefix(v1.WorkflowID, "run-") || v1.ActionCount != 2 || len(store) != 1 {
		t.Fatal("invalid first version", saved)
	}
	var nodes struct{ Nodes []struct{ ID string } }
	if err := json.Unmarshal(v1.Definition, &nodes); err != nil || len(nodes.Nodes) != 4 || nodes.Nodes[2].ID == "" {
		t.Fatal("missing source node")
	}
	route := "workflows/" + v1.WorkflowID + "/"
	const version = `{"workflow_version":1}`
	before := post("A", "A", "A", route+"validate", version, true)
	if !strings.Contains(before, "#original") {
		t.Fatal("original revision missing")
	}
	post("B", "B", "B", route+"validate", version, false)
	post("B", "A", "A", route+"validate", version, false)
	post("A", "A", "B", route+"validate", version, false)
	post("A", "A", "A", route+"validate", `{"workflow_version":2}`, false)
	repair := func(node, selector string) string {
		return fmt.Sprintf(`{"workflow_version":1,"node_id":%q,"selector":%q}`, node, selector)
	}
	for _, bad := range []string{repair(nodes.Nodes[1].ID, "#weaker"), repair(nodes.Nodes[2].ID, "*"), repair(nodes.Nodes[2].ID, "#original")} {
		post("A", "A", "A", route+"repair", bad, false)
	}
	updated := post("A", "A", "A", route+"repair", repair(nodes.Nodes[2].ID, "#fixed"), true)
	if !strings.Contains(updated, `"workflow_version":2`) || !strings.Contains(updated, "#fixed") || !strings.Contains(updated, "#badge") {
		t.Fatal("invalid repair", updated)
	}
	if got := post("A", "A", "A", route+"validate", version, true); got != before {
		t.Fatal("repair changed the first revision")
	}
	post("A", "A", "A", route+"repair", repair(nodes.Nodes[2].ID, "#conflict"), false)
	count := states["A"].dispatches.Load()
	post("B", "B", "B", route+"replay", version, false)
	post("A", "A", "A", route+"replay", `{"workflow_version":2,"parameters":{"unused":"x"}}`, false)
	if count != states["A"].dispatches.Load() || states["B"].dispatches.Load() != 0 {
		t.Fatal("unauthorized dispatch")
	}
	// This fixture acknowledges driver actions without assertion evidence.
	// A generic action result must never suffice for an asserted completion.
	replayed := post("A", "A", "A", route+"replay", `{"workflow_version":2,"parameters":{"navigation_1":"https://safe.test/start"}}`, true)
	if !strings.Contains(replayed, "assertion_unconfirmed") || strings.Contains(replayed, `"completed":true`) || states["A"].dispatches.Load() != count+2 {
		t.Fatal("missing assertion evidence was accepted", replayed)
	}
	b.profiles.(*crossRunProfileResolver).RevokeControl("profile:A")
	post("A", "A", "A", route+"repair", strings.Replace(repair(nodes.Nodes[2].ID, "#later"), ":1", ":2", 1), false)
	post("A", "A", "A", route+"replay", version, false)
	if states["A"].dispatches.Load() != count+2 {
		t.Fatal("dispatch after revocation")
	}
}

func TestRunProgramRequiresIsolatedManagedOwner(t *testing.T) {
	h := newSelectedTabBrokerHarness(t)
	ctx := withBridgeContextCaller(context.Background(), selectedTabOwner)
	_, err := h.broker.PromoteTrace(ctx, h.entry.sessionID, PromoteRequest{})
	if !errors.Is(err, errRunProgram) {
		t.Fatal("attached tab could write a run program", err)
	}
}

func TestReplayRequiresAndResolvesAssertionText(t *testing.T) {
	action := visibleAssertion("#result")
	check := action.GetAssert()
	check.Mode = base.AssertionMode_ASSERTION_MODE_TEXT_EQUALS
	const placeholder = "{{@params/assertion_text_1}}"
	check.Expected = &common.JsonValue{Kind: &common.JsonValue_StringValue{StringValue: placeholder}}
	nodes := []*workflow.WorkflowNodeV2{{Id: "proof", Action: action}}
	if err := validateReplayParameters(nodes, nil); err == nil {
		t.Fatal("missing assertion input accepted")
	}
	params := map[string]string{"assertion_text_1": "Saved"}
	if err := validateReplayParameters(nodes, params); err != nil {
		t.Fatal(err)
	}
	i := state.NewInterpolator(state.New(nil, map[string]any{"assertion_text_1": "Saved"}, nil))
	snapshot := proto.Clone(action)
	got, _, err := interpolatePromotedAction(action, i)
	if err != nil || got.GetAssert().GetExpected().GetStringValue() != "Saved" || !proto.Equal(snapshot, action) {
		t.Fatal("assertion substitution did not preserve source", err)
	}
}
