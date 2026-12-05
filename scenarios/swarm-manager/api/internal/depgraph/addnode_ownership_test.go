package depgraph

import "testing"

func TestAddNodeOwnsDependencyList(t *testing.T) {
	deps := []string{"a"}
	g := New()
	g.AddNode("child", deps)
	g.AddNode("a", nil)
	g.AddNode("replacement", nil)

	deps[0] = "replacement"

	want := [][2]string{{"child", "a"}}
	if got := g.Edges(); len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("mutating the input dependencies changed graph edges: got %v, want %v", got, want)
	}
}
