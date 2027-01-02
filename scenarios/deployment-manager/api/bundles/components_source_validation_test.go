package bundles

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateManifestBytesComponentsSource(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "examples", "manifests", "desktop-happy.json"))
	if err != nil {
		t.Fatalf("read valid bundle sample: %v", err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode valid bundle sample: %v", err)
	}
	manifest["components"] = map[string]any{
		"catalog_url":    "https://vrooli.com/api/v1/components",
		"public_key_pem": rsaPublicPEM(t),
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateManifestBytes(encoded); err != nil {
		t.Fatalf("valid component source rejected: %v", err)
	}

	t.Run("catalog and key are a pair", func(t *testing.T) {
		delete(manifest, "components")
		manifest["components"] = map[string]any{"catalog_url": "https://vrooli.com/api/v1/components"}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateManifestBytes(encoded); err == nil {
			t.Fatal("component source without public key accepted")
		}
	})

	t.Run("plaintext remote catalog rejected", func(t *testing.T) {
		manifest["components"] = map[string]any{
			"catalog_url":    "http://vrooli.com/api/v1/components",
			"public_key_pem": rsaPublicPEM(t),
		}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateManifestBytes(encoded); err == nil {
			t.Fatal("plaintext remote component catalog accepted")
		}
	})
}

func rsaPublicPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}
