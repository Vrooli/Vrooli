// Package settings owns installation defaults, portable library copies and
// the service connections for account checks, compute planning and pairing.
package settings

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"prose-studio/internal/access"
	"prose-studio/internal/module"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/browsersession"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/packages/monetization-go/accountview"
)

func Schema() string {
	return `CREATE TABLE IF NOT EXISTS studio_preferences (
 owner TEXT PRIMARY KEY, revision INTEGER NOT NULL, body TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS studio_restores (
 owner TEXT NOT NULL, key TEXT NOT NULL, digest TEXT NOT NULL, PRIMARY KEY(owner,key));`
}

func endpoint(method, path, summary string) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: "settings_" + strings.ToLower(method) + "_" + path, Method: method, Path: "/api/v1/settings/" + path, Summary: summary, Description: summary, Category: "settings", RESTException: module.BrowserContract(method, "Private installation settings for the browser.")}
}

var Endpoints = []module.EndpointDescriptor{
	endpoint("GET", "defaults", "Read versioned writing and training defaults"),
	endpoint("PUT", "defaults", "Save defaults if the revision still matches"),
	endpoint("GET", "integration", "Check an integration and find its management page"),
	endpoint("GET", "accounts", "Read linked business accounts"),
	endpoint("GET", "entitlement", "Verify the linked customer and signed Compute Manager allowance"),
	endpoint("GET", "usage", "Verify membership and read selected account usage"),
	endpoint("GET", "backup", "Export an installation library copy"),
	endpoint("POST", "restore-preview", "Validate a portable copy against the library schema without saving changes"),
	endpoint("POST", "restore", "Restore independent copies in one transaction"),
}

type service struct {
	db             *sql.DB
	auth           authn.Config
	accountSession accountview.Reader
}

func Module(db *sql.DB) module.Module {
	cfg, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err == nil {
		cfg = cfg.WithOwnerSignIn("prose-studio")
	}
	s := service{db, cfg, accountview.NewReader()}
	return module.Module{Name: "settings", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		for _, e := range Endpoints {
			router.HandleFunc(e.Path, s.handle).Methods(e.Method)
		}
		if err != nil {
			return
		}
		relay := s.relay(discovery.ResolveScenarioURLDefault)
		for _, path := range relay.Paths() {
			router.Handle(path, relay).Methods("POST")
		}
		router.PathPrefix(browsersession.DoorPath).Handler(browsersession.NewDoor(cfg, "compute-manager:write"))
	}}
}

func (s service) permitted(r *http.Request, capability string) bool {
	return access.Permitted(s.auth, r, capability)
}

func decode(w http.ResponseWriter, r *http.Request, n int64, dst any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, n))
	d.DisallowUnknownFields()
	d.UseNumber()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("invalid input")
	}
	return nil
}
func failure(w http.ResponseWriter, status int, msg string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
func (s service) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	scope := "prose-studio:read"
	if r.Method != "GET" {
		scope = "prose-studio:write"
	}
	if !s.permitted(r, scope) {
		failure(w, 403, "Open Settings on this computer or sign in as the installation owner.")
		return
	}
	if r.Method != "GET" && strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		failure(w, 415, "Expected a JSON request.")
		return
	}
	switch strings.TrimPrefix(r.URL.Path, "/api/v1/settings/") {
	case "defaults":
		s.defaults(w, r)
	case "integration":
		integration(w, r)
	case "accounts", "usage", "entitlement":
		s.accounts(w, r)
	case "backup", "restore", "restore-preview":
		s.backup(w, r)
	}
}

type preferences struct {
	Revision       int64  `json:"revision"`
	Voice          string `json:"voice"`
	Situation      string `json:"situation"`
	TrainingTarget string `json:"trainingTarget"`
	TrainingReview string `json:"trainingReview"`
}

func (s service) defaults(w http.ResponseWriter, r *http.Request) {
	p := preferences{TrainingTarget: "local", TrainingReview: "manual"}
	ctx := r.Context()
	if r.Method == "GET" {
		var raw string
		err := s.db.QueryRowContext(ctx, "SELECT body FROM studio_preferences WHERE owner='local'").Scan(&raw)
		if err != sql.ErrNoRows && (err != nil || json.Unmarshal([]byte(raw), &p) != nil) {
			failure(w, 500, "Defaults could not be loaded.")
			return
		}
	} else {
		p.Revision = -1
		if decode(w, r, 4096, &p) != nil || !p.valid() {
			failure(w, 400, "Check the writing and training choices.")
			return
		}
		p.Revision++
		raw, _ := json.Marshal(p)
		result, err := s.db.ExecContext(ctx, `INSERT INTO studio_preferences(owner,revision,body)
 SELECT 'local',?,? WHERE ?=1 OR EXISTS(SELECT 1 FROM studio_preferences WHERE owner='local')
 ON CONFLICT(owner) DO UPDATE SET revision=excluded.revision,body=excluded.body WHERE studio_preferences.revision=excluded.revision-1`, p.Revision, string(raw), p.Revision)
		if err != nil {
			failure(w, 500, "Defaults could not be saved.")
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			failure(w, 409, "Defaults changed in another window. Reload before saving.")
			return
		}
	}
	_ = json.NewEncoder(w).Encode(p)
}

func (p preferences) valid() bool {
	target := p.TrainingTarget == "local" || p.TrainingTarget == "ask"
	review := p.TrainingReview == "manual" || p.TrainingReview == "after-build"
	return target && review && p.Revision >= 0 && p.Revision < 1<<53 && len(p.Voice) <= 255 && len(p.Situation) <= 255
}
