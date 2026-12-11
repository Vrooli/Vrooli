package depgraph

import "testing"

func TestAddNodeOwnsReplacementDependencyList(t *testing.T) {
	g := New()
	g.AddNode("child", []string{"old"})
	g.AddNode("old", nil)
	g.AddNode("new", nil)

	replacementDeps := []string{"new"}
	g.AddNode("child", replacementDeps)
	replacementDeps[0] = "old"

	want := [][2]string{{"child", "new"}}
	if got := g.Edges(); len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("mutating replacement dependencies changed graph edges: got %v, want %v", got, want)
	}
}
