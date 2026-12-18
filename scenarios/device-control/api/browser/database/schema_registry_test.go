package database

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSchemaRegistryHasStableDomainOrderAndSources(t *testing.T) {
	var statements []string
	for _, provider := range SchemaProviders() {
		statements = append(statements, provider.Schema())
	}
	require.NotEmpty(t, statements)
	if !strings.Contains(statements[0], "CREATE TABLE IF NOT EXISTS projects") {
		t.Fatal("core schema must create projects before dependent domains")
	}
	if !strings.Contains(statements[0], "CREATE TABLE IF NOT EXISTS project_assets") {
		t.Fatal("core schema must create project_assets for file-tree and sync consumers")
	}
	if !strings.Contains(statements[len(statements)-1], "CREATE TRIGGER IF NOT EXISTS") {
		t.Fatal("lifecycle schema must install updated_at triggers after tables")
	}
}

func TestSchemaProvidersExposeCompleteEmbeddedSQL(t *testing.T) {
	providers := SchemaProviders()
	for index, provider := range providers {
		schema := provider.Schema()
		if strings.Contains(schema, "package ") || strings.Contains(schema, "//go:embed") {
			t.Fatalf("embedded %d provider returned Go source instead of SQL", index)
		}
		if !strings.Contains(schema, "CREATE TABLE") && !strings.Contains(schema, "CREATE TRIGGER") {
			t.Fatalf("embedded %d provider contains no executable schema", index)
		}
	}
}

func TestRecordingSchemaUsesUnifiedJournalAndPreservesLegacyTable(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	for _, table := range []string{"recording_sessions", "timeline_entries"} {
		exists, err := db.tableExists(ctx, table)
		if err != nil {
			t.Fatalf("check %s table: %v", table, err)
		}
		if !exists {
			t.Fatalf("fresh schema is missing %s table", table)
		}
	}
	if exists, err := db.tableExists(ctx, "recording_actions"); err != nil {
		t.Fatalf("check retired recording_actions table: %v", err)
	} else if exists {
		t.Fatal("fresh schema must not create the retired recording_actions table")
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE recording_actions (id TEXT PRIMARY KEY, payload TEXT)`); err != nil {
		t.Fatalf("create legacy fixture: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO recording_actions (id, payload) VALUES ('kept', 'history')`); err != nil {
		t.Fatalf("insert legacy fixture: %v", err)
	}
	if err := db.EnsureSchemas(); err != nil {
		t.Fatalf("reapply current schema: %v", err)
	}
	var payload string
	if err := db.GetContext(ctx, &payload, `SELECT payload FROM recording_actions WHERE id = 'kept'`); err != nil || payload != "history" {
		t.Fatalf("legacy table row after schema ensure = %q, err %v", payload, err)
	}
}

func TestFreshDatabaseContainsRunAnalysisWithoutRetiredServices(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	for _, table := range []string{"credit_usage", "operation_log", "monetization_usage_outbox", "schedules", "ux_execution_metrics", "ux_interaction_traces", "ux_cursor_paths"} {
		exists, err := db.tableExists(ctx, table)
		require.NoError(t, err)
		require.False(t, exists, "retired table %s", table)
	}
	exists, err := db.tableExists(ctx, "browser_run_analysis")
	require.NoError(t, err)
	require.True(t, exists)
}
