package pipeline

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"audio-tools/internal/capabilities"
)

type constrainedWhisper struct{ busy, calls int }

func (c *constrainedWhisper) Check(ctx context.Context) (capabilities.Status, string) {
	result := c.CheckResult(ctx)
	return result.Status, result.Message
}
func (c *constrainedWhisper) CheckResult(context.Context) capabilities.CheckResult {
	c.calls++
	if c.calls <= c.busy {
		return capabilities.CheckResult{Status: capabilities.StatusUnavailable, ReasonCode: capabilities.WhisperRetryLater}
	}
	return capabilities.CheckResult{Status: capabilities.StatusAvailable}
}

func TestWhisperBusyWaitsForAdmissionWithoutStartingAWorker(t *testing.T) {
	for _, tc := range []struct {
		name    string
		busy    int
		budget  time.Duration
		want    bool
		calls   int
		elapsed time.Duration
	}{
		{"clears", 2, 5 * time.Second, true, 3, 4 * time.Second},
		{"deadline", 5, 5 * time.Second, false, 3, 5 * time.Second},
		{"bounded", 10, time.Minute, false, 4, 6 * time.Second},
		{"cancel", 1, time.Second, false, 1, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				checker := &constrainedWhisper{busy: tc.busy}
				caps := capabilities.NewRegistry([]capabilities.Def{{ID: "whisper-stt", Name: "Whisper STT"}}, map[string]capabilities.Checker{"whisper-stt": checker}, time.Hour)
				ens := &fakeEnsurer{}
				s := NewWhisperTranscriber(caps, "", nil, nil)
				s.SetBackendEnsurer(ens, "whisper")
				s.SetAutoEnsure(true)
				ctx, cancel := context.WithTimeout(t.Context(), tc.budget)
				defer cancel()
				start := time.Now()
				got := s.EnsureWhisperAvailable(ctx)
				if elapsed := time.Since(start); got != tc.want || ens.calls != 0 || checker.calls != tc.calls || elapsed != tc.elapsed {
					t.Fatalf("available=%t attempts=%d starts=%d elapsed=%v", got, checker.calls, ens.calls, elapsed)
				}
			})
		})
	}
}
