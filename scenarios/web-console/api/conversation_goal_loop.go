package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
)

type goalDecisionInput struct {
	MaxFollowUps     *int   `json:"maxFollowUps,omitempty"`
	CompactPercent   *int   `json:"compactPercent,omitempty"`
	RefreshObjective bool   `json:"refreshObjective,omitempty"`
	Harness          string `json:"harness,omitempty"`
	Steering         string `json:"steering,omitempty"`
	IdleRetry        bool   `json:"idleRetry,omitempty"`
	Repaired         bool   `json:"repaired,omitempty"`
	Model            string `json:"model,omitempty"`
	OutputTokens     int64  `json:"outputTokens,omitempty"`
	ContextTokens    int64  `json:"contextTokens,omitempty"`
	ContextLimit     int64  `json:"contextLimit,omitempty"`
	Objective        string `json:"objective"`
	Turn             int    `json:"turn"`
	Output           string `json:"output"`
	PreviousOutput   string `json:"previousOutput"`
	Tools            int    `json:"tools"`
	PreviousTools    int    `json:"previousTools"`
	Initial          bool   `json:"initial"`
}
type goalDecision struct {
	Status, Reason, Prompt, Action string
	IdleRetry, Compact             bool
}

func decideConversationGoal(ctx context.Context, in goalDecisionInput) (goalDecision, error) {
	base, err := discovery.ResolveScenarioURLDefault(ctx, "agent-manager")
	if err != nil {
		return goalDecision{}, err
	}
	return requestGoalDecision(ctx, base, in)
}
func requestGoalDecision(ctx context.Context, base string, in goalDecisionInput) (goalDecision, error) {
	var d goalDecision
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || !(u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()) {
		return d, errors.New("expected local agent manager")
	}
	body, err := json.Marshal(in)
	if err != nil {
		return d, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.JoinPath("api/v1/goals/decide").String(), bytes.NewReader(body))
	if err != nil {
		return d, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return d, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return d, fmt.Errorf("goal decision: HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&d)
	return d, err
}

// Record the intent before crossing the process boundary. An ambiguous
// delivery is never automatically retried, even after a server restart.
func (c *conversationGoals) deliver(ctx context.Context, id string, r *goalRecord, o goalObservation, action, prompt string) error {
	g := r.Goal
	if action == "start" && o.ThreadID == "" && o.InitialBinding != "" {
		r.FirstPromptDigest = goalPromptDigest(prompt)
	}
	if action == "start" {
		r.SubmissionDigest, r.SubmittedAt = goalPromptDigest(prompt), time.Now().UTC()
	}
	r.Pending = nil
	if o.OpenCode && o.ThreadID != "" && g.Mode == "managed" && action != "start" {
		r.Pending = &goalReceipt{Digest: goalPromptDigest(prompt), Started: time.Now().UTC()}
	}
	r.Intent = action
	r.AwaitingReplySince = time.Time{}
	r.After = o.Sequence
	r.LastTurn = o.TurnID
	// Store pending delivery separately from the public decision history.
	g.Status = "running"
	if err := c.save(ctx, id, r); err != nil {
		return err
	}
	var err error
	if g.Mode == "builtin" {
		err = c.native(ctx, id, o, action, prompt)
	} else {
		err = c.send(ctx, id, o, prompt)
	}
	r.Intent = ""
	switch {
	case err != nil:
		detail := "Delivery could not be confirmed. Check this conversation before retrying."
		for _, reason := range []error{errGoalInputChanged, errGoalNeedsInput, errGoalHarnessChanged, errGoalPasteTimeout} {
			if errors.Is(err, reason) {
				detail = reason.Error()
				break
			}
		}
		r.note("stalled", "Review delivery", detail)
	case r.Pending != nil:
		r.RefreshObjective = false
		r.note("running", "Confirming delivery", "Waiting for OpenCode to record the follow-up.")
	case action == "stop":
		r.note("stopped", "Stopped", "Built-in pursuit paused. Its history is preserved.")
	case action == "pause":
		r.note("paused", "Paused", "The harness confirmed the pause.")
	case g.Mode == "builtin":
		r.note("running", "Built-in goal", "The harness confirmed the goal.")
	default:
		r.RefreshObjective = false
		g.Turns++
		g.Checks = nil
		detail := map[string]string{"start": "Objective sent to this conversation.", "guide": "Guidance sent with the objective.", "resume": "Objective sent again after review.", "verify": "Asked the agent for evidence.", "continue": "Sent the next step to this conversation."}[action]
		r.note("running", fmt.Sprintf("Turn %d", g.Turns), detail)
	}
	return c.save(ctx, id, r)
}

const goalMissingVerdict = "Two replies had no clear verdict. Review progress or guide the next step."

func (c *conversationGoals) advance(ctx context.Context, id string, r *goalRecord, o goalObservation) error {
	g := r.Goal
	stall := func(reason string) error { r.note("stalled", "Needs review", reason); return c.save(ctx, id, r) }
	if !o.Managed {
		return stall("This conversation no longer supports managed delivery.")
	}
	if o.CreditLimited && o.Idle {
		return stall(goalCreditReason)
	}
	if p := r.Compaction; p != nil {
		// A running native summary hides the interrupted tool step. Wait
		// for the exact request to finish before comparing that step again.
		if o.OpenCode && !o.Idle && p.Reply != o.ReplyID && p.Sequence == o.Sequence && p.InputRevision == o.InputRevision && time.Since(p.Started) < pendingSummaryTimeout(p) {
			return nil
		}
		if p.Terminal != (o.Terminal.Transcript != "") || p.Reply != o.ReplyID || p.Sequence != o.Sequence {
			return stall("The conversation changed during compaction. No follow-up was sent.")
		}
		if p.InputRevision != o.InputRevision {
			return stall("Terminal input changed during compaction. Check the draft before continuing. No follow-up was sent.")
		}
		if p.Edited {
			// A saved edit supersedes the cached pre-compaction prompt. Never
			// queue another compact command for an in-flight summary.
			if p.Decision.Action == "continue" || p.Decision.Action == "verify" {
				if n := g.Settings.MaxFollowUps; n != nil && g.Turns-1 >= *n {
					return stall("The continuation limit was reached. Review progress before continuing.")
				}
			}
			updated, err := c.decide(ctx, r.decisionInput(goalDecisionInput{Initial: true, Steering: r.Steering}))
			if err != nil || updated.Prompt == "" {
				return stall("Could not refresh the edited goal after compaction.")
			}
			p.Decision.Prompt = updated.Prompt
			p.Edited = false
			if err := c.save(ctx, id, r); err != nil {
				return err
			}
		}
		if p.AwaitingQuiet {
			if time.Since(p.Started) > compactVerifyTimeout {
				return stall("The terminal did not settle for compaction. No follow-up was sent.")
			}
			if !o.Idle {
				return nil
			}
			return c.applyGoalDecision(ctx, id, r, o, p.Decision)
		}
		if c.compact == nil || p.Request == "" {
			return stall("Missing compaction request. No follow-up was sent.")
		}
		state, err := c.compact(ctx, id, o, p.Request)
		if err == nil && state == "summary_output_limit" {
			if !o.Idle && time.Since(p.Started) <= pendingSummaryTimeout(p) {
				return nil
			}
			if canDeferGoalSummary(o, p.Decision) {
				return c.deferGoalSummary(ctx, id, r, o, p.Decision)
			}
			if p.Retried || !o.Idle {
				return stall("OpenCode reached the summary output limit. Could not confirm enough free context to continue safely. No follow-up was sent.")
			}
			state = "failed"
			p.Decision.Reason = "OpenCode reached the summary output limit."
		}
		if err == nil && state == "failed" {
			if o.OpenCode && !p.Retried && !p.Terminal && o.Idle {
				// Only a definitive failed receipt permits one replacement.
				// Reconcile the exact native step again before queueing.
				p.Retried = true
				p.Decision.Reason += " Retrying the failed summary once."
				return c.applyGoalDecision(ctx, id, r, o, p.Decision)
			}
			if !o.OpenCode || o.Idle || time.Since(p.Started) > pendingSummaryTimeout(p) {
				return stall("Compaction failed. No follow-up was sent. Check the provider and summary token limit before retrying.")
			}
		}
		if err != nil || state != "completed" || !o.Idle {
			if time.Since(p.Started) > pendingSummaryTimeout(p) {
				return stall("Could not confirm a completed summary and idle session. No follow-up was sent.")
			}
			return nil
		}
		r.Compaction = nil
		r.note("running", "Compacted", "The harness confirmed a summary for this reply.")
		return c.sendGoalDecision(ctx, id, r, o, p.Decision)
	}
	if !o.Idle {
		if !r.AwaitingReplySince.IsZero() {
			r.AwaitingReplySince = time.Time{}
			return c.save(ctx, id, r)
		}
		return nil
	}
	if o.InterruptedSummary {
		if o.UserSequence == 0 || o.UserSequence < r.After || (o.UserSequence > r.After && (g.Turns != 1 || o.UserDigest != r.SubmissionDigest)) {
			return stall("Could not match the interrupted turn to this goal.")
		}
		// Ask the ordinary policy for permission before spending another
		// follow-up. A tool step is not a completion claim.
		in := r.decisionInput(goalDecisionInput{Turn: g.Turns - 1, PreviousOutput: r.PreviousOutput, Tools: o.Tools, Steering: r.Steering})
		d, err := c.decide(ctx, in)
		if err != nil || d.Status != "running" || d.Prompt == "" {
			return stall("Automatic compaction failed. Review the continuation budget and resume manually.")
		}
		in.Initial, in.Turn = true, 0
		d, err = c.decide(ctx, in)
		if err != nil || d.Prompt == "" {
			return stall("Unable to restore the objective after interrupted compaction.")
		}
		d.Action, d.Compact, d.Reason = "continue", true, "OpenCode stopped during automatic compaction. Recovering the interrupted turn."
		return c.applyGoalDecision(ctx, id, r, o, d)
	}
	if o.UsagePending || o.OutputSequence <= r.After || o.TurnID != "" && r.LastTurn == o.TurnID {
		// OpenCode can report idle before the final message reaches the
		// conversation index. Time spent doing the work is not ingestion lag.
		if r.AwaitingReplySince.IsZero() {
			r.AwaitingReplySince = time.Now().UTC()
			return c.save(ctx, id, r)
		}
		if time.Since(r.AwaitingReplySince) > 2*time.Minute {
			if o.UsagePending && o.OutputSequence > r.After {
				return stall("Could not match OpenCode usage to the latest reply. No follow-up was sent.")
			}
			return stall("No new settled reply was found. Check the conversation.")
		}
		return nil
	}
	d, err := c.decide(ctx, r.decisionInput(goalDecisionInput{Harness: o.decisionHarness(), Steering: r.Steering, Objective: g.Objective, Turn: g.Turns - 1, Output: o.Output, Tools: o.Tools, PreviousOutput: r.PreviousOutput, PreviousTools: r.PreviousTools,
		IdleRetry: r.IdleRetry, Repaired: r.Repaired, Model: o.Model, OutputTokens: o.OutputTokens, ContextTokens: o.ContextTokens, ContextLimit: o.ContextLimit}))
	if err != nil {
		return stall("Agent Manager could not evaluate this reply.")
	}
	if handled, err := c.matchLinks(ctx, id, r, o, d); handled || err != nil {
		return err
	}
	if d.Status == "stalled" {
		reason := strings.TrimPrefix(d.Reason, "goal_blocked: ")
		switch d.Reason {
		case "no_progress":
			reason = "The reply stayed unchanged after a retry with no successful tool activity. Review the obstacle or guide a different approach."
		case "no_verdict":
			reason = goalMissingVerdict
		case "budget":
			reason = "The continuation limit was reached. Review progress before continuing."
		}
		if d.Reason == "pending_verification" {
			reason = "The agent reports success. Review the evidence before marking complete."
			g.Checks = []goalCheck{{"Review reported result", o.Output, false}}
		}
		return stall(reason)
	}
	if d.Status != "running" || (d.Action != "continue" && d.Action != "verify") || strings.TrimSpace(d.Prompt) == "" {
		return stall("Agent Manager returned no usable next step.")
	}
	return c.applyGoalDecision(ctx, id, r, o, d)
}

// Only defer an elective summary. Reserve half the window for work after
// the follow-up, conservatively counting each prompt byte as a token.
func canDeferGoalSummary(o goalObservation, d goalDecision) bool {
	return o.OpenCode && o.Idle && !o.InterruptedSummary && !o.UsagePending && !o.CreditLimited &&
		o.Terminal.Transcript == "" && o.ReplyID != "" && o.ContextTokens > 0 &&
		o.ContextLimit > 0 && o.ContextTokens <= o.ContextLimit/2-int64(len(d.Prompt))
}

func (c *conversationGoals) deferGoalSummary(ctx context.Context, id string, r *goalRecord, o goalObservation, d goalDecision) error {
	r.Compaction = nil
	d.Compact = false
	r.note("running", "Compaction deferred", fmt.Sprintf("OpenCode reached the summary output limit. Continuing with the existing context (%.1f%% used).", 100*float64(o.ContextTokens)/float64(o.ContextLimit)))
	return c.sendGoalDecision(ctx, id, r, o, d)
}

func (c *conversationGoals) applyGoalDecision(ctx context.Context, id string, r *goalRecord, o goalObservation, d goalDecision) error {
	stall := func(reason string) error { r.note("stalled", "Needs review", reason); return c.save(ctx, id, r) }
	if d.Compact {
		terminal := o.Terminal.Transcript != ""
		if c.compact == nil || o.ReplyID == "" && !terminal {
			return stall("Compaction is unavailable. No follow-up was sent.")
		}
		r.Intent = "compact"
		if err := c.save(ctx, id, r); err != nil {
			return err
		}
		request, err := c.compact(ctx, id, o, "")
		r.Intent = ""
		if errors.Is(err, errGoalQuiet) {
			if r.Compaction == nil {
				r.Compaction = &pendingGoalCompaction{Terminal: true, AwaitingQuiet: true, Reply: o.ReplyID, Sequence: o.Sequence, InputRevision: o.InputRevision, Started: time.Now(), Decision: d}
				r.note("running", "Waiting for idle", "Waiting for the terminal to settle before compaction.")
			}
			return c.save(ctx, id, r)
		}
		if err != nil || request == "" {
			return stall("The harness could not confirm the compaction request. No follow-up was sent.")
		}
		r.Compaction = &pendingGoalCompaction{Retried: o.InterruptedSummary || (r.Compaction != nil && r.Compaction.Retried), Terminal: terminal, Request: request, Reply: o.ReplyID, Sequence: o.Sequence, InputRevision: o.InputRevision, Started: time.Now(), Decision: d}
		if terminal {
			// /compact and Enter each advance the input revision once.
			r.Compaction.InputRevision += 2
		}
		detail := " Waiting for a completed summary before sending the next turn."
		if o.OpenCode {
			detail = " OpenCode accepted the background summary request. Waiting for completion."
		}
		r.note("running", "Compacting", strings.TrimSpace(d.Reason+detail))
		return c.save(ctx, id, r)
	}
	return c.sendGoalDecision(ctx, id, r, o, d)
}

func (c *conversationGoals) sendGoalDecision(ctx context.Context, id string, r *goalRecord, o goalObservation, d goalDecision) error {
	g := r.Goal
	r.IdleRetry, r.Repaired = d.IdleRetry, r.Repaired || d.Action == "verify"
	o.Compact = d.Compact
	if d.Action == "resume" || d.Action == "guide" {
		return c.deliver(ctx, id, r, o, d.Action, d.Prompt)
	}
	r.PreviousOutput, r.PreviousTools = o.Output, o.Tools
	reason := d.Reason
	if reason == "" {
		reason = d.Action
	}
	r.note("running", fmt.Sprintf("Turn %d evaluated", g.Turns), reason)
	return c.deliver(ctx, id, r, o, d.Action, d.Prompt)
}

func (c *conversationGoals) startWorker(ready <-chan struct{}) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ready:
		case <-ctx.Done():
			return
		}
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.sweep(ctx)
			}
		}
	}()
	return func() { cancel(); <-done }
}
func (c *conversationGoals) sweep(ctx context.Context) {
	rows, err := c.db.QueryContext(ctx, "SELECT session_id FROM conversation_goals WHERE active=1")
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		step, cancel := context.WithTimeout(ctx, 20*time.Second)
		c.process(step, id, goalRequest{}, true)
		cancel()
	}
}
