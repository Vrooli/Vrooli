package parsing

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"test-genie/internal/requirements/discovery"
	"test-genie/internal/requirements/types"
)

// memReader implements Reader for testing.
type memReader struct {
	files map[string][]byte
}

func TestLegacyValidationTypePreservesPhaseResponsibility(t *testing.T) {
	for _, tc := range []struct{ kind, phase, want string }{
		{"unit", "", "unit"}, {"integration", "", "integration"}, {"business", "", "business"},
		{"integration", "business", "business"}, {"test", "", ""}, {"automation", "", ""},
	} {
		data := []byte(`{"requirements":[{"id":"UH-CORE-001","validation":[{"type":"` + tc.kind + `","phase":"` + tc.phase + `"}]}]}`)
		module, err := ParseFlexible(data)
		if err != nil {
			t.Fatal(err)
		}
		if got := module.Requirements[0].Validations[0].Phase; got != tc.want {
			t.Fatalf("type=%s phase=%s: got %s want %s", tc.kind, tc.phase, got, tc.want)
		}
	}
}

func newMemReader() *memReader {
	return &memReader{
		files: make(map[string][]byte),
	}
}

func mustAddModule(t *testing.T, idx *ModuleIndex, module *types.RequirementModule) {
	t.Helper()
	if err := idx.AddModule(module); err != nil {
		t.Fatalf("add module: %v", err)
	}
}

func (r *memReader) ReadFile(path string) ([]byte, error) {
	if data, ok := r.files[path]; ok {
		return data, nil
	}
	return nil, os.ErrNotExist
}

func TestParser_Parse_ValidModule(t *testing.T) {
	reader := newMemReader()
	reader.files["/test/module.json"] = []byte(`{
		"_metadata": {
			"module": "test-module",
			"description": "Test description"
		},
		"requirements": [
			{
				"id": "REQ-001",
				"title": "Test requirement",
				"status": "pending"
			}
		]
	}`)

	parser := New(reader)
	module, err := parser.Parse(context.Background(), "/test/module.json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if module == nil {
		t.Fatal("expected non-nil module")
	}
	if module.Metadata.Module != "test-module" {
		t.Errorf("unexpected module name: %s", module.Metadata.Module)
	}
	if len(module.Requirements) != 1 {
		t.Errorf("expected 1 requirement, got: %d", len(module.Requirements))
	}
	if module.Requirements[0].ID != "REQ-001" {
		t.Errorf("unexpected requirement ID: %s", module.Requirements[0].ID)
	}
}

