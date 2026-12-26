package vroolicli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/vrooli/vrooli/internal/shell"
)

func TestUXTimelineJoinsOnlyTheRequestedSelectionAndKeepsClocksSeparate(t *testing.T) {
	const selection = "f088e109-e809-4e77-b899-7b5dfad033cd"
	for _, mismatched := range []bool{false, true} {
		t.Run(fmt.Sprintf("mismatched=%t", mismatched), func(t *testing.T) {
			root, _ := uxReportFixture(t, 0)
			app := newRuntimeTestApp(t, root)
			app.LookPathFn = func(name string) (string, error) { return name, nil }
			var calls []string
			var callsMu sync.Mutex
			browserStarted, serverStarted := make(chan struct{}), make(chan struct{})
			app.RunScenarioSubprocess = func(spec shell.Spec) error {
				callsMu.Lock()
				calls = append(calls, spec.Name)
				callsMu.Unlock()
				if spec.Name == "node" {
					close(browserStarted)
					select {
					case <-serverStarted:
					case <-spec.Context.Done():
						return spec.Context.Err()
					}
					if got := strings.Join(spec.Args[1:], " "); !strings.Contains(got, "trace --json --scenario git-control-tower --operation queue-admission --selection "+selection) {
						return fmt.Errorf("browser request = %q", got)
					}
					_, err := fmt.Fprintf(spec.Stdout, `{"scenario":"git-control-tower","operation":"queue-admission","selectionId":%q,"attempts":[{"startedAt":1,"durationMs":257,"status":"failed","failure":"outcome_unknown","source":"human","build":"fixture"},{"startedAt":2,"durationMs":null,"status":"incomplete","step":"receipt_lookup","source":"unknown","build":null}],"malformed":0}`, selection)
					return err
				}
				close(serverStarted)
				select {
				case <-browserStarted:
				case <-spec.Context.Done():
					return spec.Context.Err()
				}
				want := []string{"message", "timeline", selection, "--repo-id", "repo-1", "--json"}
				if spec.Name != "git-control-tower" || !reflect.DeepEqual(spec.Args, want) {
					return fmt.Errorf("server request = %s %v", spec.Name, spec.Args)
				}
				if mismatched {
					_, err := io.WriteString(spec.Stdout, `{"selection_id":"other","entry_id":"unexpected","queue_accepted_at":"2026-12-09T06:00:00Z"}`)
					return err
				}
				_, err := fmt.Fprintf(spec.Stdout, `{"selection_id":%q,"entry_id":"entry-1","queue_accepted_at":"2026-12-09T06:00:00Z","first_staged_at":"2026-12-09T05:59:59Z","stage_apply_started_at":"2026-12-09T06:00:00.150Z","stage_apply_returned_at":"2026-12-09T06:00:00.250Z","job_created_at":"2026-12-09T06:00:00Z","provider_start_call_started_at":"2026-12-09T06:00:00.005Z","provider_start_call_returned_at":"2026-12-09T06:00:00.045Z","execution_started":false,"unexpected":"raw"}`, selection)
				return err
			}
			var stdout, stderr bytes.Buffer
			args := []string{"ux", "timeline", "--selection", selection, "--repo-id", "repo-1", "--json"}
			if exit := app.Runner().Run(args, &stdout, &stderr); exit != 0 {
				t.Fatalf("exit = %d, stderr = %q", exit, stderr.String())
			}
			var result uxTimeline
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatalf("parse %q: %v", stdout.String(), err)
			}
			if len(calls) != 2 || calls[0] == calls[1] || result.Correlation != "selection_only" ||
				result.Browser == nil || len(result.Browser.Attempts) != 2 || result.Browser.Attempts[1].DurationMS != nil {
				t.Fatalf("browser evidence changed or extra reads: %v / %+v", calls, result)
			}
			var human bytes.Buffer
			if err := printUXTimeline(&human, result); err != nil || !strings.Contains(human.String(), "acknowledgement uncertain") ||
				!strings.Contains(human.String(), "queue receipt lookup incomplete") {
				t.Fatalf("uncertain acknowledgement obscured: %q, %v", human.String(), err)
			}

			if mismatched {
				if result.ServerState != "invalid_receipt" || result.Admission != "uncertain" || result.Server != nil || result.ProviderCallMS != nil {
					t.Fatalf("mismatched receipt retained: %+v", result)
				}
				return
			}
			if result.Admission != "server_confirmed" || result.Server == nil || result.Server.ExecutionStarted == nil || *result.Server.ExecutionStarted ||
				result.ProviderCallMS == nil || *result.ProviderCallMS != 40 || strings.Contains(stdout.String(), "unexpected") {
				t.Fatalf("server proof is not truthful: %s", stdout.String())
			}
			intervals := make(map[string]uxQueueInterval)
			for _, interval := range result.ServerIntervals {
				intervals[interval.Name] = interval
			}
			if stage := intervals["queue_to_first_stage"]; stage.State != "invalid_stamp" || stage.DurationMS != nil {
				t.Fatalf("reversed stage observation: %+v", stage)
			}
			for name, expected := range map[string]int64{"queue_to_successful_stage_apply": 150, "successful_stage_apply": 100} {
				if interval := intervals[name]; interval.DurationMS == nil || *interval.DurationMS != expected {
					t.Fatalf("incorrect stage timing for %s: %+v", name, interval)
				}
			}
			if auth := intervals["authorization_to_job"]; auth.State != "missing_stamp" || auth.DurationMS != nil {
				t.Fatalf("missing authorization observation: %+v", auth)
			}
			if queue := intervals["queue_to_job"]; queue.State != "observed" || queue.DurationMS == nil || *queue.DurationMS != 0 {
				t.Fatalf("valid zero interval: %+v", queue)
			}

		})
	}
}

