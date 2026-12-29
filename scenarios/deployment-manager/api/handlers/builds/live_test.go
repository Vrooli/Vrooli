package builds

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Exercise the real local packager separately from the browser's controlled
// producer sequence. This starts a private, unsigned build only.
func TestPrivateLinuxPackage(t *testing.T) {
	if os.Getenv("NASHIRA_BUILD_WEB_CONSOLE") != "1" {
		t.Skip("set NASHIRA_BUILD_WEB_CONSOLE=1 to build a private Web Console installer")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
	defer cancel()
	plan := Build{ID: uuid.NewString(), Scenario: "web-console", Version: "0.0.1", StartedAt: time.Now().UTC()}
	var latest BuildTrack
	desktopBuild(ctx, plan, BuildTrack{ID: "linux", State: "queued"}, func(track BuildTrack) {
		if latest.State != track.State || latest.Message != track.Message || latest.JobID != track.JobID {
			t.Log(track.JobID, track.State, track.Message)
		}
		latest = track
	})
	if latest.State != "completed" || len(latest.Artifacts) != 1 || latest.Artifacts[0].Path == "" {
		t.Fatalf("no completed package: %+v", latest)
	}
	t.Log("private installer", latest.Artifacts[0].Path)
	if path := os.Getenv("NASHIRA_SAVE_BUILD_RECORD"); path != "" {
		plan.Platforms = []string{"linux"}
		plan.Tracks = []BuildTrack{latest}
		plan.finish()
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err = json.NewEncoder(file).Encode(plan); err != nil {
			t.Fatal(err)
		}
	}
}

// Reattach only to an explicitly supplied Test Genie receipt. A failed
// verdict is valid evidence if all phase results arrived.
func TestFollowExistingSuite(t *testing.T) {
	id, scenario := os.Getenv("NASHIRA_EXISTING_RUN"), os.Getenv("NASHIRA_EXISTING_APP")
	if id == "" || scenario == "" {
		t.Skip("set NASHIRA_EXISTING_APP and NASHIRA_EXISTING_RUN to follow an existing suite")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Minute)
	defer cancel()
	plan := Build{Scenario: scenario, Tracks: []BuildTrack{{ID: "test-genie", Name: "Test Genie", Owner: "Test Genie", State: "running", JobID: id}}}
	h := NewIsolatedHandler(t.TempDir(), nil)
	var final BuildTrack
	h.TestGenie(ctx, plan, func(track BuildTrack) {
		if track.JobID != id {
			t.Fatalf("unexpected subscription: %q", track.JobID)
		}
		if final.Message != track.Message {
			t.Log(track.Message, track.PhaseIndex, track.PhaseTotal)
		}
		final = track
	})
	if len(final.Steps) == 0 || (final.State != "completed" && final.State != "failed") {
		t.Fatalf("missing durable verdict: %+v", final)
	}
	for _, step := range final.Steps {
		if active(step.State) {
			t.Fatalf("phase %s did not finish", step.ID)
		}
	}
	record, err := json.Marshal(final)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("Receipt", string(record))
}

func TestIsolatedAppImage(t *testing.T) {
	path := os.Getenv("NASHIRA_PRIVATE_IMAGE")
	record := os.Getenv("NASHIRA_BUILD_RECORD")
	if path == "" || record == "" {
		t.Skip("provide NASHIRA_PRIVATE_IMAGE and NASHIRA_BUILD_RECORD for offline launch")
	}
	var run Build
	raw, err := os.ReadFile(record)
	if err != nil || json.Unmarshal(raw, &run) != nil {
		t.Fatal("expected a private build receipt")
	}
	track := run.completedTrack("linux")
	if run.Scenario != "web-console" || track == nil || track.Target != "linux-amd64" {
		t.Fatal("not a Web Console Linux package")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	artifact := track.Artifacts[0]
	if artifact.Bytes > 0 && artifact.Bytes != info.Size() {
		t.Fatal("size mismatch")
	}
	if err := verifyLaunch(t.Context(), f, info.Size(), artifact.SHA256, run.Version); err != nil {
		t.Fatal(err)
	}
	t.Log(run.ID, artifact.SHA256, info.Size(), run.Version)
}

func TestMobilePreview(t *testing.T) {
	platform := os.Getenv("NASHIRA_MOBILE_PREVIEW")
	if platform != "ios" && platform != "android" {
		t.Skip("set NASHIRA_MOBILE_PREVIEW to ios or android for a private build")
	}
	plan := Build{ID: uuid.NewString(), Scenario: "web-console", Version: "0.0.1", StartedAt: time.Now().UTC()}
	var result BuildTrack
	h := NewIsolatedHandler(t.TempDir(), nil)
	h.execute(t.Context(), plan, BuildTrack{ID: platform, Name: labels[platform]}, func(track BuildTrack) { result = track; t.Log(track.State, track.Message) })
	if platform == "ios" {
		if result.JobID == "" || len(result.Steps) < 2 || result.Steps[1].State != "completed" {
			t.Fatal("no Xcode project")
		}
		t.Log("Private Xcode project", result.JobID)
	} else if result.State != "completed" || len(result.Artifacts) != 1 {
		t.Fatal("no debug Android package")
	} else {
		t.Log(result.Artifacts[0])
	}
}
