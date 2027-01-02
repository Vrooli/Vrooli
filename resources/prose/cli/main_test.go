package main

import (
	"path/filepath"
	"testing"

	"github.com/vrooli/ai-provider-go/conformance"
	"github.com/vrooli/ai-provider-go/policy"
)

func TestProviderConfigIdentity(t *testing.T) {
	config := providerConfig()
	if config.Name != "prose" || config.APIKeyEnv != "PROSE_API_KEY" {
		t.Fatalf("config = %+v", config)
	}
	if config.CredentialIdentity != "vrooli/prose" {
		t.Fatalf("credential identity = %q", config.CredentialIdentity)
	}
	if config.APIBaseDefault != "https://api.slashy.com/v1" {
		t.Fatalf("api base = %q", config.APIBaseDefault)
	}
}

func TestShippedPolicyConforms(t *testing.T) {
	path := filepath.Join("..", "model-policy.json")
	if err := conformance.CheckPolicyFile(path, policy.CloudOptions()); err != nil {
		t.Fatalf("policy conformance: %v", err)
	}
}