func TestQueueAdmissionEvidencePreservesAmbiguousFirstAttempt(t *testing.T) {
	unknown := uxBrowserAttempt{Status: "failed", Failure: "outcome_unknown"}
	overlap := uxBrowserAttempt{Status: "failed", Failure: "overlap"}
	for _, test := range []struct {
		want     string
		attempts []uxBrowserAttempt
	}{
		{"unobserved", nil},
		{"overlap_rejected", []uxBrowserAttempt{overlap}},
		{"uncertain", []uxBrowserAttempt{unknown, overlap}},
		{"uncertain", []uxBrowserAttempt{{Status: "incomplete"}}},
		{"uncertain", []uxBrowserAttempt{unknown, {Status: "failed", Step: "receipt_lookup"}}},
		{"browser_acknowledged", []uxBrowserAttempt{unknown, {Status: "succeeded", Step: "receipt_lookup"}}},
	} {
		if got := queueAdmissionEvidence(nil, &uxBrowserTrace{Attempts: test.attempts}); got != test.want {
			t.Errorf("attempts %+v gave %q, want %q", test.attempts, got, test.want)
		}
	}
}

func TestActionToAcknowledgementRequiresSuccessfulAdmissionAttempt(t *testing.T) {
	before, request := int64(12), int64(145)
	attempt := uxBrowserAttempt{Status: "succeeded", ActionToRequestMS: &before, DurationMS: &request}
	if got := actionToAcknowledgement(attempt); got == nil || *got != 157 {
		t.Fatalf("expected 157 ms from action to acknowledgement, got %v", got)
	}
	for _, change := range []func(*uxBrowserAttempt){
		func(a *uxBrowserAttempt) { a.Step = "receipt_lookup" },
		func(a *uxBrowserAttempt) { a.Status = "failed" },
		func(a *uxBrowserAttempt) { a.ActionToRequestMS = nil },
	} {
		modified := attempt
		change(&modified)
		if got := actionToAcknowledgement(modified); got != nil {
			t.Errorf("reported acknowledgement for %+v", modified)
		}
	}
}
