package orchestration

import (
	"testing"

	"agent-manager/internal/domain"
	"agent-manager/internal/transcriptindex"
)

func TestOpenCodeArchiveUsesDeclaredRunner(t *testing.T) {
	// Discovery already identified this SQLite projection. Short or user-only
	// archives may contain no streaming events for a detector to recognize.
	host := &transcriptIndexHost{}
	got, score, err := host.runnerType(transcriptindex.FileRow{Harness: "opencode"})
	if err != nil || got != domain.RunnerTypeOpenCode || score != 1 {
		t.Fatalf("OpenCode archive runner = %q score %v error %v", got, score, err)
	}
}
