package gomodreconcile

import (
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"path/filepath"
	"testing"
)

func TestLoadTopologyObservesNewScenario(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	if _, err := LoadTopology(fixture.Root); err != nil {
		t.Fatal(err)
	}
	fixture.WriteScenarioStub(t, "new-scenario")
	dir := filepath.Join(fixture.Root, "scenarios", "new-scenario", "api")
	writeModule(t, dir, "module example.com/new-scenario\n\ngo 1.25.0\n", nil)
	topo, err := LoadTopology(fixture.Root)
	if err != nil {
		t.Fatal(err)
	}
	if topo["example.com/new-scenario"] != dir {
		t.Fatalf("new module absent from cached topology: %q", topo["example.com/new-scenario"])
	}
}
