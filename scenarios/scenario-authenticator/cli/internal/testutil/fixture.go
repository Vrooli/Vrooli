// Package testutil supplies shared fixtures for scenario-authenticator CLI tests.
package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

// WriteFixture creates a file in a private test tree, including its parents.
func WriteFixture(t testing.TB, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