func TestParser_ParseAllPreservesRootIndexAutoSyncOptOut(t *testing.T) {
	reader := newMemReader()
	reader.files["/test/requirements/index.json"] = []byte(`{"_metadata":{"auto_sync_enabled":false},"imports":["module.json"],"requirements":[]}`)
	parser := New(reader)
	index, err := parser.ParseAll(context.Background(), []discovery.DiscoveredFile{{
		AbsolutePath: "/test/requirements/index.json", RelativePath: "index.json", IsIndex: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Modules) != 1 || !index.Modules[0].IsIndex || index.Modules[0].RelativePath != "index.json" {
		t.Fatalf("root index identity not preserved: %+v", index.Modules)
	}
	if index.Modules[0].Metadata.IsAutoSyncEnabled() {
		t.Fatal("root index auto_sync_enabled=false was not preserved")
	}
}

func TestParser_Parse_FileNotFound(t *testing.T) {
	reader := newMemReader()
	parser := New(reader)

	_, err := parser.Parse(context.Background(), "/nonexistent.json")

	if err == nil {
		t.Error("expected error for missing file")
	}
}

func TestParser_Parse_InvalidJSON(t *testing.T) {
	reader := newMemReader()
	reader.files["/test/invalid.json"] = []byte(`{invalid json`)

	parser := New(reader)
	_, err := parser.Parse(context.Background(), "/test/invalid.json")

	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestParser_Parse_WithValidations(t *testing.T) {
	reader := newMemReader()
	reader.files["/test/module.json"] = []byte(`{
		"requirements": [
			{
				"id": "REQ-001",
				"title": "Test",
				"validation": [
					{"type": "test", "ref": "test/example.test.ts", "status": "implemented"},
					{"type": "automation", "ref": "automation/flow.json", "status": "planned"}
				]
			}
		]
	}`)

	parser := New(reader)
	module, err := parser.Parse(context.Background(), "/test/module.json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(module.Requirements[0].Validations) != 2 {
		t.Errorf("expected 2 validations, got: %d", len(module.Requirements[0].Validations))
	}
	if module.Requirements[0].Validations[0].Type != types.ValTypeTest {
		t.Errorf("unexpected validation type: %s", module.Requirements[0].Validations[0].Type)
	}
}

func TestParser_Parse_NormalizesStatus(t *testing.T) {
	reader := newMemReader()
	reader.files["/test/module.json"] = []byte(`{
		"requirements": [
			{"id": "REQ-001", "title": "Test", "status": "COMPLETE"},
			{"id": "REQ-002", "title": "Test 2", "status": "In_Progress"}
		]
	}`)

	parser := New(reader)
	module, err := parser.Parse(context.Background(), "/test/module.json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if module.Requirements[0].Status != types.StatusComplete {
		t.Errorf("expected normalized status 'complete', got: %s", module.Requirements[0].Status)
	}
	if module.Requirements[1].Status != types.StatusInProgress {
		t.Errorf("expected normalized status 'in_progress', got: %s", module.Requirements[1].Status)
	}
}

func TestParser_Parse_ContextCancellation(t *testing.T) {
	reader := newMemReader()
	reader.files["/test/module.json"] = []byte(`{"requirements": []}`)

	parser := New(reader)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := parser.Parse(ctx, "/test/module.json")

	if err != context.Canceled {
		t.Errorf("expected context.Canceled, got: %v", err)
	}
}

func TestParser_ParseAll_MultipleFiles(t *testing.T) {
	reader := newMemReader()
	reader.files["/test/module1.json"] = []byte(`{
		"_metadata": {"module": "mod1"},
		"requirements": [{"id": "REQ-001", "title": "Test 1"}]
	}`)
	reader.files["/test/module2.json"] = []byte(`{
		"_metadata": {"module": "mod2"},
		"requirements": [{"id": "REQ-002", "title": "Test 2"}]
	}`)

	parser := New(reader)

	files := []discovery.DiscoveredFile{
		{AbsolutePath: "/test/module1.json", RelativePath: "module1.json"},
		{AbsolutePath: "/test/module2.json", RelativePath: "module2.json"},
	}

	index, err := parser.ParseAll(context.Background(), files)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if index == nil {
		t.Fatal("expected non-nil index")
	}
	if len(index.Modules) != 2 {
		t.Errorf("expected 2 modules, got: %d", len(index.Modules))
	}
	if index.ByID["REQ-001"] == nil {
		t.Error("expected REQ-001 in index")
	}
	if index.ByID["REQ-002"] == nil {
		t.Error("expected REQ-002 in index")
	}
}

func TestParser_ParseAll_EmptyFiles(t *testing.T) {
	reader := newMemReader()
	parser := New(reader)

	index, err := parser.ParseAll(context.Background(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if index == nil {
		t.Fatal("expected non-nil index")
	}
	if len(index.Modules) != 0 {
		t.Errorf("expected 0 modules, got: %d", len(index.Modules))
	}
}

func TestModuleIndex_AddModule(t *testing.T) {
	index := NewModuleIndex()

	module := &types.RequirementModule{
		FilePath:   "/test/module.json",
		ModuleName: "test-module",
		Metadata:   types.ModuleMetadata{Module: "test"},
		Requirements: []types.Requirement{
			{
				ID:       "REQ-001",
				Title:    "Test",
				Children: []string{"REQ-002"},
				Validations: []types.Validation{
					{Type: types.ValTypeTest, Ref: "test/example.test.ts"},
				},
			},
			{
				ID:    "REQ-002",
				Title: "Child",
			},
		},
	}

	err := index.AddModule(module)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(index.Modules) != 1 {
		t.Errorf("expected 1 module, got: %d", len(index.Modules))
	}
	if index.ByID["REQ-001"] == nil {
		t.Error("expected REQ-001 in ByID")
	}
	if index.ByFile["/test/module.json"] == nil {
		t.Error("expected module in ByFile")
	}
	if index.ByModule["test-module"] == nil {
		t.Error("expected module in ByModule")
	}
	// Validation should be indexed by ref
	if refs := index.ValidationsByRef["test/example.test.ts"]; len(refs) != 1 {
		t.Errorf("expected validation ref indexed, got: %d", len(refs))
	}
}

func TestModuleIndex_AddModule_NilModule(t *testing.T) {
	index := NewModuleIndex()

	err := index.AddModule(nil)
	if err != nil {
		t.Errorf("nil module should not error: %v", err)
	}
	if len(index.Modules) != 0 {
		t.Error("nil module should not be added")
	}
}

func TestNormalizer_NormalizeModule(t *testing.T) {
	normalizer := NewNormalizer()

	module := &types.RequirementModule{
		Requirements: []types.Requirement{
			{
				ID:     "REQ-001",
				Status: "PENDING",
				Validations: []types.Validation{
					{Type: "test", Status: "IMPLEMENTED"},
				},
			},
		},
	}

	normalizer.NormalizeModule(module)

	if module.Requirements[0].Status != types.StatusPending {
		t.Errorf("expected normalized status, got: %s", module.Requirements[0].Status)
	}
	if module.Requirements[0].Validations[0].Status != types.ValStatusImplemented {
		t.Errorf("expected normalized validation status, got: %s", module.Requirements[0].Validations[0].Status)
	}
}

// Integration test using real filesystem
func TestParser_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	tmpDir := t.TempDir()
	moduleDir := filepath.Join(tmpDir, "requirements")

	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("create dir: %v", err)
	}

	moduleData := []byte(`{
		"_metadata": {
			"module": "integration-test",
			"description": "Integration test module"
		},
		"requirements": [
			{
				"id": "INT-001",
				"title": "Integration requirement",
				"status": "in_progress",
				"criticality": "P0",
				"validation": [
					{"type": "test", "ref": "test/integration.test.ts", "status": "planned"}
				]
			}
		]
	}`)
	modulePath := filepath.Join(moduleDir, "module.json")
	if err := os.WriteFile(modulePath, moduleData, 0o644); err != nil {
		t.Fatalf("write module: %v", err)
	}

	parser := NewDefault()
	module, err := parser.Parse(context.Background(), modulePath)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if module.Metadata.Module != "integration-test" {
		t.Errorf("unexpected module name: %s", module.Metadata.Module)
	}
	if len(module.Requirements) != 1 {
		t.Errorf("expected 1 requirement, got: %d", len(module.Requirements))
	}
	if module.Requirements[0].Criticality != types.CriticalityP0 {
		t.Errorf("unexpected criticality: %s", module.Requirements[0].Criticality)
	}

	t.Logf("Parsed module: %s with %d requirements", module.Metadata.Module, len(module.Requirements))
}

// --- Normalizer tests ---

func TestNormalizer_NormalizeModule_NilModule(t *testing.T) {
	normalizer := NewNormalizer()
	// Should not panic
	normalizer.NormalizeModule(nil)
}

func TestNormalizer_NormalizeRequirement_NilRequirement(t *testing.T) {
	normalizer := NewNormalizer()
	// Should not panic
	normalizer.NormalizeRequirement(nil)
}

func TestNormalizer_NormalizeValidation_NilValidation(t *testing.T) {
	normalizer := NewNormalizer()
	// Should not panic
	normalizer.NormalizeValidation(nil)
}

func TestNormalizer_NormalizeRequirement_TrimWhitespace(t *testing.T) {
	normalizer := NewNormalizer()
	req := &types.Requirement{
		ID:          "  REQ-001  ",
		Title:       "  Test Title  ",
		PRDRef:      "  prd-ref  ",
		Category:    "  category  ",
		Description: "  description  ",
	}

	normalizer.NormalizeRequirement(req)

	if req.ID != "REQ-001" {
		t.Errorf("ID not trimmed: %q", req.ID)
	}
	if req.Title != "Test Title" {
		t.Errorf("Title not trimmed: %q", req.Title)
	}
	if req.PRDRef != "prd-ref" {
		t.Errorf("PRDRef not trimmed: %q", req.PRDRef)
	}
}

func TestNormalizer_NormalizeValidation_TrimWhitespace(t *testing.T) {
	normalizer := NewNormalizer()
	val := &types.Validation{
		Ref:        "  test/file.test.ts  ",
		WorkflowID: "  workflow-123  ",
		Phase:      "  UNIT  ",
		Notes:      "  some notes  ",
		Scenario:   "  my-scenario  ",
		Folder:     "  folder  ",
	}

	normalizer.NormalizeValidation(val)

	if val.Ref != "test/file.test.ts" {
		t.Errorf("Ref not trimmed: %q", val.Ref)
	}
	if val.WorkflowID != "workflow-123" {
		t.Errorf("WorkflowID not trimmed: %q", val.WorkflowID)
	}
	if val.Phase != "unit" {
		t.Errorf("Phase not normalized: %q", val.Phase)
	}
}

func TestNormalizePhase(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"UNIT", "unit"},
		{"unit-test", "unit"},
		{"unit_test", "unit"},
		{"unittest", "unit"},
		{"integration-test", "integration"},
		{"integration_test", "integration"},
		{"e2e", "workflow"},
		{"business-logic", "business"},
		{"struct", "structure"},
		{"deps", "dependencies"},
		{"perf", "performance"},
		{"playbook", "workflow"},
		{"custom-phase", "custom-phase"},
		{"  spaced  ", "spaced"},
	}

	for _, tt := range tests {
		result := normalizePhase(tt.input)
		if result != tt.expected {
			t.Errorf("normalizePhase(%q) = %q, want %q", tt.input, result, tt.expected)
		}
	}
}

func TestNormalizeStringSlice(t *testing.T) {
	tests := []struct {
		input    []string
		expected []string
	}{
		{nil, nil},
		{[]string{}, nil},
		{[]string{"  a  ", "  b  "}, []string{"a", "b"}},
		{[]string{"", "  ", "valid"}, []string{"valid"}},
		{[]string{"", ""}, nil},
	}

	for _, tt := range tests {
		result := normalizeStringSlice(tt.input)
		if len(result) != len(tt.expected) {
			t.Errorf("normalizeStringSlice(%v) = %v, want %v", tt.input, result, tt.expected)
			continue
		}
		for i := range result {
			if result[i] != tt.expected[i] {
				t.Errorf("normalizeStringSlice(%v)[%d] = %q, want %q", tt.input, i, result[i], tt.expected[i])
			}
		}
	}
}

func TestNormalizeID(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"req-001", "REQ-001"},
		{"  REQ-002  ", "REQ-002"},
		{"lower", "LOWER"},
	}

	for _, tt := range tests {
		result := NormalizeID(tt.input)
		if result != tt.expected {
			t.Errorf("NormalizeID(%q) = %q, want %q", tt.input, result, tt.expected)
		}
	}
}

