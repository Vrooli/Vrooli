package rolecatalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestLoadCatalogRepositoryFixture proves the extracted package still loads and
// validates the maintained catalog without going through package inference.
func TestLoadCatalogRepositoryFixture(t *testing.T) {
	path := filepath.Join("..", "..", "..", "config", "inference-role-catalog.json")
	catalog, err := LoadCatalog(path)
	if err != nil {
		t.Fatalf("LoadCatalog() error = %v", err)
	}
	if catalog.SchemaVersion != 1 {
		t.Fatalf("SchemaVersion = %d, want 1", catalog.SchemaVersion)
	}
	if len(catalog.RoleNames()) == 0 {
		t.Fatal("RoleNames() is empty")
	}
}

// TestWriteHumanDefaultsToProse keeps the human-voice lane's first candidate
// aligned with the provider decision: Prose is the writing model the role was
// added for, while the general hosted and local prose rungs remain fallbacks.
func TestWriteHumanDefaultsToProse(t *testing.T) {
	catalog := mustLoadRepositoryRoleCatalog(t)
	role, ok := catalog["write.human"]
	if !ok {
		t.Fatal("write.human role is missing")
	}
	if len(role.Candidates) == 0 || role.Candidates[0].Provider != "prose" {
		t.Fatalf("write.human first candidate = %+v, want provider prose", role.Candidates)
	}
	if role.Candidates[0].ResourceRole != "write.human" {
		t.Fatalf("write.human first resource role = %q", role.Candidates[0].ResourceRole)
	}
}

// TestOllamaCandidatesReferenceResourcePolicyRoles keeps the gateway's local
// routing contract aligned with role names owned by the Ollama resource. It
// checks static declarations only; installed tags and live serving state are
// separate evidence.
func TestOllamaCandidatesReferenceResourcePolicyRoles(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "..", "resources", "ollama", "model-policy.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read Ollama model policy %s: %v", path, err)
	}
	var policy struct {
		Roles map[string]json.RawMessage `json:"roles"`
	}
	if err := json.Unmarshal(data, &policy); err != nil {
		t.Fatalf("decode Ollama model policy roles: %v", err)
	}
	if len(policy.Roles) == 0 {
		t.Fatal("Ollama model policy has no roles")
	}

	var unknown []string
	check := func(gatewayRole string, candidate Candidate) {
		if candidate.Provider != "ollama" {
			return
		}
		if _, ok := policy.Roles[candidate.ResourceRole]; !ok {
			unknown = append(unknown, gatewayRole+" -> "+candidate.ResourceRole)
		}
	}
	for gatewayRole, definition := range mustLoadRepositoryRoleCatalog(t) {
		for _, candidate := range definition.Candidates {
			check(gatewayRole, candidate)
		}
		for _, candidate := range definition.SemanticEscalationCandidates {
			check(gatewayRole, candidate)
		}
		for _, candidate := range definition.QualificationCandidates {
			check(gatewayRole, candidate.Candidate)
		}
	}
	sort.Strings(unknown)
	if len(unknown) > 0 {
		t.Fatalf("Ollama candidates reference undeclared resource roles: %s", strings.Join(unknown, ", "))
	}
}

