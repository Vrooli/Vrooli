package config

import "testing"

func TestGoalLoopSettingsAreBoundedAndIsolated(t *testing.T) {
	s := DefaultOrchestrationSettings()
	s.GoalLoop.ModelWindows = map[string]int64{"model": 1000}
	copy := cloneOrchestrationSettings(s)
	copy.GoalLoop.ModelWindows["model"] = 0
	if s.GoalLoop.ModelWindows["model"] != 1000 || copy.GoalLoop.Validate() == nil {
		t.Fatal("invalid or aliased model window")
	}
	s.GoalLoop.CompactPercent = 101
	if s.GoalLoop.Validate() == nil {
		t.Fatal("accepted impossible compaction threshold")
	}
}