func TestNormalizeRef(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"test/file.ts", "test/file.ts"},
		{"  spaced  ", "spaced"},
		{"windows\\path\\file.ts", "windows/path/file.ts"},
	}

	for _, tt := range tests {
		result := NormalizeRef(tt.input)
		if result != tt.expected {
			t.Errorf("NormalizeRef(%q) = %q, want %q", tt.input, result, tt.expected)
		}
	}
}

func TestExtractPhaseFromRef(t *testing.T) {
	// Note: The function checks patterns in order - test file suffixes first
	tests := []struct {
		ref      string
		expected string
	}{
		{"src/app.test.ts", "unit"},
		{"src/app.test.tsx", "unit"},
		{"src/app.test.js", "unit"},
		{"src/app_test.go", "unit"},
		{"src/app.spec.ts", "unit"},
		// These have test file suffixes so they match "unit" first
		{"test/integration/api.test.ts", "unit"},
		{"tests/integration_test.go", "unit"},
		// Integration detection via path contains "integration"
		{"integration/something.go", "integration"},
		{"test_integration_helpers.go", "integration"},
		{"bas/cases/workflow.json", "workflow"},
		{"playbook/test.yaml", "workflow"},
		{"scripts/test.bats", "business"},
		{"scripts/integration.bats", "integration"},
		{"random/file.ts", ""},
	}

	for _, tt := range tests {
		result := ExtractPhaseFromRef(tt.ref)
		if result != tt.expected {
			t.Errorf("ExtractPhaseFromRef(%q) = %q, want %q", tt.ref, result, tt.expected)
		}
	}
}

