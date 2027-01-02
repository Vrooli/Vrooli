package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/google/uuid"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/handlers/builds"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
)

// Use an empty managed inventory, independent of the real public HTTPS probe.
// A disposable profile must never acquire an actual machine.
type emptyInventory struct{}

func (emptyInventory) ListScenarioDeployments(context.Context, string) ([]deployments.CloudDeploymentOption, error) {
	return []deployments.CloudDeploymentOption{}, nil
}
func mountDeploymentBrowser(t *testing.T, router *mux.Router, db *sql.DB) {
	t.Helper()
	inventory := deployments.NewCloudDeploymentsHandler(deployments.CloudInventory{Reader: emptyInventory{}}, nil)
	router.HandleFunc("/api/v1/cloud/deployments", inventory.List).Methods(http.MethodGet)
	// The UI server normally handles these read-only discovery links.
	router.HandleFunc("/embedded/{owner:scenario-to-cloud|compute-manager|scenario-to-desktop|tunnel-manager}/external-url", func(w http.ResponseWriter, r *http.Request) {
		owner := mux.Vars(r)["owner"]
		address, err := discovery.ResolveExternalURL(r.Context(), owner, r.Host)
		if err != nil {
			http.Error(w, "owner unavailable", 503)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"scenario": owner, "url": address})
	}).Methods("GET")
	runs := builds.NewIsolatedHandler(t.TempDir(), recordProducer)
	if os.Getenv("NASHIRA_BROWSER_LIVE_LINUX") == "1" {
		// TestStreetBrowser points the production coordinator at temporary storage.
		runs = builds.NewHandler()
		if path := os.Getenv("NASHIRA_BROWSER_RESUME"); path != "" {
			runs = resumeBrowserRun(t, path, runs)
		}
	}
	registerDeploymentRoutes(streetRoutes(router), db, authn.Config{}, runs, nil)
}

// Exercise real coordination, polling and release review with controlled
// producer events. There are no upload, signing or store credentials here.
func recordProducer(ctx context.Context, run builds.Build, track builds.BuildTrack, report func(builds.BuildTrack)) {
	stages := []string{"plan", "bundle", "preflight", "generate", "build"}
	suite := track.ID == "test-genie"
	if suite {
		stages = []string{"structure", "unit", "integration"}
	}
	track.Steps = nil
	for _, stage := range stages {
		track.Steps = append(track.Steps, builds.Step{ID: stage, State: "queued"})
	}

	track.State = "running"
	track.JobID = run.ID + "-" + track.ID
	for i := range track.Steps {
		track.Steps[i].State = "running"
		report(track)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(1100+len(track.ID)*140) * time.Millisecond):
		}
		track.Steps[i].State = "completed"
	}
	track.State = "completed"
	if suite {
		track.State = "failed"
		track.Steps[2].State = "failed"
		track.Message = "Integration · Sign-in failed"
	} else {
		track.Target = map[string]string{"linux": "linux-amd64", "windows": "win-amd64", "macos": "mac-arm64"}[track.ID]
		track.Artifacts = []builds.Artifact{{Path: "private/" + run.Scenario + "/" + track.ID}}
	}
	report(track)
}

// Reproduce an interruption in temporary storage. Only a previously issued
// Test Genie receipt may be followed. No worker can submit a new job here.
func resumeBrowserRun(t *testing.T, path string, owner *builds.Handler) *builds.Handler {
	t.Helper()
	data, err := os.ReadFile(path)
	var run builds.Build
	if err != nil || json.Unmarshal(data, &run) != nil || uuid.Validate(run.ID) != nil || run.Scenario != "web-console" || len(run.Tracks) != 2 {
		t.Fatal("expected a private Web Console browser record")
	}
	suite := &run.Tracks[1]
	if run.Tracks[0].State != "completed" || suite.ID != "test-genie" || suite.JobID == "" {
		t.Fatal("expected finished package and suite ID")
	}
	run.FinishedAt = nil
	suite.State = "running"
	dir := t.TempDir()
	data, err = json.Marshal(run)
	if err != nil || os.WriteFile(filepath.Join(dir, run.ID+".build.json"), data, 0600) != nil {
		t.Fatal("could not seed isolated build checkpoint")
	}
	return builds.NewIsolatedHandler(dir, func(ctx context.Context, plan builds.Build, track builds.BuildTrack, report func(builds.BuildTrack)) {
		if track.ID == "test-genie" && track.JobID == suite.JobID {
			owner.TestGenie(ctx, plan, report)
		}
	})
}
