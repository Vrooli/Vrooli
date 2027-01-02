package database

import (
	"database/sql"
	"strings"
	"testing"
)

func TestUpgradePopulatedBrowserExecutionHistory(t *testing.T) {
	pool, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if _, err := pool.Exec("PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	providers := SchemaProviders()
	for _, domain := range providers {
		old := strings.Replace(domain.Schema(), "adhoc_project_id TEXT REFERENCES projects(id) ON DELETE CASCADE,", "", 1)
		if _, err := pool.Exec(old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec("INSERT INTO workflows (id,name,folder_path,version) VALUES ('w','original','/tmp/case',1); INSERT INTO executions (id,workflow_id,status,started_at) VALUES('e','w','completed',CURRENT_TIMESTAMP)"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Initialize(pool); err != nil {
			t.Fatalf("initialize %d: %v", i, err)
		}
	}
	var count int
	if err := pool.QueryRow("SELECT count(*) FROM executions WHERE id='e' AND adhoc_project_id IS NULL AND status='completed'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("old execution lost: %d, %v", count, err)
	}
	if _, err := pool.Exec("UPDATE executions SET adhoc_project_id='missing' WHERE id='e'"); err == nil {
		t.Fatal("project foreign key was not enforced")
	}
}
