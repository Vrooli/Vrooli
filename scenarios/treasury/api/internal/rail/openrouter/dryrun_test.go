package openrouter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The executable is optional in CI. This only presents a synthetic challenge
// on loopback and runs the installed wallet client with --dry-run.
func TestInstalledTempoPreview(t *testing.T) {
	binary := os.Getenv("TREASURY_TEST_TEMPO_REQUEST")
	if binary == "" {
		t.Skip("set TREASURY_TEST_TEMPO_REQUEST to exercise Tempo dry-run")
	}
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "preview")
	t.Setenv("HOME", dir)
	if err := os.Symlink(binary, filepath.Join(dir, "tempo-request")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrapper, []byte(`#!/bin/sh
exec "$HOME/tempo-request" --dry-run --format json "$@" > "$HOME/result" 2>&1
`), 0700); err != nil {
		t.Fatal(err)
	}
	if wallet(t.Context(), wrapper, challenge("10500000")) != "" {
		t.Fatal("dry run returned a payment credential")
	}
	data, err := os.ReadFile(filepath.Join(dir, "result"))
	if err != nil {
		t.Fatal(err)
	}
	var preview struct {
		RawAmount, Token, Intent string
		ChainID                  int
		WithinBudget             bool
	}
	if json.Unmarshal(data, &preview) != nil || !strings.EqualFold(preview.Token, ousd) || preview.RawAmount != "10500000" || preview.ChainID != 4217 || preview.Intent != "charge" || !preview.WithinBudget {
		t.Fatalf("unexpected preview %.260s", data)
	}
}
