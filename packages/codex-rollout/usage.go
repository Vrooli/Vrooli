package codexrollout

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"time"
)

// MaxLineBytes bounds rollout records, including compacted history.
const MaxLineBytes = 32 << 20

// NativeUsage is operational usage observed in native rollout records. It is
// neither an invoice nor a statement of subscription quota consumption.
type NativeUsage struct {
	InputTokens         int64 `json:"input_tokens"`
	CachedInputTokens   int64 `json:"cached_input_tokens"`
	UncachedInputTokens int64 `json:"uncached_input_tokens"`
	OutputTokens        int64 `json:"output_tokens"`
	// Reasoning is reported separately, never added to output. The count
	// distinguishes observed zero from absent and partial observations.
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
	ReasoningResponses    int   `json:"reasoning_responses"`
}

// NativeModelUsage partitions measured responses by their own model field.
// Empty means unknown, even when a nearby context or the thread names a model.
type NativeModelUsage struct {
	Model     string      `json:"model"`
	Responses int         `json:"responses"`
	Usage     NativeUsage `json:"usage"`
}

type NativeUsageReport struct {
	Usage         *NativeUsage         `json:"usage"` // nil means no measurable response was observed.
	Responses     int                  `json:"responses"`
	Duplicates    int                  `json:"duplicates"`
	Incomplete    int                  `json:"incomplete"`
	ModelContexts []NativeModelContext `json:"model_contexts,omitempty"`
	ByModel       []NativeModelUsage   `json:"by_model,omitempty"`
	// Endpoints of observed response records. Neither elapsed labor nor runtime.
	FirstResponseAt time.Time `json:"first_response_at,omitzero"`
	LastResponseAt  time.Time `json:"last_response_at,omitzero"`
}

func (r *NativeUsageReport) include(at time.Time) {
	if at.IsZero() {
		return
	}
	if r.FirstResponseAt.IsZero() || at.Before(r.FirstResponseAt) {
		r.FirstResponseAt = at
	}
	if r.LastResponseAt.IsZero() || at.After(r.LastResponseAt) {
		r.LastResponseAt = at
	}
}

func (u *NativeUsage) add(v NativeUsage) {
	u.InputTokens += v.InputTokens
	u.CachedInputTokens += v.CachedInputTokens
	u.UncachedInputTokens += v.UncachedInputTokens
	u.OutputTokens += v.OutputTokens
	u.ReasoningOutputTokens += v.ReasoningOutputTokens
	u.ReasoningResponses += v.ReasoningResponses
}

func (r *NativeUsageReport) add(part NativeModelUsage) error {
	if r.Usage == nil {
		r.Usage = &NativeUsage{}
	}
	u, v := r.Usage, part.Usage
	if u.InputTokens > math.MaxInt64-v.InputTokens || u.OutputTokens > math.MaxInt64-v.OutputTokens ||
		u.ReasoningOutputTokens > math.MaxInt64-v.ReasoningOutputTokens {
		return fmt.Errorf("native usage exceeds token counter range")
	}
	u.add(v)
	r.Responses += part.Responses
	for i := range r.ByModel {
		group := &r.ByModel[i]
		if group.Model == part.Model {
			group.Usage.add(v)
			group.Responses += part.Responses
			return nil
		}
	}
	r.ByModel = append(r.ByModel, part)
	return nil
}

// SumThreads combines disjoint thread reports. Repeated segments of a single
// thread must use one accumulator instead. Contexts stay with their thread.
func SumThreads(threads []NativeUsageReport) (NativeUsageReport, error) {
	var total NativeUsageReport
	for _, thread := range threads {
		total.Incomplete += thread.Incomplete
		total.Duplicates += thread.Duplicates
		total.include(thread.FirstResponseAt)
		total.include(thread.LastResponseAt)
		for _, part := range thread.ByModel {
			if err := total.add(part); err != nil {
				return NativeUsageReport{}, err
			}
		}
	}
	return total, nil
}

// NativeModelContext counts model-bearing native context records in the selected
// interval. It is not a count of responses and does not attribute usage.
type NativeModelContext struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
	Count  int    `json:"count"`
}