func TestExtractTypeFromRef(t *testing.T) {
	tests := []struct {
		ref      string
		expected types.ValidationType
	}{
		{"src/app.test.ts", types.ValTypeTest},
		{"src/app_test.go", types.ValTypeTest},
		{"scripts/test.bats", types.ValTypeTest},
		{"workflows/deploy.yaml", types.ValTypeAutomation},
		{"playbooks/e2e.yml", types.ValTypeAutomation},
		{"src/main.ts", types.ValTypeTest}, // default
	}

	for _, tt := range tests {
		result := ExtractTypeFromRef(tt.ref)
		if result != tt.expected {
			t.Errorf("ExtractTypeFromRef(%q) = %q, want %q", tt.ref, result, tt.expected)
		}
	}
}

func TestDeduplicateValidations(t *testing.T) {
	validations := []types.Validation{
		{Ref: "test/a.test.ts"},
		{Ref: "test/b.test.ts"},
		{Ref: "test/a.test.ts"}, // duplicate
		{WorkflowID: "wf-1"},
		{WorkflowID: "wf-1"}, // duplicate
		{Notes: "no key"},    // kept even without unique key
	}

	result := DeduplicateValidations(validations)

	if len(result) != 4 {
		t.Errorf("expected 4 unique validations, got: %d", len(result))
	}
}

