package main

import (
	"context"
	"crypto/sha512"
	"database/sql"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/mux"
	updatehttp "landing-page-business-suite-api/handlers/delivery"
	"landing-page-business-suite-api/internal/delivery"
)

// A real desktop trial client reads the owner's YAML, downloads, verifies,
// launches a failing child, reopens its working copy and receives a repair.
func TestTrialDesktopCrashAndRepair(t *testing.T) {
	shell := "../../scenario-to-desktop/templates/vanilla"
	if _, err := os.Stat(filepath.Join(shell, "node_modules/.bin/tsx")); err != nil {
		t.Skip("install the desktop template development tools for the consumer contract")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db := setupTestDB(t)
	payload := map[string]string{
		"1.0.0": "stable",
		"1.1.0": "#!/bin/sh\nexit 17\n",
		"1.1.1": `#!/bin/sh
exec "$TRIAL_TSX" "$TRIAL_CLIENT" ready "$0" "$@"
`,
	}
	userData := t.TempDir()
	for version, script := range payload {
		file := filepath.Join(userData, version)
		if err := os.WriteFile(file, []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		payload[version] = file
	}
	script, err := filepath.Abs("testdata/trial-client.cjs")
	if err != nil {
		t.Fatal(err)
	}
	exerciseDesktopTrial(t, ctx, db, payload, func(server, mode string) {
		cmd := exec.CommandContext(ctx, "node_modules/.bin/tsx", script, server, userData, mode)
		cmd.Dir = shell
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", mode, err, out)
		}
	})
}

func exerciseDesktopTrial(t *testing.T, ctx context.Context, db *sql.DB, payload map[string]string, launch func(string, string)) {
	const bundle = "trial-desktop"
	if _, err := db.Exec("INSERT INTO download_apps(bundle_key,app_key,name) VALUES($1,'demo','Demo')", bundle); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	hashes := map[string]string{}
	for _, version := range []string{"1.0.0", "1.1.0", "1.1.1"} {
		file, err := os.Open(payload[version])
		if err != nil {
			t.Fatal(err)
		}
		hash := sha512.New()
		size, err := io.Copy(hash, file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		hashes[version] = base64.StdEncoding.EncodeToString(hash.Sum(nil))
		var id int64
		if err := db.QueryRow(`INSERT INTO download_artifacts(bundle_key,app_key,bucket,object_key,platform,release_id,release_version,sha256,sha512,original_filename,size_bytes)
 VALUES($1,'demo','bucket',$2::text,'linux','release',$2::text,'checksum',$3,'Demo.AppImage',$4) RETURNING id`, bundle, version, hashes[version], size).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids[version] = id
	}
	catalog := delivery.NewCatalogService(db)
	if _, err := catalog.PromoteChannel(ctx, delivery.ChannelPromotionRequest{BundleKey: bundle, AppKey: "demo", VariantKey: "default", ArtifactIDs: map[string]int64{"linux": ids["1.0.0"]}}); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		router.ServeHTTP(w, r)
		t.Logf("%s %s in %s", r.Method, r.URL.Path, time.Since(start))
	}))
	defer server.Close()
	deps := updateDependencies(&mockBundleKeyProvider{key: bundle}, nil)
	deps.Trials = catalog
	artifacts := delivery.NewService(db)
	files := &mockUpdateArtifactResolver{GetArtifactFn: artifacts.GetArtifact, PresignGetArtifactFn: func(_ context.Context, _ string, a delivery.Artifact) (string, error) {
		return server.URL + "/files/" + a.ReleaseVersion, nil
	}}
	router.HandleFunc("/updates/{app_key}/{channel}/trial", updatehttp.TrialSignal(deps)).Methods("POST")
	router.HandleFunc("/updates/{app_key}/{channel}/{file}", updatehttp.UpdateFile(deps, catalog, files)).Methods("GET")
	router.HandleFunc("/files/{version}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, payload[mux.Vars(r)["version"]])
	})
	read := delivery.TrialRequest{App: "demo", Platform: "linux"}
	for _, step := range []struct {
		action, version, mode, state string
		previous                     int64
	}{{"start", "1.1.0", "crash", "stopped", 0}, {"repair", "1.1.1", "repair", "ready", ids["1.1.0"]}} {
		change := read
		change.ReleaseID = "release"
		change.Revision = 1
		change.Compatibility = "compatible"
		change.Action = step.action
		change.Version = step.version
		change.SHA512 = hashes[step.version]
		change.ExpectedID = step.previous
		if _, _, err := catalog.Trial(ctx, bundle, change, nil); err != nil {
			t.Fatal(err)
		}
		launch(server.URL+"/updates/demo/stable", step.mode)
		status, _, err := catalog.Trial(ctx, bundle, read, nil)
		if err != nil || status.State != step.state || status.Admitted != 1 || (step.mode == "crash" && (status.Failed != 1 || status.Opened != 0)) || (step.mode == "repair" && (status.Opened != 1 || status.Failed != 0)) {
			t.Fatal(status, err)
		}
		t.Logf("%s version %s, admitted %d, opened %d, failed %d", status.State, status.Version, status.Admitted, status.Opened, status.Failed)
	}
}
