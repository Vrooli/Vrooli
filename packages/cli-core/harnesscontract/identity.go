package harnesscontract

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// IdentityPolicy is the subset of a local model policy that binds an exact
// runtime identity. It is intentionally minimal: the harness contract only
// needs the digest that admission compares against probe evidence.
type IdentityPolicy struct {
	Models map[string]struct {
		RuntimeIdentity struct {
			Digest string `json:"digest"`
		} `json:"runtime_identity"`
	} `json:"models"`
}

// LoadIdentityPolicy reads a local model policy. A missing file is returned as
// an error; conformance decides whether absence is a warning or a defect.
func LoadIdentityPolicy(path string) (*IdentityPolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var policy IdentityPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return nil, fmt.Errorf("parse model identity policy %s: %w", path, err)
	}
	return &policy, nil
}

// Digests returns the bound digest per model identity, ignoring entries that
// have not been bound yet.
func (p *IdentityPolicy) Digests() map[string]string {
	digests := map[string]string{}
	if p == nil {
		return digests
	}
	for model, entry := range p.Models {
		if digest := strings.TrimSpace(entry.RuntimeIdentity.Digest); digest != "" {
			digests[strings.TrimSpace(model)] = digest
		}
	}
	return digests
}
