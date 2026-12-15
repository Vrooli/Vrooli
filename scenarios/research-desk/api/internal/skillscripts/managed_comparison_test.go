package skillscripts

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"research-desk/internal/home"
)

func TestManagedComparisonAdapterRunsThePrivateHelperWithExactAuthority(t *testing.T) {
	research := t.TempDir()
	cohort := filepath.Join(research, "cohorts", "window-a")
	if err := os.MkdirAll(cohort, 0o755); err != nil {
		t.Fatal(err)
	}
	packet := `{"schema":"research-desk.packet/v1","commission_id":"window-a"}`
	if err := os.WriteFile(filepath.Join(cohort, "PACKET.json"), []byte(packet), 0o600); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		"evidence/matching.md": "independent matching decision\n",
		"evidence/need-a.md":   "case A is needed\n",
		"evidence/need-b.md":   "case B is needed\n",
		"inputs/a.json":        `{"case":"A"}`,
		"inputs/b.json":        `{"case":"B"}`,
	} {
		full := filepath.Join(research, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	caseRow := func(id, source, need string) map[string]any {
		return map[string]any{
			"id": id, "needed": true, "source": source, "need_evidence": need,
			"gate_ids": []string{"gate"}, "gate_commands": []string{"make verify"},
			"expected_evidence": []string{"verified result.json"}, "difficulty": "bounded",
			"parent": "research-owner", "tool_access": []string{"go"}, "model": "model-a",
			"runner": "runner-a", "turn_budget": 4, "isolated_workspace": "separate checkout",
		}
	}
	spec, err := json.Marshal(map[string]any{
		"windows": []string{"window-a"}, "matching_receipt": "evidence/matching.md",
		"pairs": []any{map[string]any{"id": "pair-a", "cases": []any{
			caseRow("case-a", "inputs/a.json", "evidence/need-a.md"),
			caseRow("case-b", "inputs/b.json", "evidence/need-b.md"),
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	authority := &home.EffectAuthority{Source: "agent_provenance", ActorKind: "agent", ActorID: "run-a",
		Operation: "research.launch", Target: "research-desk:commission/window-a", GrantID: "grant-a", CheckedAt: time.Now().UTC()}
	adapter := ManagedComparisons{
		Paths: Paths{Skills: "../../../skills"}, Runner: NewPython(), ResearchDir: research,
	}
	result, err := adapter.Register(context.Background(), "window-a", spec, authority)
	if err != nil {
		t.Fatal(err)
	}
	if result.CommissionID != "window-a" || result.RegistrationSHA256 == "" || result.RegisteredAt == "" {
		t.Fatalf("registration result = %+v", result)
	}
	data, err := os.ReadFile(filepath.Join(cohort, "MANAGED-PLAN.json"))
	if err != nil {
		t.Fatal(err)
	}
	var plan struct {
		Authority home.EffectAuthority `json:"registration_authority"`
	}
	if err := json.Unmarshal(data, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Authority.Operation != authority.Operation || plan.Authority.Target != authority.Target || plan.Authority.GrantID != authority.GrantID {
		t.Fatalf("retained authority = %+v", plan.Authority)
	}
	verified, err := adapter.Verify(context.Background(), "window-a")
	if err != nil || verified == nil || verified.RegistrationSHA256 != result.RegistrationSHA256 ||
		verified.CommissionID != "window-a" || verified.PacketSHA256 == "" || verified.ProtocolSHA256 == "" {
		t.Fatalf("managed plan verification = %+v, %v", verified, err)
	}
	if err := os.WriteFile(filepath.Join(research, "inputs/a.json"), []byte(`{"case":"changed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Verify(context.Background(), "window-a"); err == nil {
		t.Fatal("changed registered input passed managed plan verification")
	}
	if absent, err := adapter.Verify(context.Background(), "no-pilot"); err != nil || absent != nil {
		t.Fatalf("absence should remain non-pilot opt-out: %+v, %v", absent, err)
	}
}
