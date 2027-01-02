package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCatalogRepositoryLifecycleQueries(t *testing.T) {
	repo := postgresRepositoryForTest(t)
	ctx := context.Background()
	id := uuid.NewString()
	item := CatalogAPI{
		ID: id, Name: "Lifecycle API", Provider: "Example", Description: "Lifecycle test search",
		Category: "research", Status: "active", AuthType: "none", Tags: []string{"one", "two"},
		Capabilities: []string{"search"}, Version: "v1",
	}
	if _, _, err := repo.CreateAPI(ctx, item); err != nil {
		t.Fatalf("create API: %v", err)
	}

	if err := repo.MarkConfigured(ctx, id, "development", "test configuration"); err != nil {
		t.Fatalf("mark configured: %v", err)
	}
	configured, err := repo.ConfiguredAPIs(ctx)
	if err != nil || len(configured) != 1 || configured[0].ID != id || configured[0].ConfigurationDate == nil {
		t.Fatalf("configured APIs = %#v, %v", configured, err)
	}

	if _, err := repo.CreateNote(ctx, CatalogNote{ID: uuid.NewString(), APIID: id, Content: "reviewed", Type: "tip", CreatedBy: "test"}); err != nil {
		t.Fatalf("create note: %v", err)
	}
	notes, err := repo.Notes(ctx, id)
	if err != nil || len(notes) != 1 || notes[0].Content != "reviewed" || notes[0].CreatedBy != "test" {
		t.Fatalf("notes = %#v, %v", notes, err)
	}

	if _, err := repo.db.ExecContext(ctx, `INSERT INTO endpoints(id,api_id,path,method,rate_limit_requests,rate_limit_period) VALUES($1,$2,'/search','GET',10,'minute')`, uuid.NewString(), id); err != nil {
		t.Fatalf("insert endpoint: %v", err)
	}
	rows, err := repo.APIEndpoints(ctx, id)
	if err != nil {
		t.Fatalf("list endpoints: %v", err)
	}
	defer rows.Close()
	var endpointID, path, method string
	var requests int
	var period string
	var requestSchema, responseSchema, authDetails sql.NullString
	var requiresAuth bool
	var created, updated time.Time
	if !rows.Next() || rows.Scan(&endpointID, &path, &method, new(sql.NullString), &requests, &period, &requestSchema, &responseSchema, &requiresAuth, &authDetails, &created, &updated) != nil || path != "/search" || method != "GET" || requests != 10 {
		t.Fatal("endpoint query did not preserve endpoint metadata")
	}

	if _, err := repo.db.ExecContext(ctx, `INSERT INTO pricing_tiers(api_id,name,price_per_request) VALUES($1,'free',0.01)`, id); err != nil {
		t.Fatalf("insert pricing: %v", err)
	}
	comparison, err := repo.CompareAPIs(ctx, []string{id})
	if err != nil || len(comparison) != 1 {
		t.Fatalf("comparison = %#v, %v", comparison, err)
	}
	var values map[string]any
	if err := json.Unmarshal(comparison[0].Values, &values); err != nil || values["category"] != "research" {
		t.Fatalf("comparison values = %s, %v", comparison[0].Values, err)
	}

	when := time.Now().UTC().Truncate(time.Second)
	if err := repo.TrackUsage(ctx, id, "user-1", 4, 1.5, 1, when); err != nil {
		t.Fatalf("track usage: %v", err)
	}
	analytics, err := repo.Analytics(ctx, id, when.Add(-time.Hour))
	if err != nil || len(analytics) != 2 || analytics[0].Requests != 4 || analytics[0].Errors != 1 || analytics[0].Users != 1 {
		t.Fatalf("analytics = %#v, %v", analytics, err)
	}

	status, err := repo.UpdateStatus(ctx, id, "deprecated", nil)
	if err != nil || status.ID != id || status.Status != "deprecated" {
		t.Fatalf("updated status = %#v, %v", status, err)
	}
	if _, err := repo.db.ExecContext(ctx, `INSERT INTO api_versions(api_id,version) VALUES($1,'v2')`, id); err != nil {
		t.Fatalf("seed version history: %v", err)
	}
	if err := repo.TrackAPIVersion(ctx, id, "v2", "new search contract", true); err != nil {
		t.Fatalf("track API version: %v", err)
	}
	version, err := repo.db.QueryContext(ctx, `SELECT version FROM apis WHERE id=$1`, id)
	if err != nil {
		t.Fatalf("read tracked version: %v", err)
	}
	defer version.Close()
	if !version.Next() {
		t.Fatal("tracked API version missing")
	}
	var current string
	if err := version.Scan(&current); err != nil || current != "v2" {
		t.Fatalf("current API version = %q, %v", current, err)
	}
	versions, err := repo.APIVersions(ctx, id)
	if err != nil {
		t.Fatalf("list API versions: %v", err)
	}
	defer versions.Close()
	if !versions.Next() {
		t.Fatal("API version history row missing")
	}
	var versionID, summary string
	var breaking bool
	var versionCreated time.Time
	if err := versions.Scan(&versionID, &current, &summary, &breaking, &versionCreated); err != nil || current != "v2" || summary != "new search contract" || !breaking {
		t.Fatalf("API version history = %q, %q, %t, %v", current, summary, breaking, err)
	}
}
