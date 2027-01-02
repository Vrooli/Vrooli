package builds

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

	"deployment-manager/internal/authz"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

func finish(t *testing.T, h *Handler, id string) Build {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		run, err := h.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if run.FinishedAt != nil {
			return run
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no final build receipt")
	return Build{}
}

func TestParallelBuildAdmissionCancellationAndGaps(t *testing.T) {
	began := make(chan string, 4)
	h := NewIsolatedHandler(t.TempDir(), func(ctx context.Context, b Build, track BuildTrack, report func(BuildTrack)) {
		track.State = "running"
		report(track)
		began <- track.ID
		<-ctx.Done()
		track.State = "cancelled"
		report(track)
	})
	router := mux.NewRouter()
	h.RegisterRoutes(router)
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, cancel := range h.active {
			cancel()
		}
	}()
	send := func(path, body string, auth bool, code int) Build {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		if auth {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Subject: "operator", Kind: identity.ActorHuman, Verified: true, Scopes: []string{authz.WriteCapability, authz.ReadCapability}}))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("got %d, want %d, %s", w.Code, code, w.Body)
		}
		var run Build
		if err := json.Unmarshal(w.Body.Bytes(), &run); err != nil {
			t.Fatal(err)
		}
		return run
	}
	const plan = `{"scenario":"deployment-manager","version":"1.2.3","platforms":["linux","windows"],"devices":{}}`
	send(route, plan, false, 403)
	send(route, strings.Replace(plan, "windows", "linux", 1), true, 400)
	send(route, strings.Replace(plan, "1.2.3", "../../x", 1), true, 400)
	send(route, plan+`{}`, true, 400)
	run := send(route, plan, true, 202)
	if len(run.Tracks[0].Steps) != 5 || run.Tracks[0].Steps[4] != (Step{"build", "queued"}) {
		t.Fatalf("missing desktop build plan: %+v", run.Tracks[0])
	}
	for range 3 {
		select {
		case <-began:
		case <-time.After(2 * time.Second):
			t.Fatal("tracks did not start in parallel")
		}
	}
	if repeat := send(route, plan, true, 200); repeat.ID != run.ID || len(repeat.Tracks) != 3 {
		t.Fatal("duplicate run")
	}
	send(route, strings.Replace(plan, "1.2.3", "2.3.4", 1), true, 409)
	send(route+"/"+run.ID+"/cancel", "{}", false, 403)
	send(route+"/"+run.ID+"/cancel", "{}", true, 202)
	got := finish(t, h, run.ID)
	if len(got.Gaps) != 2 || got.Commit == "" {
		t.Fatalf("missing provenance: %+v", got)
	}
	for _, track := range got.Tracks {
		if track.State != "cancelled" {
			t.Fatalf("not cancelled: %+v", track)
		}
	}
}

func TestResumeOnlyInspectableJobs(t *testing.T) {
	run := Build{ID: uuid.NewString(), StartedAt: time.Now(), Devices: map[string][]string{"linux": {"local"}}, Tracks: []BuildTrack{
		{ID: "linux", JobID: "job", State: "running"}, {ID: "test-genie", State: "running"}, {ID: "android", State: "completed"},
	}}
	h := NewIsolatedHandler(t.TempDir(), func(ctx context.Context, plan Build, track BuildTrack, report func(BuildTrack)) {
		if track.ID != "linux" || track.JobID != "job" {
			t.Errorf("replayed %s", track.ID)
		}
		track.State = "completed"
		report(track)
	})
	if err := h.save(run); err != nil {
		t.Fatal(err)
	}
	h.recoverRuns()
	got := finish(t, h, run.ID)
	if got.Tracks[0].State != "completed" || got.Tracks[1].State != "unknown" || got.Tracks[2].State != "completed" || !slices.Contains(got.Gaps, "linux") {
		t.Fatalf("unsafe recovery: %+v", got)
	}
}

func TestApplePreparationRequiresActualExport(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readiness":
			fmt.Fprint(w, `{"rungs":[{"id":"macos-build-host","state":"ready"},{"id":"signing-reference","state":"unavailable"}]}`)
		case "/generate":
			var q map[string]any
			if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
				t.Error(err)
			}
			json.NewEncoder(w).Encode(map[string]any{"source_ref": q["source_ref"], "app_name": "deployment-manager", "version_name": "1.2.3", "project_path": "/private/abc"})
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	}))
	defer s.Close()
	var result BuildTrack
	runApple(t.Context(), s.URL+"/", Build{Scenario: "deployment-manager", Version: "1.2.3"}, BuildTrack{Steps: make([]Step, 4)}, func(track BuildTrack) { result = track })
	if result.State != "failed" || len(result.Artifacts) > 0 || result.JobID != "abc" || result.Steps[2].State != "completed" || result.Steps[3].State != "failed" {
		t.Fatalf("bad result %+v", result)
	}
}

func TestManualReportRequiresSelectedDeviceAndMatchingBytes(t *testing.T) {
	h := NewIsolatedHandler(t.TempDir(), nil)
	router := mux.NewRouter()
	h.RegisterRoutes(router)
	now := time.Now()
	hash := strings.Repeat("c", 64)
	b := Build{ID: uuid.NewString(), FinishedAt: &now, Devices: map[string][]string{"linux": {"first", "second"}}, Gaps: []string{"linux"}, Tracks: []BuildTrack{{ID: "linux", State: "completed", Artifacts: []Artifact{{SHA256: hash}}}}}
	if err := h.save(b); err != nil {
		t.Fatal(err)
	}
	report := func(device, digest string, passed bool, code int) Build {
		t.Helper()
		body := fmt.Sprintf(`{"device":%q,"sha256":%q,"passed":%t}`, device, digest, passed)
		req := httptest.NewRequest("POST", route+"/"+b.ID+"/devices/linux", strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{authz.WriteCapability}}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("status %d, want %d, %s", w.Code, code, w.Body)
		}
		var result Build
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	report("first", strings.Repeat("b", 64), true, 409)
	report("extra", hash, true, 409)
	a := report("first", hash, true, 200)
	if len(a.Gaps) != 1 {
		t.Fatal("unreported result counted as passed")
	}
	report("first", hash, false, 409)
	z := report("second", hash, true, 200)
	if len(z.Gaps) != 0 || a.Digest == z.Digest || len(z.Tracks[0].Reports) != 2 {
		t.Fatal("device reports were not bound to the snapshot")
	}
}
