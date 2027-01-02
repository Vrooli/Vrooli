package wiring

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	agentconfig "agent-manager/internal/config"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/runreport"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/eventbus"
	eventspb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain"
	"google.golang.org/protobuf/encoding/protojson"
)

const receiptSummaryQueryLimit = 100

type receiptCaptureDeclaration struct {
	Policies []struct {
		TargetScenario string `json:"targetScenario"`
	} `json:"policies"`
}

type receiptRuntimeReader func(context.Context, string) (eventbus.RuntimeState, error)

func receiptCaptureDeclarationPath() (string, error) {
	return agentconfig.ScenarioSourcePath(".vrooli", "vrooli-events", "receipt-capture.json")
}

func receiptCaptureTargets() ([]string, error) {
	path, err := receiptCaptureDeclarationPath()
	if err != nil {
		return nil, err
	}
	return declaredReceiptTargets(path)
}

func declaredReceiptTargets(path string) ([]string, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read receipt capture declaration: %w", err)
	}
	var declaration receiptCaptureDeclaration
	if err := json.Unmarshal(body, &declaration); err != nil {
		return nil, fmt.Errorf("decode receipt capture declaration: %w", err)
	}
	unique := map[string]struct{}{}
	for _, policy := range declaration.Policies {
		if target := strings.TrimSpace(policy.TargetScenario); target != "" {
			unique[target] = struct{}{}
		}
	}
	targets := make([]string, 0, len(unique))
	for target := range unique {
		targets = append(targets, target)
	}
	sort.Strings(targets)
	return targets, nil
}

func productionReceiptRuntimeReader(ctx context.Context, target string) (eventbus.RuntimeState, error) {
	baseURL, err := discovery.ResolveScenarioURLDefault(ctx, target)
	if err != nil {
		return eventbus.RuntimeState{}, err
	}
	return eventbus.ReadRuntimeState(ctx, baseURL, &http.Client{Timeout: 2 * time.Second})
}

// receiptRuntimeAvailability preserves the existing report vocabulary while
// making the former ambiguous empty ledger actionable. A target that has never
// received a policy is unavailable; a connected target with no policy is a
// policy declaration gap; only an armed target can honestly be unobserved.
func receiptRuntimeAvailability(ctx context.Context, targets []string, read receiptRuntimeReader) (runreport.ReceiptSummary, bool) {
	if len(targets) == 0 {
		return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityPolicyAbsent, Reason: "agent-manager declares no receipt capture targets"}}, true
	}
	if read == nil {
		return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnavailable, Reason: "receipt runtime state reader is not configured"}}, true
	}
	for _, target := range targets {
		state, err := read(ctx, target)
		if err != nil {
			return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnavailable, Reason: fmt.Sprintf("receipt runtime for %s is unavailable", target)}}, true
		}
		switch state.State {
		case "never_connected":
			return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnavailable, Reason: fmt.Sprintf("receipt runtime for %s has never connected to vrooli-events", target)}}, true
		case "connected_empty":
			return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityPolicyAbsent, Reason: fmt.Sprintf("receipt runtime for %s is connected but has no capture policies", target)}}, true
		case "stale":
			return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnavailable, Reason: fmt.Sprintf("receipt runtime for %s has a stale policy snapshot", target)}}, true
		case "armed":
			if !state.Armed {
				return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnavailable, Reason: fmt.Sprintf("receipt runtime for %s is not armed", target)}}, true
			}
		default:
			return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnavailable, Reason: fmt.Sprintf("receipt runtime for %s reported unknown state %q", target, state.State)}}, true
		}
	}
	return runreport.ReceiptSummary{}, false
}

// A missing/invalid declaration is unavailable evidence, not a declaration
// that intentionally contains no capture policies.
func receiptCaptureAvailability(ctx context.Context, targets []string, runtime receiptRuntimeReader, declarationErr error) (runreport.ReceiptSummary, bool) {
	if declarationErr != nil {
		return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnavailable, Reason: "receipt capture declaration unavailable: " + declarationErr.Error()}}, true
	}
	return receiptRuntimeAvailability(ctx, targets, runtime)
}

