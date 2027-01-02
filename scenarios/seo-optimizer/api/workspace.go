package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"

	"seo-optimizer-api/internal/planning"
	"seo-optimizer-api/internal/settings"
	"seo-optimizer-api/internal/strategy"
	"seo-optimizer-api/internal/workspace"
)

type workspaceAccess struct {
	auth          authn.Config
	trustedDevice bool
}

var workspaceAccessPolicy workspaceAccess

func accessPolicy(env func(string) string) (workspaceAccess, error) {
	cfg, err := authn.WithDesktopSessionFromEnvironment(env)
	if err != nil {
		return workspaceAccess{}, err
	}
	trusted := strings.TrimSpace(env("VROOLI_AUTH_LOCAL_TOKEN_FILE")) == "" && strings.TrimSpace(env("VROOLI_AUTH_MODE")) == "" && env("VROOLI_DESKTOP_MODE") != "true"
	return workspaceAccess{auth: cfg.WithOwnerSignIn("seo-optimizer"), trustedDevice: trusted}, nil
}

// Trusted-device access is a separate local workspace, never a verified
// person's delegation. A lock or explicit credential disables fallback.
func (a workspaceAccess) subject(r *http.Request) (string, bool) {
	if !apihttp.SameOriginOrNonBrowser(r) {
		return "", false
	}
	ctx := r.Context()
	claim := provenance.FromContext(ctx)
	if claim.IsAgent() || claim.VerificationStatus == provenance.VerificationInvalid || claim.VerificationStatus == provenance.VerificationUnavailable || len(r.Header.Values("X-Agent-Identity-Token")) > 0 {
		return "", false
	}
	local := authn.FromThisComputer(r)
	p, err := a.auth.Authenticate(ctx, r)
	if err != nil {
		failure, known := identity.FailureFromError(err)
		if a.trustedDevice && local && !authn.HasExplicitCredentials(r) && known && failure.Class == identity.FailureMissing {
			return "trusted-device", true
		}
		return "", false
	}
	if !authn.ProvenOwner(p, "seo-optimizer:write") || strings.TrimSpace(p.Subject) == "" {
		return "", false
	}
	// Signing in from the trusted workspace proves the operator for
	// delegation without moving their project. A forwarded request, a
	// packaged lock or an explicit API identity keeps its own binding.
	if a.trustedDevice && local && p.Source == identity.SourceScenarioAuthenticator &&
		!authn.HasExplicitCredentials(r) && len(r.CookiesNamed("vrooli_access_token")) == 1 {
		return "trusted-device", true
	}
	if p.Source == identity.SourcePersonalLocal {
		if !local {
			return "", false
		}
		// The verified desktop token rotates. The private workspace does not.
		return "trusted-device", true
	}
	return p.Subject, true
}

func workspaceActor(w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := workspaceAccessPolicy.subject(r)
	if !ok {
		workspaceJSON(w, 403, map[string]string{"error": "Open this workspace on your trusted computer or sign in as the installation owner."})
	}
	return actor, ok
}

func workspaceJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type invalidWorkspaceRecord struct{ error }

var errWorkspaceBody = errors.New("Send one JSON object with the expected fields and revision.")

func workspaceReply(w http.ResponseWriter, v any, err error) {
	if err == nil {
		workspaceJSON(w, 200, v)
		return
	}
	code, message := 500, "Could not access the project. Try again."
	var invalid invalidWorkspaceRecord
	switch {
	case errors.As(err, &invalid):
		code, message = 422, invalid.Error()
	case errors.Is(err, sql.ErrNoRows):
		code, message = 404, "This project or record is unavailable."
	case errors.Is(err, workspace.ErrInvalid), errors.Is(err, errWorkspaceBody), errors.Is(err, workspace.ErrRecord):
		code, message = 400, err.Error()
	case errors.Is(err, workspace.ErrConflict), errors.Is(err, workspace.ErrActive):
		code, message = 409, err.Error()
	case errors.Is(err, workspace.ErrExpired):
		code, message = 410, err.Error()
	default:
		log.Printf("workspace operation failed (%T)", err)
	}
	workspaceJSON(w, code, map[string]string{"error": message})
}
func workspaceInput(w http.ResponseWriter, r *http.Request, in any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, (4<<20)+1024))
	dec.DisallowUnknownFields()
	if dec.Decode(in) != nil || dec.Decode(new(any)) != io.EOF {
		return errWorkspaceBody
	}
	return nil
}