func TestDeduplicateValidations_EdgeCases(t *testing.T) {
	// Empty slice
	result := DeduplicateValidations(nil)
	if result != nil {
		t.Error("nil input should return nil")
	}

	// Single item
	single := []types.Validation{{Ref: "test.ts"}}
	result = DeduplicateValidations(single)
	if len(result) != 1 {
		t.Error("single item should be unchanged")
	}
}

// --- ModuleIndex contract tests ---

func newIndexedRequirementTree(t *testing.T) (*ModuleIndex, *types.RequirementModule) {
	t.Helper()
	module := &types.RequirementModule{
		FilePath:   "/requirements/core.json",
		ModuleName: "core",
		Requirements: []types.Requirement{
			{ID: "ROOT", Status: types.StatusPending, Criticality: types.CriticalityP0, Children: []string{"CHILD", "SIBLING"}},
			{ID: "CHILD", Status: types.StatusInProgress, Criticality: types.CriticalityP1, Children: []string{"GRANDCHILD"}, DependsOn: []string{"DEP"}, Blocks: []string{"BLOCKED"}, Validations: []types.Validation{{Type: types.ValTypeTest, Ref: "tests/enrichment.test.go"}}},
			{ID: "GRANDCHILD", Status: types.StatusComplete, Criticality: types.CriticalityP2},
			{ID: "SIBLING", Status: types.StatusComplete, Criticality: types.CriticalityP1},
			{ID: "DEP", Status: types.StatusComplete, Criticality: types.CriticalityP0},
			{ID: "BLOCKED", Status: types.StatusNotImplemented, Criticality: types.CriticalityP2},
		},
	}
	index := NewModuleIndex()
	mustAddModule(t, index, module)
	index.BuildHierarchy()
	return index, module
}