func TestProviderRoleReferencesAreStableAndExcludeQualificationOnlyCandidates(t *testing.T) {
	catalog := RoleCatalog{
		Roles: map[string]InferenceRole{
			"z.route": {
				Candidates: []Candidate{
					{Provider: "OLLAMA", ResourceRole: "chat.small"},
					{Provider: "ollama", ResourceRole: "chat.small"},
				},
				SemanticEscalationCandidates: []Candidate{{Provider: "ollama", ResourceRole: "chat.default"}},
				QualificationCandidates:      []QualificationCandidate{{Candidate: Candidate{Provider: "ollama", ResourceRole: "chat.quality"}, Status: QualificationPending}},
			},
			"a.route": {
				Candidates: []Candidate{{Provider: "ollama", ResourceRole: "chat.small"}},
			},
		},
	}

	want := []ProviderRoleReference{
		{GatewayRole: "z.route", Provider: "ollama", ResourceRole: "chat.default"},
		{GatewayRole: "a.route", Provider: "ollama", ResourceRole: "chat.small"},
		{GatewayRole: "z.route", Provider: "ollama", ResourceRole: "chat.small"},
	}
	got := catalog.ProviderRoleReferences()
	if len(got) != len(want) {
		t.Fatalf("ProviderRoleReferences() = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ProviderRoleReferences()[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func mustLoadRepositoryRoleCatalog(t *testing.T) map[string]InferenceRole {
	t.Helper()
	path := filepath.Join("..", "..", "..", "config", "inference-role-catalog.json")
	catalog, err := LoadCatalog(path)
	if err != nil {
		t.Fatalf("LoadCatalog() error = %v", err)
	}
	return catalog.Roles
}

// TestValidateRejectsUnknownCodeRoleSchemaKeyword keeps the schema gate wired
// into code-role validation after extraction.
func TestValidateRejectsUnknownCodeRoleSchemaKeyword(t *testing.T) {
	catalog := RoleCatalog{
		SchemaVersion: 1,
		CodeRoles: map[string]CodeRoleContract{
			"sample.code": {
				HandlerID:      "sample/v1",
				MaxSourceBytes: 1024,
				MaxOutputBytes: 1024,
				SchemaContract: map[string]any{
					"type":                  "object",
					"properties":            map[string]any{"value": map[string]any{"type": "string"}},
					"required":              []any{"value"},
					"additionalProperties":  false,
					"unevaluatedProperties": false,
				},
			},
		},
	}
	err := catalog.Validate()
	if err == nil || !strings.Contains(err.Error(), "unevaluatedProperties") {
		t.Fatalf("Validate() error = %v, want unsupported schema construct", err)
	}
}

func TestValidateRejectsUnknownInferenceRoleKind(t *testing.T) {
	catalog := RoleCatalog{
		SchemaVersion: 1,
		Roles: map[string]InferenceRole{
			"sample.role": {
				Kind:       "made_up_kind",
				Candidates: []Candidate{{Provider: "ollama", ResourceRole: "chat.default", Reason: "fixture"}},
			},
		},
	}
	if err := catalog.Validate(); err == nil || !strings.Contains(err.Error(), "unsupported role kind") {
		t.Fatalf("Validate() error = %v, want unsupported role kind", err)
	}
}

func TestValidateEmbeddingContract(t *testing.T) {
	candidate := []Candidate{{Provider: "ollama", ResourceRole: "embedding.default", Reason: "fixture"}}
	valid := RoleEmbedding{Normalization: NormalizationL2, MaxBatchInputs: 64, MaxBatchBytes: 1 << 20}
	cases := map[string]struct {
		role    InferenceRole
		wantErr string
	}{
		"declared": {role: InferenceRole{Candidates: candidate, Embedding: &valid}},
		"undeclared normalization": {
			role:    InferenceRole{Candidates: candidate, Embedding: &RoleEmbedding{MaxBatchInputs: 1, MaxBatchBytes: 1}},
			wantErr: "embedding.normalization",
		},
		"batch bound missing": {
			role:    InferenceRole{Candidates: candidate, Embedding: &RoleEmbedding{Normalization: NormalizationL2, MaxBatchInputs: 64}},
			wantErr: "batch bounds",
		},
		"decision role": {
			role:    InferenceRole{Kind: RoleKindDecision, Candidates: candidate, Embedding: &valid},
			wantErr: "no embedding contract",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := validateRole("embedding.sample", tc.role)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("validateRole() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("validateRole() error = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

// TestWriteHumanIncludesLocalWritingBeforeHosted keeps the measured stronger
// local writer ahead of hosted general fallbacks while retaining Prose as the
// specialist first candidate in catalog order. The specialized local
// human-voice writer stays installed as the second local fallback.
func TestWriteHumanIncludesLocalWritingBeforeHosted(t *testing.T) {
	catalog := mustLoadRepositoryRoleCatalog(t)
	role := catalog["write.human"]
	if len(role.Candidates) < 3 {
		t.Fatalf("write.human candidates = %+v", role.Candidates)
	}
	if role.Candidates[1].Provider != "ollama" || role.Candidates[1].ResourceRole != "write.default" {
		t.Fatalf("write.human second candidate = %+v, want the measured stronger local writer first", role.Candidates[1])
	}
	if role.Candidates[2].Provider != "ollama" || role.Candidates[2].ResourceRole != "write.human.local" {
		t.Fatalf("write.human third candidate = %+v, want the specialized local writer as fallback", role.Candidates[2])
	}
	for _, candidate := range role.Candidates[:3] {
		if candidate.Provider == "openrouter" || candidate.Provider == "orcarouter" || candidate.Provider == "lpbs" {
			t.Fatalf("hosted fallback %+v unexpectedly precedes a local writer", candidate)
		}
	}
}
