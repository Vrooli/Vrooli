package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/google/uuid"
)

// setupTestLogger initializes the logger for testing
func setupTestLogger() func() {
	// Initialize the package-level logger if not already initialized
	if logger == nil {
		logger = NewLogger("test")
	}
	// Save original logger output and redirect to discard during tests
	originalOutput := log.Writer()
	log.SetOutput(io.Discard)
	return func() {
		log.SetOutput(originalOutput)
	}
}

// createTestResourceSecret creates a test resource secret
func createTestResourceSecret(resourceName, secretKey string) ResourceSecret {
	description := fmt.Sprintf("Test secret for %s", secretKey)
	return ResourceSecret{
		ID:           uuid.New().String(),
		ResourceName: resourceName,
		SecretKey:    secretKey,
		SecretType:   "api_key",
		Required:     true,
		Description:  &description,
	}
}

// createTestSecretValidation creates a test secret validation
func createTestSecretValidation(resourceSecretID string, status string) SecretValidation {
	return SecretValidation{
		ID:                uuid.New().String(),
		ResourceSecretID:  resourceSecretID,
		ValidationStatus:  status,
		ValidationMethod:  "pattern_match",
		ErrorMessage:      nil,
		ValidationDetails: nil,
	}
}

// validateSecretType checks if a secret type is valid
func validateSecretType(secretType string) bool {
	validTypes := map[string]bool{
		"api_key":     true,
		"endpoint":    true,
		"password":    true,
		"token":       true,
		"certificate": true,
		"quota":       true,
		"config":      true,
	}
	return validTypes[secretType]
}

// validateValidationStatus checks if a validation status is valid
func validateValidationStatus(status string) bool {
	validStatuses := map[string]bool{
		"valid":   true,
		"invalid": true,
		"missing": true,
		"pending": true,
		"error":   true,
	}
	return validStatuses[status]
}

func liveRepoRoot(t *testing.T) string {
	t.Helper()
	if root, ok := findRepoRootFrom(filepath.Clean(mustGetwd(t))); ok {
		return root
	}
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	if root, ok := findRepoRootFrom(filepath.Dir(filename)); ok {
		return root
	}
	t.Fatalf("could not locate repository root from %q", filename)
	return ""
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	return workingDir
}

func findRepoRootFrom(start string) (string, bool) {
	current, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	for {
		if _, err := os.Stat(filepath.Join(current, ".vrooli", "repo-contract.json")); err == nil {
			return current, true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		current = parent
	}
}

func newContractFixtureRepo(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	repoRoot := liveRepoRoot(t)

	contractData, err := os.ReadFile(filepath.Join(repoRoot, ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatalf("read repo contract: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatalf("mkdir .vrooli: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), contractData, 0o644); err != nil {
		t.Fatalf("write repo contract: %v", err)
	}

	for _, dir := range []string{"templates", "scenarios", "resources", "packages", "cmd", "internal"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/secrets-manager-test\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	return root
}
