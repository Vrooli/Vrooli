package stats

import "encoding/json"

type timingStatsJSON TimingStats
type agentStatsJSON AgentStats

// MarshalJSON omits the execution mean until the engine has real duration
// samples. The zero value from avgFloat on an empty sample is not a measured
// zero-minute execution and must not become a dashboard reading.
func (s TimingStats) MarshalJSON() ([]byte, error) {
	mean := sampledMean(s.AvgExecutionMinutes, s.ExecutionDurationSamples)
	return json.Marshal(struct {
		timingStatsJSON
		AvgExecutionMinutes *float64 `json:"avg_execution_minutes,omitempty"`
	}{timingStatsJSON(s), mean})
}

// AgentStats carries the same mean for the historical REST contract used by
// Command Center. Keep the sample qualification identical at both paths.
func (s AgentStats) MarshalJSON() ([]byte, error) {
	mean := sampledMean(s.AvgExecutionMinutes, s.ExecutionDurationSamples)
	return json.Marshal(struct {
		agentStatsJSON
		AvgExecutionMinutes *float64 `json:"avg_execution_minutes,omitempty"`
	}{agentStatsJSON(s), mean})
}

func sampledMean(value float64, samples int) *float64 {
	if samples <= 0 {
		return nil
	}
	return &value
}
