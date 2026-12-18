package trustfloor

import "strings"

// RealtimeLatencyOwnerField is reserved to the automated soak writer.
// External evidence can document diagnostics but cannot speak as that owner.
const RealtimeLatencyOwnerField = "audio_tools_realtime_latency"

const (
	MinimumRealtimeLatencyAttempts = 30
	MinimumRealtimeLatencyDuration = 60 * 60 * 1000
)

var realtimeLatencyAssertions = [...]string{
	"capture_ready_latency",
	"first_partial_latency_stable",
	"committed_text_lag_stable",
	"continuous_interim_text_visible",
	"stop_to_final_tail_latency",
}

// RealtimeLatencyAssertions returns the observations required to qualify
// interactive latency through the platform's paced browser harness.
func RealtimeLatencyAssertions() []string {
	return append([]string(nil), realtimeLatencyAssertions[:]...)
}

// RealtimeLatencyProof carries the owner-produced observations separately
// from the compatibility claim and the evidence row's Passed flag.
type RealtimeLatencyProof struct {
	DurationMs   int64             `json:"duration_ms"`
	Attempts     int               `json:"attempts"`
	Observations map[string]string `json:"observations"`
}

func (p RealtimeLatencyProof) Complete() bool {
	if p.DurationMs < MinimumRealtimeLatencyDuration || p.Attempts < MinimumRealtimeLatencyAttempts {
		return false
	}
	for _, assertion := range realtimeLatencyAssertions {
		if strings.TrimSpace(p.Observations[assertion]) == "" {
			return false
		}
	}
	return true
}
