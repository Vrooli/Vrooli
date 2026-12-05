package projection

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type qualifiedDiscoveryCase struct {
	ID            string   `json:"id"`
	Family        string   `json:"family"`
	Query         string   `json:"query"`
	TaskSkill     string   `json:"task_skill"`
	TaskSkillPath string   `json:"task_skill_path"`
	Programs      []string `json:"programs"`
	Coverage      string   `json:"coverage"`
	Gap           string   `json:"gap"`
}

type qualifiedDiscoveryContract struct {
	Name       string                     `json:"name"`
	OwnerSkill string                     `json:"owner_skill"`
	Purpose    string                     `json:"purpose"`
	Inputs     map[string]json.RawMessage `json:"inputs"`
	Outputs    map[string]json.RawMessage `json:"outputs"`
	Bindings   []struct {
		ID     string `json:"id"`
		Effect string `json:"effect"`
	} `json:"bindings"`
	Invariants []string `json:"invariants"`
}

func TestQualified30NeutralQueriesResolveToOwnerSkillsAndContracts(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	fixturePath := filepath.Join("testdata", "pr4-qualified30-discovery.json")
	data, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	var cases []qualifiedDiscoveryCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 30 {
		t.Fatalf("qualified cohort changed: got %d cases, want 30", len(cases))
	}
	seenIDs := make(map[string]bool, len(cases))
	seenQueries := make(map[string]bool, len(cases))
	families := make(map[string]bool)
	coverageCounts := map[string]int{}
	for _, tc := range cases {
		if seenIDs[tc.ID] {
			t.Fatalf("duplicate workflow id %q", tc.ID)
		}
		if seenQueries[tc.Query] {
			t.Fatalf("duplicate neutral query %q", tc.Query)
		}
		seenIDs[tc.ID], seenQueries[tc.Query], families[tc.Family] = true, true, true
		coverageCounts[tc.Coverage]++
	}
	if coverageCounts["exact"] != 12 || coverageCounts["partial"] != 18 {
		t.Fatalf("qualified route dispositions changed: got exact=%d partial=%d, want exact=12 partial=18", coverageCounts["exact"], coverageCounts["partial"])
	}
	for _, family := range []string{"test_evidence", "scenario_operations", "plans", "cross_owner", "research_media"} {
		if !families[family] {
			t.Fatalf("qualified cohort lacks family %q", family)
		}
	}
	contractPaths := map[string]string{
		"test-genie.run-evidence":           "scenarios/test-genie/.vrooli/program-runtime/run-evidence.json",
		"test-genie.iterate":                "scenarios/test-genie/.vrooli/program-runtime/iterate.json",
		"program-runtime.supervision-sweep": "scenarios/program-runtime/.vrooli/program-runtime/supervision-sweep.json",
		"program-runtime.scenario-triage":   "scenarios/program-runtime/.vrooli/program-runtime/scenario-triage.json",
		"program-runtime.scenario-wait":     "scenarios/program-runtime/.vrooli/program-runtime/scenario-wait.json",
		"plan-manager.plan-inventory":       "scenarios/plan-manager/.vrooli/program-runtime/plan-inventory.json",
		"plan-manager.plan-read":            "scenarios/plan-manager/.vrooli/program-runtime/plan-read.json",
		"research-desk.operator-overview":   "scenarios/research-desk/.vrooli/program-runtime/operator-overview.json",
		"program-runtime.prepare-operation": "scenarios/program-runtime/.vrooli/program-runtime/prepare-operation.json",
	}
	expectedBindings := map[string][]string{
		"test-genie.run-evidence":           {"test-genie/runs/artifact", "test-genie/runs/artifacts", "test-genie/runs/findings", "test-genie/runs/show"},
		"test-genie.iterate":                {"test-genie/validation/create"},
		"program-runtime.supervision-sweep": {"vrooli/scenario/list"},
		"program-runtime.scenario-triage":   {"vrooli/scenario/freshness", "vrooli/scenario/logs", "vrooli/scenario/status"},
		"program-runtime.scenario-wait":     {"vrooli/scenario/status", "vrooli/scenario/wait"},
		"plan-manager.plan-inventory":       {"plan-manager/plans/list"},
		"plan-manager.plan-read":            {"plan-manager/plans/get"},
		"research-desk.operator-overview":   {"research-desk/activity/topics", "research-desk/operator/needs-you"},
		"program-runtime.prepare-operation": {"program-runtime/library/get", "prompt-manager/skill/read"},
	}
	ownerSkillPaths := map[string]string{
		"test-genie":      "scenarios/test-genie/skills/test-genie/SKILL.md",
		"program-runtime": "scenarios/program-runtime/skills/program-runtime/SKILL.md",
		"plan-manager":    "scenarios/plan-manager/skills/plan-manager/SKILL.md",
		"research-desk":   "scenarios/research-desk/skills/research-desk/SKILL.md",
	}
	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			if tc.ID == "" || tc.Query == "" || tc.TaskSkill == "" {
				t.Fatal("case needs a stable id, neutral query, and task-time skill")
			}
			if tc.Family != "test_evidence" && tc.Family != "scenario_operations" && tc.Family != "plans" && tc.Family != "cross_owner" && tc.Family != "research_media" {
				t.Fatalf("unknown task family %q", tc.Family)
			}
			query := strings.ToLower(tc.Query)
			for _, leaked := range []string{"test-genie", "program-runtime", "plan-manager", "research-desk", "prompt-manager", "image-tools", "vrooli scenario", "run-evidence", "supervision-sweep", "scenario-triage"} {
				if strings.Contains(query, leaked) {
					t.Fatalf("query leaks tool or program name %q: %s", leaked, tc.Query)
				}
			}
			if tc.Coverage != "exact" && tc.Coverage != "partial" {
				t.Fatalf("unknown coverage %q", tc.Coverage)
			}
			if tc.Coverage == "partial" && strings.TrimSpace(tc.Gap) == "" {
				t.Fatal("partial route must name its uncovered operation")
			}
			if tc.Coverage == "exact" && tc.Gap != "" {
				t.Fatalf("exact route carries an unaccounted gap: %s", tc.Gap)
			}
			ownerSkill, ok := ownerSkillPaths[tc.TaskSkill]
			if tc.TaskSkill == "program-discovery" {
				ownerSkill = "scenarios/prompt-manager/store/skills/packs/core/program-discovery/SKILL.md"
				ok = true
			}
			if !ok || ownerSkill != tc.TaskSkillPath {
				t.Fatalf("task skill %q has unexpected path %q", tc.TaskSkill, tc.TaskSkillPath)
			}
			if _, err := os.Stat(filepath.Join(repoRoot, tc.TaskSkillPath)); err != nil {
				t.Fatalf("task-time skill is unavailable: %v", err)
			}
			if len(tc.Programs) == 0 && tc.Coverage == "exact" {
				t.Fatal("exact route has no program contract")
			}
			for _, name := range tc.Programs {
				contractPath, ok := contractPaths[name]
				if !ok {
					t.Fatalf("unexpected contract %q", name)
				}
				var contract qualifiedDiscoveryContract
				contractData, err := os.ReadFile(filepath.Join(repoRoot, contractPath))
				if err != nil {
					t.Fatalf("read contract %s: %v", name, err)
				}
				if err := json.Unmarshal(contractData, &contract); err != nil {
					t.Fatalf("decode contract %s: %v", name, err)
				}
				if contract.Name != name || contract.OwnerSkill == "" || len(contract.Bindings) == 0 {
					t.Fatalf("contract %s is not a complete governed route: %+v", name, contract)
				}
				switch name {
				case "test-genie.iterate":
					if !strings.Contains(contract.Purpose, "return one durable wait command") {
						t.Fatalf("%s no longer exposes its one-wait-command boundary", name)
					}
				case "program-runtime.scenario-triage":
					invariants := strings.ToLower(strings.Join(contract.Invariants, " "))
					if !strings.Contains(invariants, "raw lifecycle log text is never copied") {
						t.Fatalf("%s log-output boundary changed", name)
					}
				case "program-runtime.scenario-wait":
					if !strings.Contains(contract.Purpose, "status then attach") {
						t.Fatalf("%s no longer states that status is read before wait", name)
					}
				case "plan-manager.plan-read":
					invariants := strings.ToLower(strings.Join(contract.Invariants, " "))
					if !strings.Contains(invariants, "do not return plan purpose") {
						t.Fatalf("%s authored-body boundary changed", name)
					}
				}
				gotBindings := make([]string, 0, len(contract.Bindings))
				for _, binding := range contract.Bindings {
					gotBindings = append(gotBindings, binding.ID)
				}
				wantBindings := append([]string(nil), expectedBindings[name]...)
				sort.Strings(gotBindings)
				sort.Strings(wantBindings)
				if strings.Join(gotBindings, ",") != strings.Join(wantBindings, ",") {
					t.Fatalf("%s binding contract drifted: got %v, want %v", name, gotBindings, wantBindings)
				}
				ownerPath, ok := ownerSkillPaths[contract.OwnerSkill]
				if !ok {
					t.Fatalf("contract %s names unknown owner skill %q", name, contract.OwnerSkill)
				}
				ownerText, err := os.ReadFile(filepath.Join(repoRoot, ownerPath))
				if err != nil {
					t.Fatalf("read owner skill %s: %v", contract.OwnerSkill, err)
				}
				if !strings.Contains(string(ownerText), name) {
					t.Fatalf("owner skill %s does not route to %s", contract.OwnerSkill, name)
				}
				for input := range contract.Inputs {
					if input == "caller" || input == "provenance" || strings.HasPrefix(input, "caller_") {
						t.Fatalf("%s exposes caller identity input %q", name, input)
					}
				}
			}
		})
	}

	// These full-catalog routes compose exact contracts in task order. Keep
	// controls partial when their remaining operation is still unsupported.
	recovered := map[string][]string{
		"WF-EE2D18A9": {"program-runtime.prepare-operation", "plan-manager.plan-inventory"},
		"WF-7F86ACD4": {"program-runtime.scenario-wait", "program-runtime.supervision-sweep"},
		"WF-BDA2CC57": {"program-runtime.supervision-sweep", "program-runtime.prepare-operation"},
		"WF-F738A086": {"program-runtime.prepare-operation", "program-runtime.supervision-sweep"},
	}
	routeCommands := map[string][]string{
		"WF-EE2D18A9": {
			"program-runtime library run program-runtime.prepare-operation --input name=plan-manager.plan-inventory",
			"program-runtime library run plan-manager.plan-inventory --input limit=40 --input offset=0",
		},
		"WF-7F86ACD4": {
			"program-runtime library run program-runtime.scenario-wait --input scenario=<slug> --input timeout_seconds=<1..90>",
			"When a task asks to wait and then confirm health, follow `scenario-wait` with `program-runtime.supervision-sweep` for the same slug",
		},
		"WF-BDA2CC57": {
			"program-runtime library run program-runtime.supervision-sweep --input scenarios=<slug>",
			"for health-first owner lookup, reverse those calls",
		},
		"WF-F738A086": {
			"program-runtime library run program-runtime.prepare-operation --input name=program-runtime.supervision-sweep",
			"program-runtime library run program-runtime.supervision-sweep --input scenarios=<slug>",
		},
	}
	for _, tc := range cases {
		want, ok := recovered[tc.ID]
		if !ok {
			continue
		}
		if tc.Coverage != "exact" || tc.Gap != "" || len(tc.Programs) != len(want) {
			t.Fatalf("recovered %s disposition/programs=%s/%v gap=%q", tc.ID, tc.Coverage, tc.Programs, tc.Gap)
		}
		for i, name := range want {
			if tc.Programs[i] != name {
				t.Fatalf("recovered %s route order=%v, want %v", tc.ID, tc.Programs, want)
			}
		}
		ownerSkill, err := os.ReadFile(filepath.Join(repoRoot, tc.TaskSkillPath))
		if err != nil {
			t.Fatalf("read recovered owner skill for %s: %v", tc.ID, err)
		}
		text := string(ownerSkill)
		previous := -1
		for _, command := range routeCommands[tc.ID] {
			position := strings.Index(text, command)
			if position <= previous {
				t.Fatalf("%s owner route omits or reorders %q", tc.ID, command)
			}
			previous = position
		}
	}
	partialControls := map[string]string{
		"WF-27B5AE03": "restart remains the owner lifecycle route",
		"WF-6AFEF44F": "direct suite-test plus owner wait sequence is not one exact contract",
		"WF-F72EC593": "category hypotheses",
		"WF-C538CE6C": "active terminal display",
		"WF-9CDC06E7": "authored purpose, approach, and validation bodies",
	}
	for _, tc := range cases {
		if gap, ok := partialControls[tc.ID]; ok && (tc.Coverage != "partial" || !strings.Contains(tc.Gap, gap)) {
			t.Fatalf("near-match/control %s was upgraded or lost its gap: coverage=%s gap=%q", tc.ID, tc.Coverage, tc.Gap)
		}
	}
}
