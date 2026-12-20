package prose

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type timingRangeGateway struct {
	lengths []int
	calls   []GatewayRequest
}

func (g *timingRangeGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	result := make([]GatewayCandidate, 0, q.K)
	for i := 0; i < q.K; i++ {
		length := g.lengths[(len(g.calls)-1+i)%len(g.lengths)]
		result = append(result, GatewayCandidate{Text: strings.Repeat("spoken ", length), Model: "test", Provider: "test"})
	}
	return result, nil
}

func TestDurationRangeWritingLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		lengths      []int
	}{
		{"both inside range", "done", []int{150, 180}},
		{"one below range", "failed", []int{139, 180}},
		{"one above range", "failed", []int{150, 211}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, _ := newTestService(t)
			gateway := &timingRangeGateway{lengths: tc.lengths}
			service.gateway = gateway
			studio := NewStudio(service)
			studio.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
			_, err := studio.PutSituation(t.Context(), Situation{ID: "timed-test", Title: "Timed", Instructions: "Write narration", WordsPerMinute: 140})
			require.NoError(t, err)
			run, err := studio.Submit(t.Context(), Brief{Message: "Create two video scripts, 60 to 90 seconds each.", Situation: "timed-test", Count: 2}, false)
			require.NoError(t, err)
			require.NoError(t, studio.next(t.Context()))
			saved, err := studio.Run(t.Context(), run.ID)
			require.NoError(t, err)
			require.Equal(t, tc.status, saved.Status, saved.Error)
			require.Equal(t, &NarrationTiming{Pace: 140, Target: 175, Min: 140, Max: 210}, saved.Timing)
			require.Contains(t, gateway.calls[0].Instruction, "Aim for 175 words")
			require.Contains(t, gateway.calls[0].Instruction, "140 to 210 words")
			if tc.status == "failed" {
				require.Contains(t, saved.Error, "140 to 210")
			}
		})
	}
}

func TestDurationRangeForms(t *testing.T) {
	for _, input := range []string{"60 to 90 seconds", "60–90 seconds", "60 seconds to 1.5 minutes", "1-1.5 minutes"} {
		t.Run(input, func(t *testing.T) {
			require.Equal(t, &NarrationTiming{Pace: 140, Target: 175, Min: 140, Max: 210}, narrationTiming(input, 140))
		})
	}
	require.Equal(t, &NarrationTiming{Pace: 140, Target: 70, Min: 63, Max: 77}, narrationTiming("30 seconds followed by 60 to 90 seconds", 140))
}
