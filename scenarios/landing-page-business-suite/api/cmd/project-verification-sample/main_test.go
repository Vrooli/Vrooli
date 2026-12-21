package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// The report files are also linked as JSON. An unexpected field cannot be
// made safe by stripping it from the ZIP alone.
func TestPublicVerificationSampleRejectsPrivateOrStaleBytes(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.CopyFS(dir, os.DirFS(filepath.Join("../..", sample))))
	_, err := project(dir)
	require.NoError(t, err)
	for _, c := range []struct{ path, old, replacement string }{
		{"before/report.json", `"id":`, `"idempotency_key":"private", "id":`},
		{"before/report.json", `"id":`, `"unexpected":"private", "id":`},
		{"after/report.json", `"started_at":`, `"reason": "private diagnostic",
  "started_at":`},
		{"after/report.json", `"status": "passed"`, `"status":"failed","status":"passed"`},
		{"after/comparison.json", `"fixes": 1`, `"fixes": 3`},
		{"after/evidence/mobile.jpg", "\xff\xd8", "xx"},
		{"check.json", "Show hours", "Other button"},
	} {
		t.Run(c.path, func(t *testing.T) {
			file := filepath.Join(dir, c.path)
			raw, err := os.ReadFile(file)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, os.WriteFile(file, raw, 0600)) })
			tampered := bytes.Replace(raw, []byte(c.old), []byte(c.replacement), 1)
			require.False(t, bytes.Equal(raw, tampered), "input no longer exercises this mutation")
			require.NoError(t, os.WriteFile(file, tampered, 0600))
			result, err := project(dir)
			require.Error(t, err)
			require.Nil(t, result)
		})
	}
}
