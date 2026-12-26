package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	schema "github.com/vrooli/scenarios/api-library/api/internal/api"
	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func postgresRepositoryForTest(t *testing.T) Repository {
	t.Helper()
	pool := testutil.OpenPostgresTestDB(t, schema.Schema())
	return New(database.NewFromPrimary(pool))
}

func TestCatalogRepositoryPersistsSearchableArrays(t *testing.T) {
	repo := postgresRepositoryForTest(t)
	ctx := context.Background()
	item := CatalogAPI{
		ID: uuid.NewString(), Name: "Firecrawl Research Connector", Provider: "Firecrawl",
		Description: "Web scraping and web search for research", BaseURL: "https://api.example.test",
		DocumentationURL: "https://docs.example.test", Category: "web-research", Status: "active",
		AuthType: "api_key", Tags: []string{"mcp", "research"}, Capabilities: []string{"scrape", "search"},
		Version: "v1", SourceURL: "https://example.test/source",
	}
	if _, _, err := repo.CreateAPI(ctx, item); err != nil {
		t.Fatalf("create API: %v", err)
	}
	got, err := repo.API(ctx, item.ID)
	if err != nil || got.Tags[0] != "mcp" || got.Capabilities[1] != "search" {
		t.Fatalf("API arrays = tags %v capabilities %v err=%v", got.Tags, got.Capabilities, err)
	}

	hits, err := repo.FullTextSearch(ctx, SearchQuery{Query: "web scraping", Limit: 10, Categories: []string{"web-research"}})
	if err != nil || len(hits) != 1 || hits[0].ID != item.ID {
		t.Fatalf("full-text search = %#v, %v", hits, err)
	}
	items, err := repo.ExportAPIs(ctx)
	if err != nil || len(items) != 1 || items[0].Tags[1] != "research" {
		t.Fatalf("export arrays = %#v, %v", items, err)
	}

	categories, err := repo.CategoryCounts(ctx)
	if err != nil || len(categories) != 1 || categories[0].Name != "web-research" || categories[0].Count != 1 {
		t.Fatalf("category counts = %#v, %v", categories, err)
	}
	tags, err := repo.TagCounts(ctx)
	if err != nil || len(tags) != 2 {
		t.Fatalf("tag counts = %#v, %v", tags, err)
	}

	updated, err := repo.UpdateTags(ctx, item.ID, []string{"web", "scraping"})
	if err != nil || len(updated.Tags) != 2 || updated.Tags[0] != "web" {
		t.Fatalf("updated tags = %#v, %v", updated, err)
	}
	listed, err := repo.ListAPIs(ctx, "web-research", "active")
	if err != nil || len(listed) != 1 || listed[0].ID != item.ID {
		t.Fatalf("filtered APIs = %#v, %v", listed, err)
	}
}