func newReceiptSummaryReader(receipts eventbus.Client, targets []string, runtime receiptRuntimeReader, declarationErr error) orchestration.ReceiptSummaryReader {
	return orchestration.ReceiptSummaryReaderFunc(func(ctx context.Context, id uuid.UUID) (runreport.ReceiptSummary, error) {
		if !receipts.Enabled() {
			return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnavailable, Reason: "vrooli-events observations are not configured"}}, nil
		}
		observations, err := receipts.ReceiptQuery(ctx, id.String(), receiptSummaryQueryLimit)
		if err != nil {
			return runreport.ReceiptSummary{}, err
		}
		// The Events query endpoint returns only an array, without a total or
		// continuation token. A full page therefore cannot prove that the run's
		// receipt set is complete. Keep the observed rows, but never present a
		// cap-sized response as a complete receipt ledger.
		queryCapped := len(observations) >= receiptSummaryQueryLimit
		verified := 0
		invalidRows := 0
		eventIDs := []string{}
		calls := []runreport.CrossScenarioCall{}
		for _, raw := range observations {
			envelope := &eventspb.EventEnvelope{}
			if protojson.Unmarshal(raw, envelope) != nil || strings.TrimSpace(envelope.EventId) == "" || envelope.EventType != eventbus.ReceiptEventType || envelope.Correlation == nil || envelope.Correlation.AgentRunId != id.String() {
				// ReceiptQuery is scoped to one run and event type. A row that
				// cannot be decoded or violates either identity is not evidence of
				// an empty receipt set: it means this read is incomplete or stale.
				invalidRows++
				continue
			}
			call := runreport.CrossScenarioCall{TargetScenario: envelope.GetTarget().GetScenario(), Operation: envelope.GetTarget().GetOperation(), ReceiptEventID: envelope.EventId}
			attributionVerified := envelope.GetAttribution() != nil && envelope.GetAttribution().GetVerified()
			if occurredAt := envelope.GetOccurredAt(); occurredAt != nil {
				call.OccurredAt = occurredAt.AsTime()
			}
			receipt := &eventspb.ReceiptData{}
			if envelope.GetData() != nil && envelope.GetData().UnmarshalTo(receipt) == nil {
				call.Outcome, call.StatusCode, call.DurationMS = receipt.GetOutcome(), receipt.GetStatusCode(), receipt.GetDurationMs()
				call.PolicyVersion = receipt.GetPolicyVersion()
				call.Verified = attributionVerified
				if call.Verified {
					call.MatchConfidence, call.MatchReason = "exact", "verified agent-run correlation"
				} else {
					call.MatchConfidence, call.MatchReason = "unmatched", "receipt correlation is not verified"
				}
				if receipt.GetProjection() != nil {
					call.Projection, call.ProjectionDropCount = boundProjection(receipt.GetProjection().AsMap())
				}
			} else {
				invalidRows++
				call.Verified = false
				call.MatchConfidence, call.MatchReason = "unmatched", "receipt payload is missing or invalid"
			}
			calls = append(calls, call)
			if call.Verified {
				verified++
				eventIDs = append(eventIDs, envelope.EventId)
			}
		}
		if invalidRows > 0 {
			reason := fmt.Sprintf("%d of %d receipt rows were malformed or had mismatched event/run identity", invalidRows, len(observations))
			if queryCapped {
				reason += "; receipt query also reached its 100-record bound, so additional receipts may be unobserved"
			}
			return runreport.ReceiptSummary{
				Availability:   runreport.Availability{State: runreport.AvailabilityDegraded, Reason: reason},
				Count:          verified,
				UnmatchedCount: len(calls) - verified,
				EventIDs:       eventIDs,
				Calls:          calls,
			}, nil
		}
		if verified == 0 {
			if queryCapped {
				return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityDegraded, Reason: "receipt query reached its 100-record bound; additional receipts may be unobserved"}, Calls: calls, UnmatchedCount: len(calls)}, nil
			}
			if summary, decisive := receiptCaptureAvailability(ctx, targets, runtime, declarationErr); decisive {
				summary.Calls, summary.UnmatchedCount = calls, len(calls)
				return summary, nil
			}
			return runreport.ReceiptSummary{Availability: runreport.Availability{State: runreport.AvailabilityUnobserved, Reason: "no verified receipts correlated to this run"}, Calls: calls, UnmatchedCount: len(calls)}, nil
		}
		availability := runreport.Availability{State: runreport.AvailabilityAvailable}
		if queryCapped {
			availability = runreport.Availability{State: runreport.AvailabilityDegraded, Reason: "receipt query reached its 100-record bound; additional receipts may be unobserved"}
		}
		return runreport.ReceiptSummary{Availability: availability, Count: verified, UnmatchedCount: len(calls) - verified, EventIDs: eventIDs, Calls: calls}, nil
	})
}

// boundProjection keeps a receipt projection within 16 keys and 2 KiB, returning
// how many entries it dropped so the report can mark the projection oversized.
func boundProjection(projection map[string]any) (map[string]any, int) {
	if len(projection) == 0 {
		return nil, 0
	}
	out := map[string]any{}
	dropped := 0
	for key, value := range projection {
		if len(out) >= 16 {
			dropped++
			continue
		}
		candidate := make(map[string]any, len(out)+1)
		for k, v := range out {
			candidate[k] = v
		}
		candidate[key] = value
		body, _ := json.Marshal(candidate)
		if len(body) > 2048 {
			dropped++
			continue
		}
		out[key] = value
	}
	return out, dropped
}