type nativeUsageRecord struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		ThreadID        string          `json:"thread_id"`
		ResponseID      string          `json:"response_id"`
		Model           json.RawMessage `json:"model"`
		Effort          json.RawMessage `json:"effort"`
		ReasoningEffort json.RawMessage `json:"reasoning_effort"`
		Usage           *struct {
			Input     *int64 `json:"input_tokens"`
			Cached    *int64 `json:"cached_input_tokens"`
			Output    *int64 `json:"output_tokens"`
			Reasoning *int64 `json:"reasoning_output_tokens"`
		} `json:"usage"`
	} `json:"payload"`
}

// CodexNativeUsageAccumulator adds selected threads to a single report.
// Reuse the accumulator across rollout segments to deduplicate response IDs.
// The caller resolves and authorizes the source, and supplies a finite byte
// limit. The time interval is [start,end). Incomplete records remain unknown.
type CodexNativeUsageAccumulator struct {
	report NativeUsageReport
	seen   map[string]NativeModelUsage
}

func (a *CodexNativeUsageAccumulator) Report() NativeUsageReport {
	report := a.report
	if report.Usage != nil {
		usage := *report.Usage
		report.Usage = &usage
	}
	report.ModelContexts = append([]NativeModelContext(nil), report.ModelContexts...)
	report.ByModel = append([]NativeModelUsage(nil), report.ByModel...)
	return report
}

func (a *CodexNativeUsageAccumulator) Read(ctx context.Context, r io.Reader, thread string, start, end time.Time, maxBytes int64) error {
	if thread == "" || start.IsZero() || !end.After(start) || maxBytes <= 0 {
		return fmt.Errorf("thread, bounded window and byte limit are required")
	}
	// Stage changes so a truncated, cancelled, or conflicting read cannot
	// publish partial totals as a successful observation.
	pending := make(map[string]NativeModelUsage)
	report := a.Report()
	limited := &io.LimitedReader{R: r, N: maxBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 0, 64<<10), MaxLineBytes)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var line nativeUsageRecord
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return fmt.Errorf("invalid rollout record: %w", err)
		}
		if line.Type == "turn_context" || line.Type == "session_meta" {
			at, err := time.Parse(time.RFC3339Nano, line.Timestamp)
			var model, effort string
			_ = json.Unmarshal(line.Payload.Model, &model)
			_ = json.Unmarshal(line.Payload.Effort, &effort)
			if err == nil && !at.Before(start) && at.Before(end) && model != "" {
				if effort == "" {
					_ = json.Unmarshal(line.Payload.ReasoningEffort, &effort)
				}
				found := false
				for i := range report.ModelContexts {
					item := &report.ModelContexts[i]
					if item.Model == model && item.Effort == effort {
						item.Count++
						found = true
						break
					}
				}
				if !found {
					report.ModelContexts = append(report.ModelContexts, NativeModelContext{Model: model, Effort: effort, Count: 1})
				}
			}
			continue
		}
		if line.Type != "token_usage_record" {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, line.Timestamp)
		if err != nil {
			report.Incomplete++
			continue
		}
		if at.Before(start) || !at.Before(end) {
			continue
		}
		p := line.Payload
		if p.ThreadID != thread {
			report.Incomplete++
			continue
		}
		u := p.Usage
		if p.ResponseID == "" || u == nil || u.Input == nil || u.Cached == nil || u.Output == nil || *u.Input < 0 || *u.Cached < 0 || *u.Output < 0 || *u.Cached > *u.Input {
			report.Incomplete++
			continue
		}
		value := NativeModelUsage{Responses: 1, Usage: NativeUsage{InputTokens: *u.Input, CachedInputTokens: *u.Cached, UncachedInputTokens: *u.Input - *u.Cached, OutputTokens: *u.Output}}
		_ = json.Unmarshal(p.Model, &value.Model)
		if u.Reasoning != nil && *u.Reasoning >= 0 {
			value.Usage.ReasoningOutputTokens = *u.Reasoning
			value.Usage.ReasoningResponses = 1
		}
		key := thread + "\x00" + p.ResponseID
		previous, exists := a.seen[key]
		if !exists {
			previous, exists = pending[key]
		}
		if exists {
			if previous != value {
				return fmt.Errorf("conflicting usage for response %s", p.ResponseID)
			}
			report.Duplicates++
			continue
		}
		pending[key] = value
		report.include(at)
		if err := report.add(value); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if limited.N == 0 {
		return fmt.Errorf("rollout exceeds byte limit")
	}
	if a.seen == nil {
		a.seen = make(map[string]NativeModelUsage)
	}
	for key, value := range pending {
		a.seen[key] = value
	}
	a.report = report
	return nil
}
