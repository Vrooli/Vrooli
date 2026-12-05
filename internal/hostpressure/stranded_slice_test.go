package hostpressure

import "testing"

func TestStrandedBySliceSeparatesContainedFromUnmanaged(t *testing.T) {
	processes := []Process{
		{PID: 1, Name: "codex", Resident: 100, Swapped: 900, Scope: "vrooli-agents.slice"},
		{PID: 2, Name: "codex", Resident: 100, Swapped: 500, Scope: "vrooli-agents.slice"},
		{PID: 3, Name: "ChatGPT", Resident: 100, Swapped: 700, Scope: "app.slice"},
		{PID: 4, Name: "kthread", Resident: 100, Swapped: 800},
		{PID: 5, Name: "sleeper", Resident: 500, Swapped: 100, Scope: "app.slice"},
	}
	groups := StrandedBySlice(processes, 2)
	if len(groups) != 3 {
		t.Fatalf("groups = %+v", groups)
	}
	// Largest swap first: agent 1400, unknown 800, app 700.
	if groups[0].Slice != "vrooli-agents.slice" || groups[0].Swapped != 1400 || groups[0].Processes != 2 {
		t.Fatalf("contained group = %+v", groups[0])
	}
	if !groups[0].Managed {
		t.Fatal("vrooli-agents.slice must be managed")
	}
	// A process with no readable scope is unknown, not "uncontained": an
	// unread platform must never inflate the action-required number.
	if groups[1].Slice != "(unknown)" || groups[1].Managed {
		t.Fatalf("unknown group = %+v", groups[1])
	}
	if groups[2].Slice != "app.slice" || groups[2].Managed {
		t.Fatalf("unmanaged group = %+v", groups[2])
	}
	// The non-stranded process (500 resident / 100 swap) is excluded.
	for _, group := range groups {
		if group.Processes > 2 {
			t.Fatalf("non-stranded process counted: %+v", group)
		}
	}
}