func registerWorkspaceRoutes(db *sql.DB, restricted bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	prepare := workspace.Migrate
	if restricted {
		prepare = workspace.CheckInstallation
	}
	if err := prepare(ctx, db); err != nil {
		log.Fatalf("workspace preparation failed: %v", err)
	}
	var err error
	workspaceAccessPolicy, err = accessPolicy(os.Getenv)
	if restricted {
		if err != nil || !workspaceAccessPolicy.auth.Enabled() {
			log.Fatal("restricted workspace requires configured authentication")
		}
		workspaceAccessPolicy.trustedDevice = false
	}
	if err != nil {
		log.Printf("workspace authentication configuration unavailable; access disabled")
	}
	workspaceRoutes(http.DefaultServeMux, db)
}
func workspaceRoutes(mux *http.ServeMux, db *sql.DB) {
	const path = "/api/v1/projects"
	const site = path + "/{id}"
	route := func(pattern string, fn func(http.ResponseWriter, *http.Request, string) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			actor, ok := workspaceActor(w, r)
			if !ok {
				return
			}
			v, err := fn(w, r, actor)
			workspaceReply(w, v, err)
		})
	}
	route("GET "+path, func(w http.ResponseWriter, r *http.Request, actor string) (any, error) {
		all, err := workspace.List(r.Context(), db, actor)
		if err != nil {
			return nil, err
		}
		out := map[string][]workspace.Project{"projects": {}, "deleted": {}}
		for _, p := range all {
			key := "projects"
			if p.DeletedAt != nil {
				key = "deleted"
			}
			out[key] = append(out[key], p)
		}
		return out, nil
	})
	route("POST "+path, func(w http.ResponseWriter, r *http.Request, actor string) (any, error) {
		var in struct{ Name, URL, Goal, Scenario string }
		if err := workspaceInput(w, r, &in); err != nil {
			return nil, err
		}
		return workspace.Create(r.Context(), db, actor, workspace.Project{Name: in.Name, URL: in.URL, Goal: in.Goal, Scenario: in.Scenario})
	})
	for pattern, action := range map[string]string{"PATCH " + site: "update", "DELETE " + site: "delete", "POST " + site + "/restore": "restore"} {
		route(pattern, func(w http.ResponseWriter, r *http.Request, actor string) (any, error) {
			var in workspace.Changes
			if err := workspaceInput(w, r, &in); err != nil {
				return nil, err
			}
			if in.Revision <= 0 || action != "update" && (in.Name != nil || in.URL != nil || in.Goal != nil) {
				return nil, errWorkspaceBody
			}
			return workspace.Change(r.Context(), db, actor, r.PathValue("id"), action, in, settings.Revoke)
		})
	}
	for _, suffix := range []string{"", "/activity", "/export"} {
		route("GET "+site+suffix, func(w http.ResponseWriter, r *http.Request, actor string) (any, error) {
			ctx := r.Context()
			tx, p, err := workspace.Begin(ctx, db, actor, r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			defer tx.Rollback()
			out := map[string]any{"project": p}
			if suffix != "/activity" {
				out["records"], err = workspace.ListRecords(ctx, tx, p)
				if err != nil {
					return nil, err
				}
			}
			if suffix != "" {
				out["events"], err = workspace.Events(ctx, tx, p, suffix == "/export")
				if err != nil {
					return nil, err
				}
			}
			if suffix == "/export" {
				out["history"], err = workspace.History(ctx, tx, p)
				if err != nil {
					return nil, err
				}
				out["execution"], err = workspace.ExecutionHistory(ctx, tx, p)
				if err != nil {
					return nil, err
				}
				out["schemaVersion"] = 1
				out["exportedAt"] = time.Now().UTC()
				w.Header().Set("Content-Disposition", `attachment; filename="seo-`+p.ID+`.json"`)
			}
			return out, tx.Commit()
		})
	}
	for _, method := range []string{"PUT", "DELETE"} {
		route(method+" "+site+"/records/{kind}/{key}", func(w http.ResponseWriter, r *http.Request, actor string) (any, error) {
			kind, key := r.PathValue("kind"), r.PathValue("key")
			// Client documents are observations and drafts, never authoritative
			// integration, measurement, policy or execution receipts.
			switch kind {
			case "capture", "measurement", "settings", "execution", "review", "batch", "receipt", "policy":
				return nil, sql.ErrNoRows
			}
			var in struct {
				Revision *int64          `json:"revision"`
				Data     json.RawMessage `json:"data"`
			}
			if workspaceInput(w, r, &in) != nil || in.Revision == nil || *in.Revision < 0 {
				return nil, errWorkspaceBody
			}
			ctx := r.Context()
			tx, p, err := workspace.Begin(ctx, db, actor, r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			defer tx.Rollback()
			if method == "PUT" {
				if kind == "planning" && key == "board" {
					err = planning.Validate(in.Data)
				} else {
					err = strategy.ValidateRecord(p, kind, key, in.Data)
				}
				if err != nil {
					return nil, invalidWorkspaceRecord{err}
				}
			}
			save := workspace.Put
			if method == "DELETE" {
				save = workspace.Remove
			}
			result, err := save(ctx, tx, p, workspace.Record{Kind: kind, Key: key, Data: in.Data, Revision: *in.Revision})
			if err != nil {
				return nil, err
			}
			return result, tx.Commit()
		})
	}
}
