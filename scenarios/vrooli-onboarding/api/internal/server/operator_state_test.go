package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	operatorstatev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestOperatorStateRoundTripIsAtomicAndDoesNotNeedDatabase(t *testing.T) {
	oldPath, oldNow := installation.SettingsPath, installation.Now
	t.Cleanup(func() { installation.SettingsPath, installation.Now = oldPath, oldNow })
	path := filepath.Join(t.TempDir(), "operator-state.json")
	installation.SettingsPath = func() (string, error) { return path, nil }
	installation.Now = func() time.Time { return time.Date(2026, 7, 29, 0, 0, 0, 0, time.UTC) }
	srv := New(fakecomputer.Auth())
	w := doOperatorStateGet(t, srv)
	if w.Code != http.StatusOK {
		t.Fatalf("GET = %d: %s", w.Code, w.Body.String())
	}
	w = doOperatorStatePatch(t, srv, `{"apps":{"example":{"mode":"when_needed"}}}`, "apps")
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH = %d: %s", w.Code, w.Body.String())
	}
	w = doOperatorStateGet(t, srv)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"example"`) {
		t.Fatalf("round trip = %d: %s", w.Code, w.Body.String())
	}
}

func TestOperatorStateRejectsInvalidSafeguardConfigBeforeWrite(t *testing.T) {
	oldPath := installation.SettingsPath
	t.Cleanup(func() { installation.SettingsPath = oldPath })
	installation.SettingsPath = func() (string, error) { return filepath.Join(t.TempDir(), "operator-state.json"), nil }
	srv := New(fakecomputer.Auth())
	w := doOperatorStatePatch(t, srv, `{"host_safeguards":{"remote_desktop_access":{"opted_in":true,"config":{"experience":"not-a-real-experience"}}}}`, "host_safeguards")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid config status = %d, want %d: %s", w.Code, http.StatusBadRequest, w.Body.String())
	}
}

func doOperatorStateGet(t *testing.T, srv *Server) *httptest.ResponseRecorder {
	t.Helper()
	return fakecomputer.Do(t, srv, http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/GetOperatorState", `{"target":"local"}`)
}

func doOperatorStatePatch(t *testing.T, srv *Server, state string, paths ...string) *httptest.ResponseRecorder {
	t.Helper()
	var value json.RawMessage = []byte(state)
	body, err := json.Marshal(map[string]any{
		"target":     "local",
		"state":      value,
		"updateMask": strings.Join(paths, ","),
	})
	if err != nil {
		t.Fatal(err)
	}
	return fakecomputer.Do(t, srv, http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState", string(body))
}

func operatorStateFromResponse(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var envelope struct {
		State map[string]any `json:"state"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.State
}

func TestOperatorStateMaskLeavesUnmaskedFieldsUntouched(t *testing.T) {
	oldPath := installation.SettingsPath
	t.Cleanup(func() { installation.SettingsPath = oldPath })
	path := filepath.Join(t.TempDir(), "operator-state.json")
	installation.SettingsPath = func() (string, error) { return path, nil }
	testutil.Write(t, path, `{"version":"1.0.0","updated_at":"2026-07-29T00:00:00Z","trust_posture":"shared","apps":{"alpha":{"mode":"put_away"},"beta":{"mode":"always_on"}}}`)

	srv := New(fakecomputer.Auth())
	before := operatorStateFromResponse(t, doOperatorStateGet(t, srv).Body.Bytes())
	patched := doOperatorStatePatch(t, srv, `{"apps":{"alpha":{"mode":"always_on"}}}`, "apps")
	if patched.Code != http.StatusOK {
		t.Fatalf("masked patch = %d: %s", patched.Code, patched.Body.String())
	}
	after := operatorStateFromResponse(t, patched.Body.Bytes())
	if before["trustPosture"] != after["trustPosture"] {
		t.Fatalf("unmasked trust_posture changed: before=%v after=%v", before["trustPosture"], after["trustPosture"])
	}
	scenarios := after["apps"].(map[string]any)
	if scenarios["alpha"].(map[string]any)["mode"] != "always_on" || scenarios["beta"].(map[string]any)["mode"] != "always_on" {
		t.Fatalf("masked scenario merge lost a field: %#v", scenarios)
	}
}

func TestAPIPatchPreservesSharedOperatorStateFields(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","updated_at":"2026-08-11T00:00:00Z","trust_posture":"shared","resources":{"postgres":{"enabled":false}}}`)
	w := doOperatorStatePatch(t, New(fakecomputer.Auth()), `{"apps":{"demo":{"mode":"always_on"}}}`, "apps.demo.mode")
	if w.Code != http.StatusOK {
		t.Fatalf("patch = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, preserved := range []string{`"trustPosture":"shared"`, `"postgres":{"enabled":false}`, `"mode":"always_on"`} {
		if !strings.Contains(body, preserved) {
			t.Fatalf("shared state lost %s: %s", preserved, body)
		}
	}
}

func TestV2OperatorStateRejectsStaleConcurrentPatch(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	const revision = "2026-08-11T00:00:00Z"
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","updated_at":"`+revision+`","apps":{"demo":{"mode":"always_on"}}}`)
	first := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState", `{"target":"local","state":{"apps":{"demo":{"mode":"put_away"}}},"updateMask":"apps","expectedRevision":"`+revision+`"}`)
	if first.Code != http.StatusOK {
		t.Fatalf("first patch = %d: %s", first.Code, first.Body.String())
	}
	stale := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState", `{"target":"local","state":{"apps":{"other":{"mode":"always_on"}}},"updateMask":"apps","expectedRevision":"`+revision+`"}`)
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale patch = %d: %s", stale.Code, stale.Body.String())
	}
	state := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/GetOperatorState", `{"target":"local"}`)
	if state.Code != http.StatusOK || !strings.Contains(state.Body.String(), `"mode":"put_away"`) || strings.Contains(state.Body.String(), `"other"`) {
		t.Fatalf("stale patch changed accepted state = %d: %s", state.Code, state.Body.String())
	}
}

