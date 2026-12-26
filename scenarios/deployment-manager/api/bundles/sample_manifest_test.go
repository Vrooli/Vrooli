package bundles

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateManifestAcceptsSampleManifest(t *testing.T) {

	samplePath := filepath.Join("..", "..", "docs", "examples", "manifests", "desktop-happy.json")
	data, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatalf("failed to read sample manifest: %v", err)
	}

	if err := ValidateManifestBytes(data); err != nil {
		t.Fatal(err)
	}
}

func TestValidateManifestAcceptsPeerWithoutStaticBindings(t *testing.T) {

	samplePath := filepath.Join("..", "..", "docs", "examples", "manifests", "desktop-happy.json")
	data, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatalf("read sample manifest: %v", err)
	}
	var manifest map[string]interface{}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("decode sample manifest: %v", err)
	}
	manifest["peers"] = []map[string]interface{}{{
		"scenario":         "helper-scenario",
		"bundle_policy":    "either",
		"versionRange":     ">=1.2.0",
		"embedded_version": "1.4.0",
	}}
	data, err = json.Marshal(manifest)
	if err != nil {
		t.Fatalf("encode peer manifest: %v", err)
	}
	if err := ValidateManifestBytes(data); err != nil {
		t.Fatal(err)
	}
}

func TestValidateManifestRejectsMissingServices(t *testing.T) {
	if err := ValidateManifestBytes([]byte(`{"schema_version":"v0.1"}`)); err == nil {
		t.Fatal("incomplete manifest passed validation")
	}
}
