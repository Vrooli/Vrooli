package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestProductionEvidence(t *testing.T) {
	old := apiOverride
	defer func() { apiOverride = old }()
	dir := t.TempDir()
	file := filepath.Join(dir, "plan.json")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`[{"kind":"skill","resourceId":"planned","revision":"v1"}]`)
	compose := []string{"inputs", "compose", dir, "folio", "--brief", file, "--plan", file, "--skills", "planned"}
	if err := run(compose); err != nil {
		t.Fatal(err)
	}
	trace, err := readInputs(dir, "folio")
	if err != nil || trace["skills"] != nil || trace["resourceUses"] != nil || trace["plannedResources"] == nil || trace["plannedSkills"] == nil {
		t.Fatal(err, trace)
	}
	confirm := []string{"inputs", "confirm", dir, "folio", "--uses", file}
	write(`[{"kind":"tool","resourceId":"actual","revision":"2","reason":"Checked layout"}]`)
	if err := run(confirm); err != nil {
		t.Fatal(err)
	}
	write(`[{"kind":"tool","resourceId":"actual","revision":"latest"}]`)
	if run(confirm) == nil {
		t.Fatal("accepted floating revision")
	}
	trace, err = readInputs(dir, "folio")
	if err != nil {
		t.Fatal(err)
	}
	use := trace["resourceUses"].([]any)[0].(map[string]any)
	if use["confirmed"] != true || use["resourceId"] != "actual" || use["reason"] != "Checked layout" {
		t.Fatal(use)
	}
	write(`{"versionId":"demo--folio","kind":"tool","resourceId":"actual","revision":"2","source":"ai","context":"work","note":"Checked layout","execution":4}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/evidence" {
			t.Error(r.URL)
		}
		switch r.Method {
		case "GET":
			if r.URL.Query().Get("versionId") != "demo--folio" {
				t.Error(r.URL)
			}
		case "POST":
			var data map[string]any
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data["execution"] != float64(4) {
				t.Error(err, data)
			}
		default:
			t.Error(r.Method)
		}
		w.Write([]byte("{}"))
	}))
	defer srv.Close()
	for _, args := range [][]string{{"list", "--version-id", "demo--folio"}, {"rate", "--file", file}} {
		if err := cmdEvidence(append(args, "--api-url", srv.URL)); err != nil {
			t.Fatal(err)
		}
	}

	write(`{"source":"operator","execution":4}`)
	if cmdEvidence([]string{"rate", "--file", file, "--api-url", srv.URL}) == nil {
		t.Fatal("CLI accepted operator rating")
	}
}
