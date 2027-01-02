package builds

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/internal/authz"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

func TestEmulatorRequiresHumanAndExplicitSelection(t *testing.T) {
	h := NewIsolatedHandler(t.TempDir(), nil)
	now := time.Now()
	hash := strings.Repeat("a", 64)
	device := "emulator-avd-" + strings.Repeat("a", 32)
	run := Build{ID: uuid.NewString(), Scenario: "example", Version: "1.0", FinishedAt: &now, Devices: map[string][]string{"android": {device}}, Gaps: []string{"android"}, Tracks: []BuildTrack{{ID: "android", State: "completed", JobID: "android-debug:" + hash, Artifacts: []Artifact{{SHA256: hash}}}}}
	if err := h.save(run); err != nil {
		t.Fatal(err)
	}
	available := false
	owner := emulatorOwner{available: func(context.Context, string) bool { return available }, check: func(context.Context, deployments.EmulatorCheck) (deployments.EmulatorResult, error) {
		t.Fatal("unexpected dispatch")
		return deployments.EmulatorResult{}, nil
	}}
	call := func(q emulatorInput, human bool, code int) Build { return checkCall(t, h, run, &owner, q, human, code) }
	confirm := emulatorInput{device, hash, "confirm-temporary-test"}
	refresh := emulatorInput{device, hash, "refresh"}
	call(confirm, false, 403)
	call(confirm, true, 409)
	available = true
	call(refresh, true, 409)
	call(emulatorInput{device, hash, "start"}, true, 400)
	call(emulatorInput{device, strings.Repeat("b", 64), confirm.Action}, true, 409)
	call(emulatorInput{"other", hash, confirm.Action}, true, 409)
	owner.check = func(_ context.Context, q deployments.EmulatorCheck) (deployments.EmulatorResult, error) {
		if q != (deployments.EmulatorCheck{BuildID: run.ID, Scenario: run.Scenario, Version: run.Version, Hash: hash, Device: device}) {
			t.Fatal("lost scope")
		}
		return deployments.EmulatorResult{}, errors.New("offline")
	}
	call(confirm, true, 502)
	owner.check = func(_ context.Context, q deployments.EmulatorCheck) (deployments.EmulatorResult, error) {
		if q.RunID == "" {
			return deployments.EmulatorResult{State: "running", RunID: "matrix-1"}, nil
		}
		if q.RunID != "matrix-1" {
			t.Fatal("wrong run")
		}
		return deployments.EmulatorResult{State: "completed", RunID: q.RunID, Passed: true}, nil
	}
	pending := call(confirm, true, 200)
	if len(pending.Gaps) != 1 || pending.Tracks[0].EmulatorRuns[device] != "matrix-1" {
		t.Fatal("missing pending run")
	}
	available = false
	updated := call(refresh, true, 200)
	if len(updated.Gaps) != 0 || updated.Tracks[0].Reports[0].RunID != "matrix-1" {
		t.Fatal("missing verified result")
	}
	call(confirm, true, 409)
}

func checkCall(t *testing.T, h *Handler, run Build, owner *emulatorOwner, q emulatorInput, human bool, code int) Build {
	t.Helper()
	payload, _ := json.Marshal(q)
	req := mux.SetURLVars(httptest.NewRequest("POST", route+"/"+run.ID+"/emulator", strings.NewReader(string(payload))), map[string]string{"id": run.ID})
	if human {
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{authz.WriteCapability}}))
	}
	w := httptest.NewRecorder()
	h.runEmulator(w, req, *owner)
	if w.Code != code {
		t.Fatalf("got %d, want %d, %s", w.Code, code, w.Body)
	}
	var updated Build
	if code == 200 && json.Unmarshal(w.Body.Bytes(), &updated) != nil {
		t.Fatal("missing build")
	}
	return updated
}
