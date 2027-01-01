package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/authn"
	"seo-optimizer-api/internal/measurement"
	"seo-optimizer-api/internal/results"
	"seo-optimizer-api/internal/settings"
	"seo-optimizer-api/internal/workspace"
)

type resultsAPI struct {
	restricted bool
	db         *sql.DB
	grant      results.Grant
	client     *http.Client
}

func registerResultsRoutes(db *sql.DB, dataDir string, restricted bool) {
	api := resultsAPI{
		restricted: restricted,
		db:         db,
		grant: results.Grant{
			ProjectID: os.Getenv("SEO_GSC_PROJECT_ID"),
			Property:  os.Getenv("SEO_GSC_PROPERTY"),
			Token:     os.Getenv("SEO_GSC_ACCESS_TOKEN"),
		},
		client: &http.Client{
			Timeout:       25 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	for _, action := range []string{"summary", "provider", "import", "collect"} {
		http.HandleFunc("/api/measurement/"+action, api.handle)
	}
	if restricted {
		return
	}
	sink := measurement.NewFileAlertSink(filepath.Join(dataDir, "measurement", "alerts.jsonl"))
	http.HandleFunc("/api/measurement/check-url", measurementCheckURL(sink, os.Getenv("SEO_MONITOR_HOSTS")))
}

func (a resultsAPI) handle(w http.ResponseWriter, r *http.Request) {
	fail := func(message string, code int) { workspaceJSON(w, code, map[string]string{"error": message}) }
	action := filepath.Base(r.URL.Path)
	write := action == "import" || action == "collect"
	if (write && r.Method != http.MethodPost) || (!write && r.Method != http.MethodGet) {
		fail("Method not allowed", 405)
		return
	}
	actor, ok := workspaceActor(w, r)
	if !ok {
		return
	}
	var req struct {
		DesktopProperty string `json:"desktopProperty"`
		CSV             string `json:"csv"`
		ProjectRevision int64  `json:"projectRevision"`
		Revision        int64  `json:"revision"`
		Preview         bool   `json:"preview"`
	}
	if write && workspaceInput(w, r, &req) != nil {
		fail("Send a JSON request under 4 MiB", 400)
		return
	}
	ctx := r.Context()
	id := r.URL.Query().Get("project")
	tx, p, err := workspace.Begin(ctx, a.db, actor, id)
	if err != nil {
		fail("Choose an active project", 404)
		return
	}
	defer tx.Rollback()
	if write && req.ProjectRevision != p.Revision {
		fail("The project changed. Refresh and retry", 409)
		return
	}
	respond := func(value any) { workspaceJSON(w, http.StatusOK, value) }
	desktop := !a.restricted && actor == "trusted-device" && authn.FromThisComputer(r) && a.grant == (results.Grant{})
	if action == "provider" {
		state := "unavailable"
		if desktop {
			state = results.DesktopStatus()
		}
		respond(map[string]any{"configured": a.grant.Allows(id, p.URL), "desktop": state, "properties": results.Properties(p.URL), "allowed": settings.Allows(ctx, tx, p, "search-console") == nil})
		return
	}
	var incoming results.Report
	if action == "collect" {
		if settings.Allows(ctx, tx, p, "search-console") != nil {
			fail("Enable Search Console in Settings to read this project", 403)
			return
		}
		// Release the row lock during network I/O and re-check scope before saving.
		tx.Rollback()
		if req.DesktopProperty != "" {
			if !desktop {
				fail("Use the trusted desktop to read its Google account", 403)
				return
			}
			incoming, err = results.DesktopCollect(ctx, p.URL, req.DesktopProperty, time.Now())
		} else {
			incoming, err = a.grant.Collect(ctx, a.client, id, p.URL, time.Now())
		}
		if err != nil {
			fail(err.Error(), 502)
			return
		}
		tx, p, err = workspace.Begin(ctx, a.db, actor, id)
		if err != nil {
			fail("Project unavailable", 409)
			return
		}
		defer tx.Rollback()
		if p.Revision != req.ProjectRevision || p.URL != incoming.URL || settings.Allows(ctx, tx, p, "search-console") != nil {
			fail("Project or permissions changed. Refresh and retry", 409)
			return
		}
	}
	if action == "import" {
		incoming, err = results.CSV(p.URL, req.CSV, time.Now())
		if err != nil {
			fail(err.Error(), 400)
			return
		}
	}
	if len(p.Properties) == 0 {
		fail("Add a website to this project first", 400)
		return
	}
	key := "daily-" + p.Properties[0].ID
	record, err := workspace.Get(ctx, tx, p, "measurement", key)
	var report results.Report
	if errors.Is(err, sql.ErrNoRows) {
		record = workspace.Record{Kind: "measurement", Key: key}
		report = results.Report{URL: p.URL, Days: []results.Day{}}
		record.Data, _ = json.Marshal(report)
	} else if err != nil || json.Unmarshal(record.Data, &report) != nil {
		fail("Cannot read archived results", 500)
		return
	}
	if !write {
		respond(record)
		return
	}
	if req.Revision != record.Revision {
		fail("Results changed. Refresh and retry", 409)
		return
	}
	merged, err := report.Merge(incoming)
	if err != nil {
		fail(err.Error(), 409)
		return
	}
	record.Data, err = json.Marshal(merged)
	if err != nil || len(record.Data) > 4<<20 {
		fail("Report too large. Import daily totals or a smaller date range", 413)
		return
	}
	receipt := map[string]any{"first": incoming.Days[0].Date, "last": incoming.Days[len(incoming.Days)-1].Date, "days": len(incoming.Days), "replaced": len(report.Days) + len(incoming.Days) - len(merged.Days)}
	if !req.Preview {
		if _, err = workspace.Put(ctx, tx, p, record); err != nil || tx.Commit() != nil {
			fail("Could not save results. Refresh and retry", 409)
			return
		}
	}
	respond(receipt)
}