func sortedRequirementIDs(requirements []*types.Requirement) []string {
	ids := make([]string, 0, len(requirements))
	for _, requirement := range requirements {
		ids = append(ids, requirement.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestModuleIndexLookupsExposeDeclaredRequirementsAndEvidence(t *testing.T) {
	index, module := newIndexedRequirementTree(t)
	wantIDs := []string{"BLOCKED", "CHILD", "DEP", "GRANDCHILD", "ROOT", "SIBLING"}

	if got := index.GetRequirement("child"); got == nil || got.ID != "CHILD" {
		t.Fatalf("normalized lookup = %#v, want CHILD", got)
	}
	if got := index.GetModule("/requirements/core.json"); got != module {
		t.Fatalf("module lookup = %p, want fixture module %p", got, module)
	}
	if got := sortedRequirementIDs(index.AllRequirements()); !slices.Equal(got, wantIDs) {
		t.Errorf("all requirements = %v, want %v", got, wantIDs)
	}
	if got := index.AllRequirementIDs(); !slices.Equal(sortedStrings(got), wantIDs) {
		t.Errorf("all requirement IDs = %v, want %v", got, wantIDs)
	}
	if index.RequirementCount() != 6 || index.ModuleCount() != 1 || index.HasErrors() {
		t.Fatalf("index counts/errors = %d/%d/%v, want 6/1/false", index.RequirementCount(), index.ModuleCount(), index.HasErrors())
	}
	refs := index.FindValidationsByRef("tests\\enrichment.test.go")
	if len(refs) != 1 || refs[0].RequirementID != "CHILD" || refs[0].Validation.Ref != "tests/enrichment.test.go" {
		t.Errorf("validation lookup = %#v, want CHILD's declared validation", refs)
	}
}

func TestModuleIndexQueriesPreserveDeclaredGraphRelations(t *testing.T) {
	index, _ := newIndexedRequirementTree(t)
	for _, tc := range []struct {
		name string
		id   string
		want string
	}{
		{name: "child parent", id: "CHILD", want: "ROOT"},
		{name: "grandchild parent", id: "GRANDCHILD", want: "CHILD"},
	} {
		if parent, ok := index.GetParent("ROOT"); ok || parent != "" {
			t.Errorf("root parent = %q, %v; want empty, false", parent, ok)
		}
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := index.GetParent(tc.id); !ok || got != tc.want {
				t.Fatalf("GetParent(%q) = %q, %v; want %q, true", tc.id, got, ok, tc.want)
			}
		})
	}
	if got := index.GetChildren("ROOT"); !slices.Equal(got, []string{"CHILD", "SIBLING"}) {
		t.Errorf("root children = %v, want [CHILD SIBLING]", got)
	}
	if got := index.GetChildren("CHILD"); !slices.Equal(got, []string{"GRANDCHILD"}) {
		t.Errorf("child children = %v, want [GRANDCHILD]", got)
	}
	if got := index.GetDependencies("CHILD"); !slices.Equal(got, []string{"DEP"}) {
		t.Errorf("child dependencies = %v, want [DEP]", got)
	}
	if got := index.GetBlockedBy("CHILD"); !slices.Equal(got, []string{"BLOCKED"}) {
		t.Errorf("child blocks = %v, want [BLOCKED]", got)
	}
	for _, tc := range []struct {
		ancestor, descendant string
		want                 bool
	}{
		{"ROOT", "GRANDCHILD", true}, {"ROOT", "CHILD", true}, {"CHILD", "ROOT", false}, {"SIBLING", "GRANDCHILD", false}, {"ROOT", " root ", false},
	} {
		if got := index.IsAncestor(tc.ancestor, tc.descendant); got != tc.want {
			t.Errorf("IsAncestor(%q, %q) = %v, want %v", tc.ancestor, tc.descendant, got, tc.want)
		}
	}
	if got := sortedRequirementIDs(index.GetRootRequirements()); !slices.Equal(got, []string{"BLOCKED", "DEP", "ROOT"}) {
		t.Errorf("roots = %v, want [BLOCKED DEP ROOT]", got)
	}
	if got := sortedRequirementIDs(index.GetLeafRequirements()); !slices.Equal(got, []string{"BLOCKED", "DEP", "GRANDCHILD", "SIBLING"}) {
		t.Errorf("leaves = %v, want [BLOCKED DEP GRANDCHILD SIBLING]", got)
	}
}

func TestModuleIndexFiltersReturnExactStatusAndCriticalityMatches(t *testing.T) {
	index, _ := newIndexedRequirementTree(t)
	for _, tc := range []struct {
		name string
		got  []*types.Requirement
		want []string
	}{
		{name: "pending", got: index.FilterByStatus(types.StatusPending), want: []string{"ROOT"}},
		{name: "complete", got: index.FilterByStatus(types.StatusComplete), want: []string{"DEP", "GRANDCHILD", "SIBLING"}},
		{name: "P0", got: index.FilterByCriticality(types.CriticalityP0), want: []string{"DEP", "ROOT"}},
		{name: "critical P0 and P1", got: index.FilterCritical(), want: []string{"CHILD", "DEP", "ROOT", "SIBLING"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sortedRequirementIDs(tc.got); !slices.Equal(got, tc.want) {
				t.Errorf("matches = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestModuleIndexNilReceiverQueries(t *testing.T) {
	var index *ModuleIndex
	if index.GetRequirement("REQ-001") != nil || index.GetModule("/path") != nil {
		t.Fatal("nil index lookups should return nil")
	}
	if index.GetChildren("ROOT") != nil || index.GetDependencies("ROOT") != nil || index.GetBlockedBy("ROOT") != nil || index.FindValidationsByRef("test.go") != nil {
		t.Fatal("nil index relation lookups should return nil")
	}
	if index.AllRequirements() != nil || index.AllRequirementIDs() != nil || index.GetRootRequirements() != nil || index.GetLeafRequirements() != nil {
		t.Fatal("nil index collection queries should return nil")
	}
	if parent, _ := index.GetParent("CHILD"); parent != "" {
		t.Fatal("nil index parent query should return empty ID")
	}
	if index.RequirementCount() != 0 || index.ModuleCount() != 0 || index.HasErrors() || index.IsAncestor("ROOT", "CHILD") {
		t.Fatal("nil index scalar queries should return their zero values")
	}
}

func TestModuleIndexAddModuleRejectsMissingAndDuplicateIDs(t *testing.T) {
	index := NewModuleIndex()
	mustAddModule(t, index, &types.RequirementModule{FilePath: "/test1.json", Requirements: []types.Requirement{{ID: "REQ-001", SourceFile: "/test1.json"}, {}}})
	mustAddModule(t, index, &types.RequirementModule{FilePath: "/test2.json", Requirements: []types.Requirement{{ID: "req-001", SourceFile: "/test2.json"}}})
	if !index.HasErrors() || len(index.Errors) != 2 {
		t.Fatalf("invalid module errors = %v, want missing-ID and duplicate-ID errors", index.Errors)
	}
	if got := index.GetRequirement("REQ-001"); got == nil || got.SourceFile != "/test1.json" {
		t.Errorf("duplicate ID replaced first declaration: %#v", got)
	}
}

func TestModuleIndexDetectsCyclesWithoutReportingAcyclicTrees(t *testing.T) {
	for _, tc := range []struct {
		name       string
		rows       []types.Requirement
		wantCycles bool
	}{
		{name: "acyclic", rows: []types.Requirement{{ID: "A", Children: []string{"B"}}, {ID: "B", Children: []string{"C"}}, {ID: "C"}}},
		{name: "cycle", rows: []types.Requirement{{ID: "A", Children: []string{"B"}}, {ID: "B", Children: []string{"C"}}, {ID: "C", Children: []string{"A"}}}, wantCycles: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index := NewModuleIndex()
			mustAddModule(t, index, &types.RequirementModule{FilePath: "/graph.json", Requirements: tc.rows})
			index.BuildHierarchy()
			cycles := index.DetectCycles()
			if (len(cycles) > 0) != tc.wantCycles {
				t.Fatalf("cycles = %v, want cycle present %v", cycles, tc.wantCycles)
			}
			if tc.wantCycles {
				cycle := cycles[0]
				next := map[string]string{"A": "B", "B": "C", "C": "A"}
				if len(cycle) != 4 || cycle[0] != cycle[len(cycle)-1] {
					t.Fatalf("cycle path = %v, want one closed three-node cycle", cycle)
				}
				for i, id := range cycle[:len(cycle)-1] {
					if next[id] != cycle[i+1] {
						t.Errorf("cycle edge %q -> %q is not declared", id, cycle[i+1])
					}
				}
			}
		})
	}
}

func TestModuleIndexAddModuleNil(t *testing.T) {
	index := NewModuleIndex()
	if err := index.AddModule(nil); err != nil {
		t.Fatalf("nil module should not error: %v", err)
	}
	if index.ModuleCount() != 0 {
		t.Errorf("nil module changed module count: %d", index.ModuleCount())
	}
}

func sortedStrings(values []string) []string {
	result := slices.Clone(values)
	slices.Sort(result)
	return result
}

// --- ParseFlexible tests ---

func TestParseFlexible_ValidModule(t *testing.T) {
	data := []byte(`{
		"_metadata": {"module": "test"},
		"requirements": [
			{
				"id": "REQ-001",
				"title": "Test",
				"status": "pending",
				"validation": [
					{"type": "test", "ref": "test.ts", "status": "implemented"}
				]
			}
		]
	}`)

	module, err := ParseFlexible(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(module.Requirements) != 1 {
		t.Errorf("expected 1 requirement, got: %d", len(module.Requirements))
	}
	if len(module.Requirements[0].Validations) != 1 {
		t.Errorf("expected 1 validation, got: %d", len(module.Requirements[0].Validations))
	}
}

func TestParseFlexible_ValidationsField(t *testing.T) {
	// Test that "validations" (plural) also works
	data := []byte(`{
		"requirements": [
			{
				"id": "REQ-001",
				"validations": [
					{"type": "test", "ref": "test.ts", "status": "planned"}
				]
			}
		]
	}`)

	module, err := ParseFlexible(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(module.Requirements[0].Validations) != 1 {
		t.Errorf("expected 1 validation from 'validations' field, got: %d", len(module.Requirements[0].Validations))
	}
}

func TestParseFlexible_InvalidJSON(t *testing.T) {
	data := []byte(`{invalid json`)

	_, err := ParseFlexible(data)
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestParseFlexible_WithImports(t *testing.T) {
	data := []byte(`{
		"imports": ["01-core/module.json", "02-features/module.json"],
		"requirements": []
	}`)

	module, err := ParseFlexible(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(module.Imports) != 2 {
		t.Errorf("expected 2 imports, got: %d", len(module.Imports))
	}
}

// --- Parser edge cases ---

func TestParser_ParseAll_PartialErrors(t *testing.T) {
	reader := newMemReader()
	reader.files["/valid.json"] = []byte(`{"requirements": [{"id": "REQ-001"}]}`)
	reader.files["/invalid.json"] = []byte(`{invalid}`)

	parser := New(reader)

	files := []discovery.DiscoveredFile{
		{AbsolutePath: "/valid.json", RelativePath: "valid.json"},
		{AbsolutePath: "/invalid.json", RelativePath: "invalid.json"},
	}

	index, err := parser.ParseAll(context.Background(), files)
	// Should not return error - errors are collected in index
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should have 1 valid module and 1 error
	if len(index.Modules) != 1 {
		t.Errorf("expected 1 module, got: %d", len(index.Modules))
	}
	if len(index.Errors) != 1 {
		t.Errorf("expected 1 error, got: %d", len(index.Errors))
	}
}

func TestParser_ParseAll_ContextCancellation(t *testing.T) {
	reader := newMemReader()
	reader.files["/test1.json"] = []byte(`{"requirements": []}`)
	reader.files["/test2.json"] = []byte(`{"requirements": []}`)

	parser := New(reader)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	files := []discovery.DiscoveredFile{
		{AbsolutePath: "/test1.json"},
		{AbsolutePath: "/test2.json"},
	}

	_, err := parser.ParseAll(ctx, files)

	if err != context.Canceled {
		t.Errorf("expected context.Canceled, got: %v", err)
	}
}
