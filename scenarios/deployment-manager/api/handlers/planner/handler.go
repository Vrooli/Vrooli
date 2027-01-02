package planner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"deployment-manager/internal/releasefiles"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	repocontract "github.com/vrooli/repo-contract-go"
)

type plan struct {
	Version              string   `json:"version"`
	Previous             string   `json:"previous,omitempty"`
	Devices              []Device `json:"devices"`
	InventoryUnavailable bool     `json:"inventory_unavailable,omitempty"`
	HistoryUnavailable   bool     `json:"history_unavailable,omitempty"`
}

func Handler(db shared.DBTX) http.HandlerFunc {
	return handle(db, manifestVersion, inventory)
}

func handle(db shared.DBTX, readVersion func(string) (string, error), readInventory func(context.Context) ([]Device, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		app := mux.Vars(r)["app"]
		version, err := readVersion(app)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"message": "Couldn’t read this app’s manifest. Check the workspace and try again."})
			return
		}
		result := plan{Version: version}
		err = db.QueryRowContext(r.Context(), `SELECT v.version FROM published_versions v
 JOIN profiles p ON p.id=v.profile_id WHERE p.scenario=?
 ORDER BY v.published_at DESC, v.id DESC LIMIT 1`, app).Scan(&result.Previous)
		result.HistoryUnavailable = err != nil && !errors.Is(err, sql.ErrNoRows)
		result.Devices, err = readInventory(r.Context())
		result.InventoryUnavailable = err != nil
		json.NewEncoder(w).Encode(result)
	}
}

// The service version is a starting point for a release, not a claim that
// this version was ever published. Never use the manifest schema version.
func manifestVersion(app string) (string, error) {
	repo, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return "", err
	}
	contract, err := repocontract.LoadDefault(repo)
	if err != nil {
		return "", err
	}
	path, err := contract.ScenarioFile(repo, app, "service")
	if err != nil {
		return "", err
	}
	f, err := releasefiles.Open(repo, path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var manifest struct {
		Service struct{ Name, Version string }
	}
	if err = json.NewDecoder(io.LimitReader(f, 2<<20)).Decode(&manifest); err != nil {
		return "", err
	}
	if manifest.Service.Name != app {
		return "", errors.New("manifest app mismatch")
	}
	return manifest.Service.Version, nil
}
