package builds

import (
	"deployment-manager/internal/authz"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScopedPause(t *testing.T) {
	now := time.Now().UTC()
	h := Handler{dir: t.TempDir()}
	data, _ := json.Marshal(now.Add(time.Hour))
	if err := storage.WriteFileAtomic(filepath.Join(h.dir, "pauses", "demo", "docs"), data, 0600); err != nil {
		t.Fatal(err)
	}
	active, err := h.pauses("demo", now)
	if err != nil || len(active) != 1 {
		t.Fatal(active, err)
	}
	for _, when := range []struct {
		app string
		at  time.Time
	}{{"other", now}, {"demo", now.Add(time.Hour)}} {
		if paused, err := h.pauses(when.app, when.at); err != nil || len(paused) > 0 {
			t.Fatal(paused, err)
		}
	}
}

func TestReviewDecision(t *testing.T) {
	h := Handler{dir: t.TempDir()}
	router := mux.NewRouter()
	h.RegisterReview(router)
	now := time.Now()
	build := Build{ID: uuid.NewString(), Scenario: "demo", Commit: "abc", FinishedAt: &now, Platforms: []string{"linux"}, Tracks: []BuildTrack{{ID: "linux", State: "completed", Artifacts: []Artifact{{Path: "file"}}}, {ID: "test-genie", State: "failed", JobID: "suite"}}}
	if err := h.save(build); err != nil {
		t.Fatal(err)
	}
	path := route + "/" + build.ID + "/review"
	call := func(method, url, body string, human bool, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		if human {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{authz.WriteCapability, authz.ReadCapability}}))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", url, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	saved, err := h.Get(build.ID)
	if err != nil {
		t.Fatal(err)
	}
	decision := fmt.Sprintf(`{"review":"candidate","digest":%q,"accepted":true}`, saved.Digest)
	call("POST", path, decision, false, 403)
	call("POST", path, strings.Replace(decision, "true", "false", 1), true, 409)
	call("POST", path, `{"review":"candidate","digest":"old","accepted":true}`, true, 409)
	var result struct{ Key string }
	if err := json.Unmarshal([]byte(call("POST", path, decision, true, 200)), &result); err != nil {
		t.Fatal(err)
	}
	url := path + "/" + result.Key
	original := call("GET", url, "", true, 200)
	scoped := strings.Replace(decision, "{", `{"platforms":["linux"],`, 1)
	call("POST", path, scoped, true, 200)
	call("POST", path, strings.Replace(scoped, `["linux"]`, "[]", 1), true, 400)
	call("POST", path, strings.Replace(scoped, "linux", "windows", 1), true, 409)
	call("POST", path, decision, true, 200)
	if got := call("GET", url, "", true, 200); got != original || !strings.Contains(got, "operator") || !strings.Contains(got, "suite") {
		t.Fatal(got)
	}
	call("GET", strings.Replace(url, build.ID, uuid.NewString(), 1), "", true, 404)
	build.Tracks[0].Artifacts = nil
	if _, ready := reviewable(build); ready {
		t.Fatal("Allowed a missing artifact")
	}
	if err := h.save(build); err != nil {
		t.Fatal(err)
	}
	call("POST", path, decision, true, 409)
}

func TestSeparateDesktopDecision(t *testing.T) {
	now := time.Now()
	h := Handler{dir: t.TempDir()}
	run := Build{ID: uuid.NewString(), Scenario: "demo", Commit: "abc", FinishedAt: &now, Platforms: []string{"windows", "linux", "ios"}, Gaps: []string{"windows", "ios"}, Tracks: []BuildTrack{
		{ID: "windows", State: "failed"},
		{ID: "ios", State: "failed"},
		{ID: "linux", State: "completed", Artifacts: []Artifact{{Path: "demo.AppImage"}}},
		{ID: "test-genie", State: "completed", JobID: "tg", Steps: []Step{{"unit", "completed"}}},
	}}
	if err := h.save(run); err != nil {
		t.Fatal(err)
	}
	saved, err := h.Get(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scope []string
		want  bool
	}{
		{nil, false}, {[]string{}, false}, {[]string{"windows"}, false}, {[]string{"ios"}, false}, {[]string{"macos"}, false}, {[]string{"linux", "linux"}, false}, {[]string{"linux"}, true},
	} {
		w := httptest.NewRecorder()
		got, ok := h.reviewBuild(w, run.ID, reviewInput{Digest: saved.Digest, Platforms: tc.scope})
		if ok != tc.want || ok && len(got.Platforms) != 3 {
			t.Errorf("scope %v: allowed %t, original plan %v", tc.scope, ok, got.Platforms)
		}
	}
	run.Tracks[3].State = "failed"
	if err := h.save(run); err != nil {
		t.Fatal(err)
	}
	updated, err := h.Get(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := h.reviewBuild(httptest.NewRecorder(), run.ID, reviewInput{Digest: updated.Digest, Platforms: []string{"linux"}}); ok {
		t.Fatal("ignored shared suite failure")
	}
}
