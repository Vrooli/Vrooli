package capacity

import "testing"

func TestAggregateDarwinProcessesGroupsByExecutableAndPreservesUnread(t *testing.T) {
	uses := aggregateDarwinProcesses([]darwinProcessUsage{
		{PID: 1, Name: "/usr/bin/node", Tasks: 4, ResidentBytes: 1000, CPUMicros: 100, Readable: true},
		{PID: 2, Name: "node", Tasks: 2, ResidentBytes: 500, CPUMicros: 50, Readable: true},
		{PID: 3, Name: "/usr/bin/python3", Tasks: -1, ResidentBytes: 800, CPUMicros: 20, Readable: false},
		{PID: 4, Name: "", Tasks: 1, ResidentBytes: 1, CPUMicros: 1},
	})
	if len(uses) != 2 {
		t.Fatalf("uses = %+v", uses)
	}
	byPath := map[string]ScopeUse{}
	for _, use := range uses {
		byPath[use.Path] = use
	}
	node := byPath["/darwin/node"]
	if node.Tasks != 6 || node.ChargedBytes != 1500 || node.CPUMicros != 150 || node.SwapBytes != -1 {
		t.Fatalf("node aggregate = %+v", node)
	}
	python := byPath["/darwin/python3"]
	if python.Tasks != -1 || python.ChargedBytes != 800 {
		t.Fatalf("python aggregate = %+v", python)
	}
}
