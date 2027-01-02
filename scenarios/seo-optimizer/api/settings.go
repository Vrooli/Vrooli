package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"seo-optimizer-api/internal/execution"
	"seo-optimizer-api/internal/settings"
	"seo-optimizer-api/internal/workspace"
)

type settingsView struct {
	Account         settings.Account `json:"account"`
	AccountRevision int64            `json:"accountRevision"`
	Policy          settings.Policy  `json:"policy"`
	PolicyRevision  int64            `json:"policyRevision"`
}

type settingsChange struct {
	Revision int64             `json:"revision"`
	Account  *settings.Account `json:"account"`
	Policy   *settings.Policy  `json:"policy"`
}

func registerSettingsRoutes(db *sql.DB) {
	http.HandleFunc("/api/v1/settings", settingsHandler(db))
}

func settingsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := workspaceActor(w, r)
		if !ok {
			return
		}
		ctx := r.Context()
		id := r.URL.Query().Get("project")
		fail := func(status int, message string) { workspaceJSON(w, status, map[string]string{"error": message}) }
		switch r.Method {
		case http.MethodGet:
			view, err := readSettings(ctx, db, actor, id)
			workspaceReply(w, view, err)
		case http.MethodPut:
			var change settingsChange
			r.Body = http.MaxBytesReader(w, r.Body, 16384)
			if workspaceInput(w, r, &change) != nil || (change.Policy == nil) == (change.Account == nil) || change.Revision < 0 {
				fail(400, "Send either account or site settings and a revision.")
				return
			}
			var err error
			if a := change.Account; a != nil {
				a.Name = strings.TrimSpace(a.Name)
				if err = a.Validate(); err != nil {
					fail(400, err.Error())
					return
				}
				if a.Preferred != "" {
					tx, _, err := workspace.Begin(ctx, db, actor, a.Preferred)
					if err != nil {
						fail(400, "Choose an available site.")
						return
					}
					_ = tx.Rollback()
				}
				data, _ := json.Marshal(a)
				_, err = workspace.PutSettings(ctx, db, actor, data, change.Revision)
			} else {
				if id == "" {
					fail(400, "Choose a site.")
					return
				}
				if err = change.Policy.Validate(); err != nil {
					fail(400, err.Error())
					return
				}
				err = writePolicy(ctx, db, actor, id, change.Revision, *change.Policy)
			}
			workspaceReply(w, map[string]bool{"saved": err == nil}, err)
		case http.MethodPost:
			// A health check never starts a peer or shares project data.
			peer := r.URL.Query().Get("check")
			if !settings.IsIntegration(peer) || peer == "search-console" {
				fail(400, "Choose a local integration.")
				return
			}
			tx, p, err := workspace.Begin(ctx, db, actor, id)
			if err != nil {
				workspaceReply(w, nil, err)
				return
			}
			err = settings.Allows(ctx, tx, p, peer)
			_ = tx.Rollback()
			if err != nil {
				fail(403, "Review access before checking this service.")
				return
			}
			ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			base, err := discovery.ResolveScenarioURLDefault(ctx, peer)
			if err != nil || !settingsHealth(ctx, base) {
				fail(503, "Service unavailable. Check that it is running and try again.")
				return
			}
			workspaceJSON(w, 200, map[string]bool{"reachable": true})
		default:
			fail(405, "Unsupported method")
		}
	}
}

func readSettings(ctx context.Context, db *sql.DB, actor, id string) (settingsView, error) {
	view := settingsView{Account: settings.DefaultAccount(), Policy: settings.DefaultPolicy()}
	a, err := workspace.GetSettings(ctx, db, actor)
	if err == nil {
		if err = json.Unmarshal(a.Data, &view.Account); err != nil {
			return view, err
		}
		view.AccountRevision = a.Revision
	} else if !errors.Is(err, sql.ErrNoRows) {
		return view, err
	}
	if id == "" {
		return view, nil
	}
	tx, p, err := workspace.Begin(ctx, db, actor, id)
	if err != nil {
		return view, err
	}
	defer tx.Rollback()
	view.Policy, view.PolicyRevision, err = settings.ReadPolicy(ctx, tx, p)
	return view, err
}

func writePolicy(ctx context.Context, db *sql.DB, actor, id string, revision int64, next settings.Policy) error {
	tx, p, err := workspace.Begin(ctx, db, actor, id)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	prior, current, err := settings.ReadPolicy(ctx, tx, p)
	if err != nil {
		return err
	}
	if revision != current {
		return workspace.ErrConflict
	}
	if next.Grant != prior.Grant || !slices.Equal(next.Disabled, prior.Disabled) || next.Exposure != prior.Exposure {
		active, err := execution.Active(ctx, tx, p)
		if err != nil {
			return err
		}
		if active {
			return workspace.ErrActive
		}
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	_, err = workspace.Put(ctx, tx, p, workspace.Record{Kind: "settings", Key: "policy", Revision: revision, Data: data})
	if err != nil {
		return err
	}
	return tx.Commit()
}

func settingsHealth(ctx context.Context, base string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/health", nil)
	if err != nil {
		return false
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
