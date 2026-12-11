package manifest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

func TestManifestValidateComponentsSource(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	publicPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))

	base := func() Manifest {
		return Manifest{
			SchemaVersion: "desktop.v0.1",
			Target:        "desktop",
			App:           App{Name: "demo", Version: "1.0.0"},
			IPC:           IPC{Host: "127.0.0.1", Port: 47710},
			Services: []Service{{
				ID:        "api",
				Binaries:  map[string]Binary{"linux-x64": {Path: "bin/api"}},
				Health:    HealthCheck{Type: "tcp", PortName: "http"},
				Readiness: ReadinessCheck{Type: "tcp", PortName: "http"},
			}},
		}
	}

	t.Run("accepts a valid catalog source", func(t *testing.T) {
		m := base()
		m.Components = &ComponentsSource{CatalogURL: "https://vrooli.com/api/v1/components", PublicKeyPEM: publicPEM}
		if err := m.Validate("linux", "amd64"); err != nil {
			t.Fatalf("Validate() rejected valid component source: %v", err)
		}
	})

	t.Run("rejects an unverifiable catalog source", func(t *testing.T) {
		m := base()
		m.Components = &ComponentsSource{CatalogURL: "http://vrooli.com/api/v1/components", PublicKeyPEM: publicPEM}
		if err := m.Validate("linux", "amd64"); err == nil {
			t.Fatal("Validate() accepted a plaintext remote component catalog")
		}
	})
}
