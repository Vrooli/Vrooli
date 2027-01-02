package stats

import (
	"encoding/json"
	"testing"
)

func TestExecutionMeansAreAbsentUntilTheyHaveSamples(t *testing.T) {
	for _, tc := range []struct {
		name    string
		value   any
		field   string
		present bool
	}{
		{name: "timing without samples", value: TimingStats{AvgExecutionMinutes: 0, ExecutionDurationSamples: 0}, field: "avg_execution_minutes"},
		{name: "agent without samples", value: AgentStats{AvgExecutionMinutes: 0, ExecutionDurationSamples: 0}, field: "avg_execution_minutes"},
		{name: "timing measured zero", value: TimingStats{AvgExecutionMinutes: 0, ExecutionDurationSamples: 1}, field: "avg_execution_minutes", present: true},
		{name: "agent measured mean", value: AgentStats{AvgExecutionMinutes: 24.5, ExecutionDurationSamples: 2}, field: "avg_execution_minutes", present: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			_, present := fields[tc.field]
			if present != tc.present {
				t.Fatalf("%s present=%t; json=%s", tc.field, present, raw)
			}
		})
	}
}

func TestStatsResponseQualifiesBothMeanPathsWithTheSameSampleCount(t *testing.T) {
	for _, tc := range []struct {
		name    string
		samples int
		present bool
	}{
		{name: "empty duration history", samples: 0},
		{name: "measured duration history", samples: 2, present: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := StatsResponse{
				Agent:  AgentStats{AvgExecutionMinutes: 0, ExecutionDurationSamples: tc.samples},
				Timing: TimingStats{AvgExecutionMinutes: 0, ExecutionDurationSamples: tc.samples},
			}
			raw, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			for _, section := range []string{"agent", "timing"} {
				var stats map[string]json.RawMessage
				if err := json.Unmarshal(fields[section], &stats); err != nil {
					t.Fatal(err)
				}
				_, present := stats["avg_execution_minutes"]
				if present != tc.present {
					t.Errorf("%s.avg_execution_minutes present=%t; json=%s", section, present, raw)
				}
			}
		})
	}
}
