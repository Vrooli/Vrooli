package pipeline

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	comp "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/composition"
)

const provenanceName = "provenance.intoto.json"
const provenanceKeyEnv = "SCENARIO_TO_PLUGIN_PROVENANCE_PUBLIC_KEY"

// The signing pipeline holds the private key. Trust never comes from the
// package, the managed document or a parameter supplied by a caller.
func provenanceKey() ed25519.PublicKey {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv(provenanceKeyEnv)))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil
	}
	return ed25519.PublicKey(key)
}

// Only one source descriptor and one output archive are supported. Other
// materials can still be listed as dependencies of the build.
type provenanceResource struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

type sourceStatement struct {
	Type          string               `json:"_type"`
	PredicateType string               `json:"predicateType"`
	Subject       []provenanceResource `json:"subject"`
	Predicate     struct {
		BuildDefinition struct {
			ExternalParameters struct {
				Scenario string `json:"scenario"`
			} `json:"externalParameters"`
			ResolvedDependencies []provenanceResource `json:"resolvedDependencies"`
		} `json:"buildDefinition"`
	} `json:"predicate"`
}

func (s sourceStatement) matches(p *comp.Package) bool {
	if s.Type != "https://in-toto.io/Statement/v1" || s.PredicateType != "https://slsa.dev/provenance/v1" {
		return false
	}
	if len(s.Subject) != 1 || s.Subject[0].Name != "agent-plugin.tar.gz" || "sha256:"+s.Subject[0].Digest["sha256"] != p.Digest {
		return false
	}
	build := s.Predicate.BuildDefinition
	if build.ExternalParameters.Scenario != p.Scenario {
		return false
	}
	var found bool
	for _, dep := range build.ResolvedDependencies {
		if dep.Name != "source" {
			continue
		}
		if found || dep.Digest["gitCommit"] != p.SourceRevision {
			return false
		}
		found = true
	}
	return found
}

func verifiedSource(p *comp.Package, document []byte) bool {
	key := provenanceKey()
	if key == nil || !fullRevision.MatchString(p.SourceRevision) {
		return false
	}
	dir := strings.TrimSpace(os.Getenv("SCENARIO_TO_PLUGIN_ATTESTATION_DIR"))
	if dir == "" {
		return false
	}
	sig, err := os.ReadFile(filepath.Join(dir, provenanceName+".sig"))
	if err != nil {
		return false
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(key, document, signature) {
		return false
	}
	var statement sourceStatement
	return json.Unmarshal(document, &statement) == nil && statement.matches(p)
}
