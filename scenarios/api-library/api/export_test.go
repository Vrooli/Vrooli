package main

import (
	"encoding/csv"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func TestExportCSVQuotesFieldsAndNeutralizesFormulas(t *testing.T) {
	env := setupTestEnvironment(t)
	api := setupTestAPI(t, env.DB, "CSV fixture")
	_, err := env.DB.Exec(`UPDATE apis SET name=$1, description=$2 WHERE id=$3`, `=HYPERLINK("https://bad.example")`, "line one, with comma\nand \"quotes\"", api.API.ID)
	if err != nil {
		t.Fatal(err)
	}

	response := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: http.MethodGet, Path: "/api/v1/export?format=csv"})
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Fatalf("content type = %q, want text/csv", got)
	}
	rows, err := csv.NewReader(strings.NewReader(response.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || len(rows[1]) != 8 {
		t.Fatalf("CSV shape = %#v", rows)
	}
	if got, want := rows[1][0], `'=HYPERLINK("https://bad.example")`; got != want {
		t.Fatalf("formula cell = %q, want %q", got, want)
	}
	if got, want := rows[1][4], "line one, with comma\nand \"quotes\""; got != want {
		t.Fatalf("quoted multiline cell = %q, want %q", got, want)
	}
}

func TestExportRejectsUnsupportedFormat(t *testing.T) {
	env := setupTestEnvironment(t)
	response := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: http.MethodGet, Path: "/api/v1/export?format=xml"})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", response.Code)
	}
}
