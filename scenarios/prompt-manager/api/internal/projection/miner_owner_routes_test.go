package projection

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type minedOwnerRouteCase struct {
	Subject      string `json:"subject"`
	Sessions     int    `json:"sessions"`
	Occurrences  int    `json:"occurrences"`
	Program      string `json:"program"`
	OwnerSkill   string `json:"owner_skill"`
	Basis        string `json:"basis"`
	CoveredSteps int    `json:"covered_steps"`
	TotalSteps   int    `json:"total_steps"`
	Expected     string `json:"expected"`
}

func TestMinedExactSequencesRouteToOwnerSkillsAndControlsStayUnrouted(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("testdata", "pr4-miner-owner-routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []minedOwnerRouteCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 20 {
		t.Fatalf("Agent Manager sequence cohort changed: got %d rows, want 20", len(cases))
	}
	contractPaths := map[string]string{
		"image-tools.scene-preparation-stage": "scenarios/image-tools/.vrooli/program-runtime/scene-preparation-stage.json",
		"program-runtime.scenario-triage":     "scenarios/program-runtime/.vrooli/program-runtime/scenario-triage.json",
		"program-runtime.scenario-wait":       "scenarios/program-runtime/.vrooli/program-runtime/scenario-wait.json",
	}
	ownerPaths := map[string]string{
		"launch-video":    "scenarios/prompt-manager/store/skills/packs/core/launch-video/references/screen-presentation.md",
		"program-runtime": "scenarios/program-runtime/skills/program-runtime/SKILL.md",
		"test-genie":      "scenarios/test-genie/skills/test-genie/SKILL.md",
	}
	agentManagerPath := "scenarios/agent-manager/skills/agent-manager/SKILL.md"
	agentManager, err := os.ReadFile(filepath.Join(repoRoot, agentManagerPath))
	if err != nil {
		t.Fatal(err)
	}
	managerText := string(agentManager)
	wantExact := map[string]string{
		"image-tools jobs get → image-tools jobs list":  "Image Tools jobs get→list (`launch-video` / `image-tools.scene-preparation-stage`)",
		"vrooli scenario logs → vrooli scenario status": "scenario logs→status (`program-runtime` / `program-runtime.scenario-triage`)",
		"vrooli scenario status → vrooli scenario wait": "scenario status→wait (`program-runtime` / `program-runtime.scenario-wait`)",
	}
	exactCount := 0
	for _, tc := range cases {
		t.Run(tc.Expected+"/"+tc.Subject, func(t *testing.T) {
			if tc.Subject == "" || tc.Sessions < 3 || tc.Occurrences < 3 || tc.TotalSteps < 2 {
				t.Fatalf("invalid privacy-safe repeated sequence row: %+v", tc)
			}
			fullBinding := tc.Basis == "binding" && tc.CoveredSteps == tc.TotalSteps && tc.Program != ""
			switch tc.Expected {
			case "exact":
				exactCount++
				if !fullBinding {
					t.Fatalf("exact row lacks full binding coverage: %+v", tc)
				}
				contractPath, ok := contractPaths[tc.Program]
				if !ok {
					t.Fatalf("exact row has no checked contract path: %s", tc.Program)
				}
				ownerPath, ok := ownerPaths[tc.OwnerSkill]
				if !ok {
					t.Fatalf("exact row has unknown owner skill: %s", tc.OwnerSkill)
				}
				var contract struct {
					Name       string                     `json:"name"`
					OwnerSkill string                     `json:"owner_skill"`
					Inputs     map[string]json.RawMessage `json:"inputs"`
				}
				contractData, err := os.ReadFile(filepath.Join(repoRoot, contractPath))
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(contractData, &contract); err != nil {
					t.Fatal(err)
				}
				if contract.Name != tc.Program || contract.OwnerSkill != tc.OwnerSkill {
					t.Fatalf("contract/owner mismatch: row=%+v contract=%+v", tc, contract)
				}
				for input := range contract.Inputs {
					if input == "caller" || input == "provenance" || strings.HasPrefix(input, "caller_") {
						t.Fatalf("route contract accepts caller identity input %q", input)
					}
				}
				ownerText, err := os.ReadFile(filepath.Join(repoRoot, ownerPath))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(ownerText), tc.Program) {
					t.Fatalf("owner skill %s does not call %s", tc.OwnerSkill, tc.Program)
				}
				want := wantExact[tc.Subject]
				if want == "" || !strings.Contains(managerText, want) {
					t.Fatalf("Agent Manager mining guidance lacks exact handoff %q → %q", tc.Subject, want)
				}
			case "near-match":
				if fullBinding {
					t.Fatalf("near-match control unexpectedly has full binding: %+v", tc)
				}
				if tc.CoveredSteps >= tc.TotalSteps {
					t.Fatalf("near-match control does not expose uncovered steps: %+v", tc)
				}
			case "unmatched":
				if tc.Program != "" || fullBinding {
					t.Fatalf("unmatched control acquired a program route: %+v", tc)
				}
			default:
				t.Fatalf("unknown expected route disposition %q", tc.Expected)
			}
		})
	}
	if exactCount != len(wantExact) {
		t.Fatalf("eligible exact sequence set changed: got %d, want %d", exactCount, len(wantExact))
	}
	for _, guard := range []string{"program_covered_steps == program_total_steps", "prompt-manager skill read <id>", "candidate, affinity-only, partial binding, near match or missing program", "Keep caller and provenance unset"} {
		if !strings.Contains(managerText, guard) {
			t.Fatalf("Agent Manager mining guard missing %q", guard)
		}
	}
}
