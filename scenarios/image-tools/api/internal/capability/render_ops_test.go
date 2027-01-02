package capability

import (
	"os"
	"path/filepath"
	"testing"

	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
)

// A change to a tool or its controls must reach the generated CLI.
func TestGeneratedOpsCLICommandsUpToDate(t *testing.T) {
	want, err := RenderOpsCLI()
	if err != nil {
		t.Fatalf("RenderOpsCLI: %v", err)
	}
	path := filepath.Join("..", "..", "..", "cli", "domains", "ops", "commands.generated.go")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read generated ops CLI table %s: %v (run `make capability-gen`)", path, err)
	}
	if string(got) != want {
		t.Fatalf("generated ops CLI command table is stale; run `make capability-gen` from the scenario root")
	}
}

// Discoverability of new tools does not depend on adding an OpParams member.
// Existing wire members still have to resolve to a declared compute tool.
func TestDeterministicWireCoverage(t *testing.T) {
	oneof := (&opsv1.OpParams{}).ProtoReflect().Descriptor().Oneofs().ByName("op")
	for i := 0; i < oneof.Fields().Len(); i++ {
		member := oneof.Fields().Get(i)
		m, ok := Get(string(member.Name()))
		if !ok || m.Engine != EngineCompute {
			t.Errorf("unknown wire operation %s", member.Name())
			continue
		}
		fields := map[string]bool{}
		for _, s := range m.Settings {
			fields[s.ID] = true
		}
		members := member.Message().Fields()
		for j := 0; j < members.Len(); j++ {
			name := string(members.Get(j).Name())
			if !fields[name] {
				t.Errorf("existing wire setting %s.%s disappeared", m.ID, name)
			}
		}
	}
}
