package database

import (
	"errors"
	"fmt"
	"testing"
)

type testPostgresError struct {
	state      string
	constraint string
}

func (e *testPostgresError) Error() string    { return "postgres test error" }
func (e *testPostgresError) SQLState() string { return e.state }
func (e *testPostgresError) Get(field byte) string {
	if field == 'n' {
		return e.constraint
	}
	return ""
}

func TestIsPostgresConstraintViolation(t *testing.T) {
	const constraint = "service_order_private_results_buyer_token_sha256_key"
	err := fmt.Errorf("insert service order: %w", &testPostgresError{state: "23505", constraint: constraint})
	if !IsPostgresConstraintViolation(err, "23505", constraint) {
		t.Fatal("wrapped matching PostgreSQL constraint was not recognized")
	}
	if IsPostgresConstraintViolation(err, "23503", constraint) {
		t.Fatal("a different SQLSTATE was recognized as the requested constraint")
	}
	if IsPostgresConstraintViolation(err, "23505", "another_constraint") {
		t.Fatal("a different constraint was recognized")
	}
	if IsPostgresConstraintViolation(errors.New("ordinary error"), "23505", constraint) {
		t.Fatal("ordinary error was recognized as a PostgreSQL constraint")
	}
}
