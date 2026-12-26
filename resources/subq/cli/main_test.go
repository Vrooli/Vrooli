package main

import (
	"path/filepath"
	"testing"

	"github.com/vrooli/ai-provider-go/conformance"
	"github.com/vrooli/ai-provider-go/policy"
)

func TestProviderConfigIdentity(t *testing.T) {
	config := providerConfig()
	if config.Name != "subq" || config.APIKeyEnv != "SUBQ_API_KEY" {
		t.Fatalf("config = %+v", config)
	}
	if config.CredentialIdentity != "vrooli/subq" {
		t.Fatalf("credential identity = %q", config.CredentialIdentity)
	}
	if config.APIBaseDefault != "https://api.subq.ai/v1" {
		t.Fatalf("api base = %q", config.APIBaseDefault)
	}
}

func TestShippedPolicyConforms(t *testing.T) {
	path := filepath.Join("..", "model-policy.json")
	if err := conformance.CheckPolicyFile(path, policy.CloudOptions()); err != nil {
		t.Fatalf("policy conformance: %v", err)
	}
}

func TestShippedPolicyContextAndPricing(t *testing.T) {
	catalog, err := policy.LoadFile(filepath.Join("..", "model-policy.json"), policy.CloudOptions())
	if err != nil {
		t.Fatalf("load policy: %v", err)
	}
	cases := map[string]struct {
		context int
		input   float64
		output  float64
	}{
		"subq-savant-1.4":    {context: 4000000, input: 0.1, output: 0.5},
		"subq-savant-latest": {context: 4000000, input: 0.1, output: 0.5},
	}
	for name, want := range cases {
		model, ok := catalog.Models[name]
		if !ok {
			t.Fatalf("missing model %q", name)
		}
		if model.ContextWindowTokens != want.context {
			t.Errorf("%s context = %d, want %d", name, model.ContextWindowTokens, want.context)
		}
		if model.Pricing == nil {
			t.Errorf("%s pricing missing", name)
			continue
		}
		if model.Pricing.InputPerMTok != want.input || model.Pricing.OutputPerMTok != want.output {
			t.Errorf("%s pricing = %v/%v, want %v/%v", name, model.Pricing.InputPerMTok, model.Pricing.OutputPerMTok, want.input, want.output)
		}
	}
}
