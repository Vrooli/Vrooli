package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"security-health/internal/validation"
)

func TestAuditRedactsAndLocates(t *testing.T) {
	root := t.TempDir()
	input := `password := "invented-value"
name = "example@example.test"
chmod 777 path
http.Error(w, err.Error(), 500)
client.Do(req)
db.QueryRow(fmt.Sprintf(query, user))
AllowedOrigins: []string{"*"}
http.Client{}
db.QueryRow(mux.Vars(r))
DATABASE_URL="postgres://user:invented-value@db"
DEBUG
`
	if err := os.WriteFile(filepath.Join(root, "sample.sh"), []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sample.sh", filepath.Join(root, "alias.sh")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := audit(root, &out); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"invented-value", "example@example.test", root, "alias.sh"} {
		if strings.Contains(out.String(), value) {
			t.Fatalf("unexpected private value or link in output")
		}
	}
	expected := map[string]string{"hardcoded_secret": "1", "pii_email": "2", "weak_permissions": "3", "info_disclosure": "4", "http_body_leak": "5", "sql_injection": "6", "cors_wildcard": "7", "missing_timeouts": "8", "missing_input_validation": "9", "database_url_hardcoded": "10", "debug_code": "11"}
	dec := json.NewDecoder(&out)
	for dec.More() {
		var f validation.Finding
		if err := dec.Decode(&f); err != nil {
			t.Fatal(err)
		}
		key := strings.TrimPrefix(f.RuleID, "source-audit.")
		if f.FilePath != "sample.sh:"+expected[key] || f.Remediation == "" || f.Owner != "security-health" || f.PolicyImpact != "advisory" {
			t.Fatalf("unexpected finding %+v", f)
		}
		delete(expected, key)
	}
	if len(expected) > 0 {
		t.Fatalf("missing %v", expected)
	}
}

func TestAuditFailsOnOversizedSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.go")
	if err := os.WriteFile(path, make([]byte, 4<<20+1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := audit(path, &bytes.Buffer{}); err == nil {
		t.Fatal("incomplete scan reported success")
	}
}