func TestV2ScenarioChoiceReloadsAndRebasesAgainstCurrentRevision(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	const initialRevision = "2026-11-21T23:53:08.240626093Z"
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.3.0","updated_at":"`+initialRevision+`","apps":{"hello-python":{"mode":"always_on"}}}`)

	get := func() *operatorstatev1.GetOperatorStateResponse {
		t.Helper()
		response := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/GetOperatorState", `{"target":"local"}`)
		var state operatorstatev1.GetOperatorStateResponse
		if response.Code != http.StatusOK || protojson.Unmarshal(response.Body.Bytes(), &state) != nil {
			t.Fatalf("operator state read = %d: %s", response.Code, response.Body.String())
		}
		return &state
	}
	initial := get()
	if initial.GetState().GetApps()["hello-python"].GetMode() != "always_on" || initial.GetState().GetUpdatedAt() != initialRevision {
		t.Fatalf("initial reloaded state = %+v", initial.GetState())
	}

	// A new server instance models the API process restart while reusing the
	// same durable operator-state file.
	restarted := get()
	if restarted.GetState().GetApps()["hello-python"].GetMode() != "always_on" || restarted.GetState().GetUpdatedAt() != initialRevision {
		t.Fatalf("state after API restart = %+v", restarted.GetState())
	}

	// Another owner write makes the browser's original revision stale. The
	// strict CAS must reject it; an explicit reload/rebase then succeeds.
	concurrent := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState", `{"target":"local","state":{"resources":{"postgres":{"enabled":true}}},"updateMask":"resources","expectedRevision":"`+initialRevision+`"}`)
	if concurrent.Code != http.StatusOK {
		t.Fatalf("concurrent owner patch = %d: %s", concurrent.Code, concurrent.Body.String())
	}
	stale := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState", `{"target":"local","state":{"apps":{"hello-python":{"mode":"put_away"}}},"updateMask":"apps","expectedRevision":"`+initialRevision+`"}`)
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale scenario patch = %d: %s; want conflict", stale.Code, stale.Body.String())
	}

	latest := get()
	latestRevision := latest.GetState().GetUpdatedAt()
	if latestRevision == "" || latestRevision == initialRevision {
		t.Fatalf("latest revision = %q, initial=%q", latestRevision, initialRevision)
	}
	rebased := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState", `{"target":"local","state":{"apps":{"hello-python":{"mode":"put_away"}}},"updateMask":"apps","expectedRevision":"`+latestRevision+`"}`)
	if rebased.Code != http.StatusOK {
		t.Fatalf("rebased scenario patch = %d: %s", rebased.Code, rebased.Body.String())
	}
	final := get().GetState()
	if final.GetApps()["hello-python"].GetMode() != "put_away" || !final.GetResources()["postgres"].GetEnabled() {
		t.Fatalf("rebased state lost the intended values: %v", final)
	}
}

func keptOnFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	t.Setenv("BUNDLE_ROOT", "")
	for name, manifest := range map[string]string{
		"base":    `{"service":{"name":"base","system_required":true}}`,
		"writer":  `{"service":{"name":"writer"},"dependencies":{"resources":{"postgres":{"enabled":true,"required":true},"redis":{"enabled":true,"required":false}},"scenarios":{"speller":{"enabled":true,"required":true}}}}`,
		"speller": `{"service":{"name":"speller"}}`,
		"sleeper": `{"service":{"name":"sleeper"}}`,
	} {
		testutil.Write(t, filepath.Join(root, "scenarios", name, ".vrooli", "service.json"), manifest)
	}
	for _, name := range []string{"postgres", "redis"} {
		testutil.Write(t, filepath.Join(root, "resources", name, "resource.json"), `{"name":"`+name+`"}`)
	}
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","apps":{"writer":{"mode":"always_on"},"sleeper":{"mode":"when_needed"}}}`)
	return root
}

func TestALockedScenarioCannotGetAnotherMode(t *testing.T) {
	keptOnFixture(t)
	for _, mode := range []string{"put_away", "when_needed"} {
		response := doOperatorStatePatch(t, New(fakecomputer.Auth()), `{"apps":{"base":{"mode":"`+mode+`"}}}`, "apps.base.mode")
		if response.Code == http.StatusOK {
			t.Errorf("a locked scenario was set to %s: %s", mode, response.Body.String())
		}
	}
}
