package builds

import (
	"deployment-manager/internal/authz"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOfflineLaunchConfirmation(t *testing.T) {
	h := Handler{dir: t.TempDir()}
	now := time.Now()
	hash := strings.Repeat("a", 64)
	run := Build{ID: uuid.NewString(), Scenario: "web-console", Devices: map[string][]string{"linux": {"local"}}, Gaps: []string{"linux"}, Tracks: []BuildTrack{{ID: "linux", Target: "linux-amd64", JobID: "verified", State: "completed", Artifacts: []Artifact{{Path: "Aquila.AppImage", SHA256: hash}}}}}
	save := func() {
		t.Helper()
		if err := h.save(run); err != nil {
			t.Fatal(err)
		}
	}
	save()
	var calls int
	var failure error
	call := func(device, digest string, human bool, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"action":"confirm-offline-launch","device":%q,"sha256":%q}`, device, digest)
		r := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(body)), map[string]string{"id": run.ID})
		if human {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{authz.ReadCapability, authz.WriteCapability}}))
		}
		w := httptest.NewRecorder()
		h.checkLaunch(w, r, func(_ *http.Request, _ Build, track *BuildTrack) error {
			calls++
			if track.JobID != "verified" {
				t.Fatal(track)
			}
			return failure
		})
		if w.Code != want {
			t.Fatalf("expected %d got %d: %s", want, w.Code, w.Body.String())
		}
	}
	call("local", hash, true, 409)
	run.FinishedAt = &now
	save()
	call("local", hash, false, 403)
	call("other", hash, true, 400)
	call("local", strings.Repeat("b", 64), true, 409)
	h.checking.Store("local", true)
	call("local", hash, true, 409)
	h.checking.Delete("local")
	if calls != 0 {
		t.Fatal("launched without matching confirmation")
	}
	failure = errLaunchAccess
	call("local", hash, true, 403)
	failure = errors.New("offline check unavailable")
	call("local", hash, true, 503)
	failure = nil
	call("local", hash, true, 200)
	call("local", hash, true, 200)
	got, err := h.Get(run.ID)
	if err != nil || calls != 3 || len(got.Gaps) != 0 || len(got.Tracks[0].Reports) != 1 {
		t.Fatal(calls, got, err)
	}
	report := got.Tracks[0].Reports[0]
	if !report.Passed || report.Method != "offline-launch" || report.Reporter == "" || report.SHA256 != hash {
		t.Fatal(report)
	}
}

func TestOfflineLaunchRejectsChangedBytes(t *testing.T) {
	err := verifyLaunch(t.Context(), strings.NewReader("changed"), 7, strings.Repeat("a", 64), "1.0")
	if err == nil || err.Error() != "installer bytes changed" {
		t.Fatal(err)
	}
}
