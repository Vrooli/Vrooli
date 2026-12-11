package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type apiKeyFixtureDriver struct {
	keyHash        string
	lastUsedUpdate bool
}

func (d *apiKeyFixtureDriver) Open(string) (driver.Conn, error) {
	return &apiKeyFixtureConn{fixture: d}, nil
}

type apiKeyFixtureConn struct{ fixture *apiKeyFixtureDriver }

func (c *apiKeyFixtureConn) Prepare(string) (driver.Stmt, error) {
	return nil, fmt.Errorf("prepared statements are not supported")
}
func (c *apiKeyFixtureConn) Close() error { return nil }
func (c *apiKeyFixtureConn) Begin() (driver.Tx, error) {
	return nil, fmt.Errorf("transactions are not supported")
}

func (c *apiKeyFixtureConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, "FROM tenants") && !strings.Contains(query, "FROM api_keys") {
		return &apiKeyFixtureRows{columns: []string{"id"}}, nil
	}
	if !strings.Contains(query, "FROM api_keys k") {
		return nil, fmt.Errorf("unexpected query: %s", query)
	}
	if !strings.Contains(query, "k.is_active = true") || !strings.Contains(query, "k.expires_at > NOW()") || !strings.Contains(query, "t.is_active = true") {
		return nil, fmt.Errorf("managed-key query omitted active or expiry checks: %s", query)
	}
	if len(args) != 1 || args[0].Value != c.fixture.keyHash {
		return &apiKeyFixtureRows{columns: apiKeyTenantColumns()}, nil
	}
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	return &apiKeyFixtureRows{
		columns: apiKeyTenantColumns(),
		values:  []driver.Value{"tenant-123", "Example", "example", nil, []byte(`{"tier":"starter"}`), "starter", int64(3), int64(1000), true, now, now},
	}, nil
}

func (c *apiKeyFixtureConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if !strings.Contains(query, "UPDATE api_keys SET last_used_at") || len(args) != 1 || args[0].Value != c.fixture.keyHash {
		return nil, fmt.Errorf("unexpected exec: %s", query)
	}
	c.fixture.lastUsedUpdate = true
	return driver.RowsAffected(1), nil
}

type apiKeyFixtureRows struct {
	columns []string
	values  []driver.Value
	done    bool
}

func (r *apiKeyFixtureRows) Columns() []string { return r.columns }
func (r *apiKeyFixtureRows) Close() error      { return nil }
func (r *apiKeyFixtureRows) Next(dest []driver.Value) error {
	if r.done || r.values == nil {
		return io.EOF
	}
	copy(dest, r.values)
	r.done = true
	return nil
}

func apiKeyTenantColumns() []string {
	return []string{"id", "name", "slug", "description", "config", "plan", "max_chatbots", "max_conversations_per_month", "is_active", "created_at", "updated_at"}
}

var apiKeyDriverSequence uint64

func TestValidateAPIKeyResolvesHashedManagedKeyAndRecordsUse(t *testing.T) {
	const rawKey = "managed-secret-key"
	fixture := &apiKeyFixtureDriver{keyHash: hashAPIKey(rawKey)}
	driverName := fmt.Sprintf("ai-chatbot-api-key-fixture-%d", atomic.AddUint64(&apiKeyDriverSequence, 1))
	sql.Register(driverName, fixture)
	db, err := sql.Open(driverName, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	tenant, err := (&Database{db: db}).ValidateAPIKey(rawKey)
	if err != nil {
		t.Fatalf("ValidateAPIKey returned error: %v", err)
	}
	if tenant.ID != "tenant-123" || tenant.Name != "Example" || tenant.Config["tier"] != "starter" {
		t.Fatalf("unexpected tenant context: %#v", tenant)
	}
	if !fixture.lastUsedUpdate {
		t.Fatal("successful managed key validation did not update last_used_at")
	}
}

func TestValidateAPIKeyRejectsUnknownManagedKey(t *testing.T) {
	fixture := &apiKeyFixtureDriver{keyHash: hashAPIKey("the-valid-key")}
	driverName := fmt.Sprintf("ai-chatbot-api-key-fixture-%d", atomic.AddUint64(&apiKeyDriverSequence, 1))
	sql.Register(driverName, fixture)
	db, err := sql.Open(driverName, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	tenant, err := (&Database{db: db}).ValidateAPIKey("unknown-key")
	if err == nil || tenant != nil {
		t.Fatalf("expected unknown key rejection, got tenant=%#v err=%v", tenant, err)
	}
	if fixture.lastUsedUpdate {
		t.Fatal("unknown key must not update last_used_at")
	}
}
