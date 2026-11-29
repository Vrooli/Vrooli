package planlog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"connectrpc.com/connect"

	"plan-manager/internal/httpc"
	planmodel "plan-manager/internal/planmodel"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/memoryclient"
)

const (
	scenarioQASystem   = "scenario-qa" // Legacy references stored on existing plan logs.
	swarmManagerSystem = "swarm-manager"
	swarmRecordsAPI    = "/api/v1/records"
)

// URLResolver resolves local scenario API URLs. Production uses
// api-core/discovery; tests inject a static resolver.
type URLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}

// NewMemoryBugReporter records Plan Manager bug observations in Vrooli Memory.
func NewMemoryBugReporter(doer httpc.Doer, resolver URLResolver) BugReporter {
	return &memoryBugReporter{client: memoryclient.New(doer, resolver)}
}

// NewSwarmRecordWriter returns the live Swarm Manager record writer.
func NewSwarmRecordWriter(doer httpc.Doer, resolver URLResolver) RecordWriter {
	return &swarmRecordWriter{doer: defaultDoer(doer), resolver: defaultResolver(resolver)}
}

func defaultDoer(doer httpc.Doer) httpc.Doer {
	if doer != nil {
		return doer
	}
	return http.DefaultClient
}

func defaultResolver(resolver URLResolver) URLResolver {
	if resolver != nil {
		return resolver
	}
	return discovery.NewResolver(discovery.ResolverConfig{})
}

type memoryBugReporter struct {
	client *memoryclient.Client
}

func (r *memoryBugReporter) FileBug(ctx context.Context, entry Entry) (DownstreamRef, error) {
	ref := DownstreamRef{System: memoryclient.Scenario, Kind: "observation"}
	parts := []string{firstNonEmpty(entry.Title, "Plan Manager defect observation")}
	if entry.Bug.Actual != "" {
		parts = append(parts, "Observed: "+entry.Bug.Actual)
	}
	if entry.Bug.Expected != "" {
		parts = append(parts, "Expected: "+entry.Bug.Expected)
	}
	parts = append(parts, trimmedNonEmpty([]string{entry.Detail, entry.Bug.Description})...)
	evidence, err := json.Marshal(map[string]any{
		"source": "plan-manager", "entry_id": entry.ID, "observed_at": entry.CreatedAt,
		"plan_id": entry.PlanID, "execution_id": entry.ExecutionID, "phase_id": entry.PhaseID,
		"promoted_from_id": entry.PromotedFromID, "run_id": entry.AttributionRunID,
		"command": entry.SourceCommand, "links": entry.Evidence,
		"reproduction": entry.Bug.Repro, "context": entry.Bug.Context,
		"severity":        firstNonEmpty(entry.Bug.Severity, string(entry.Severity)),
		"reported_signal": entry.Bug.SignalType, "caveats": entry.Bug.HonestyFlags,
	})
	if err != nil {
		return ref, fmt.Errorf("encode plan log evidence: %w", err)
	}
	id, err := r.client.Remember(ctx, memoryclient.Observation{
		Text: strings.Join(parts, "\n\n"), Evidence: string(evidence), RoutingHint: "defect",
		RequestKey: "plan-manager/plan-log/" + entry.ID,
	})
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeInternal, connect.CodeUnknown:
			return ref, ErrDownstreamUnavailable{System: memoryclient.Scenario, Reason: err.Error()}
		default:
			return ref, err
		}
	}
	ref.Reference = id
	ref.Detail = "Observation recorded in Vrooli Memory."
	return ref, nil
}

type swarmRecordWriter struct {
	doer     httpc.Doer
	resolver URLResolver
}

func (w *swarmRecordWriter) WriteRecord(ctx context.Context, entry Entry) (DownstreamRef, error) {
	ref := DownstreamRef{System: swarmManagerSystem, Kind: "record"}
	baseURL, err := w.resolve(ctx)
	if err != nil {
		return ref, ErrDownstreamUnavailable{System: swarmManagerSystem, Reason: err.Error()}
	}
	result, err := w.capture(ctx, baseURL, entry)
	if err != nil {
		return ref, err
	}
	ref.Reference = result.Record.ID
	ref.Capture = planmodel.CaptureDisposition{State: result.Disposition, DraftID: result.DraftID, Needs: result.Needs, Invalid: result.Invalid, Warnings: result.Warnings, NextAction: result.NextAction}
	ref.Detail = "swarm-manager disposition: " + result.Disposition
	return ref, nil
}

func (w *swarmRecordWriter) resolve(ctx context.Context) (string, error) {
	baseURL, err := w.resolver.ResolveScenarioURLDefault(ctx, swarmManagerSystem)
	if err != nil {
		return "", fmt.Errorf("resolve swarm-manager URL: %w", err)
	}
	return strings.TrimRight(baseURL, "/"), nil
}

func (w *swarmRecordWriter) capture(ctx context.Context, baseURL string, entry Entry) (recordCaptureResponse, error) {
	payload := recordCaptureRequest{Kind: entry.Record.Kind, Scenario: entry.Record.Scenario, Trigger: entry.Record.Trigger, Approach: entry.Record.Approach, Evidence: entry.Record.Evidence, Outcome: entry.Record.Outcome, CreatedBy: entry.Record.CreatedBy, IdempotencyKey: entry.ID}
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(payload); err != nil {
		return recordCaptureResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+swarmRecordsAPI+"/capture", &body)
	if err != nil {
		return recordCaptureResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.doer.Do(req)
	if err != nil {
		return recordCaptureResponse{}, ErrDownstreamUnavailable{System: swarmManagerSystem, Reason: err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return recordCaptureResponse{}, ErrDownstreamUnavailable{System: swarmManagerSystem, Reason: statusDetail(resp)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return recordCaptureResponse{}, fmt.Errorf("swarm-manager record capture rejected: %s", statusDetail(resp))
	}
	var out recordCaptureResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return recordCaptureResponse{}, fmt.Errorf("decode swarm-manager record capture: %w", err)
	}
	if out.Disposition != "published" && out.Disposition != "draft" {
		return recordCaptureResponse{}, fmt.Errorf("swarm-manager record capture returned unknown disposition %q", out.Disposition)
	}
	return out, nil
}

type recordCaptureRequest struct {
	Kind           string `json:"kind"`
	Scenario       string `json:"scenario"`
	Trigger        string `json:"trigger"`
	Approach       string `json:"approach"`
	Evidence       string `json:"evidence"`
	Outcome        string `json:"outcome"`
	CreatedBy      string `json:"created_by"`
	IdempotencyKey string `json:"idempotency_key"`
}

type recordCaptureResponse struct {
	Disposition string                        `json:"disposition"`
	DraftID     string                        `json:"draft_id"`
	Record      recordResponse                `json:"record"`
	Needs       []string                      `json:"needs"`
	Invalid     []planmodel.CaptureDiagnostic `json:"invalid"`
	Warnings    []string                      `json:"warnings"`
	NextAction  []string                      `json:"next_action"`
}

type recordResponse struct {
	ID string `json:"id"`
}

func statusDetail(resp *http.Response) string {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	msg := strings.TrimSpace(string(data))
	if msg == "" {
		return resp.Status
	}
	return resp.Status + ": " + msg
}
