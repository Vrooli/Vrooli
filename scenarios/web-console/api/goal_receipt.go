package main

import (
	"context"
	"fmt"
	"time"
)

// A PTY write acknowledges bytes, not submission. Only a later native
// user message from the same conversation can acknowledge a follow-up.
func (r *goalRecord) awaitingLateReceipt() bool {
	return r.Pending != nil && r.Goal.Status == "stalled" && time.Since(r.Pending.Started) < 2*time.Minute
}

func (c *conversationGoals) acceptReceipt(ctx context.Context, id string, r *goalRecord, o goalObservation) error {
	r.Pending = nil
	r.Intent = ""
	r.After = o.UserSequence
	r.AwaitingReplySince = time.Time{}
	r.Goal.Turns++
	r.Goal.Checks = nil
	r.note("running", fmt.Sprintf("Turn %d", r.Goal.Turns), "OpenCode recorded the submitted message. Watching for its reply.")
	return c.save(ctx, id, r)
}

func (c *conversationGoals) checkReceipt(ctx context.Context, id string, r *goalRecord, o goalObservation, tick bool) error {
	p := r.Pending
	bound := o.OpenCode && o.Managed && o.Binding != "" && o.Binding == r.Binding && o.ThreadID != ""
	if bound && o.UserSequence > r.After && o.UserDigest == p.Digest {
		return c.acceptReceipt(ctx, id, r, o)
	}
	if r.Goal.Status == "stalled" && r.Intent == "" {
		// Stop polling after the grace period. A later operator read can still
		// reconcile the original receipt without ever typing another message.
		if tick && !r.awaitingLateReceipt() {
			return c.save(ctx, id, r)
		}
		return nil
	}
	if r.Intent == "" && time.Since(p.Started) < 20*time.Second && !(bound && o.UserSequence > r.After) {
		return nil
	}
	r.Intent = ""
	r.note("stalled", "Review delivery", "OpenCode has not confirmed the follow-up. Check the draft and transcript before resuming. Nothing was resent.")
	return c.save(ctx, id, r)
}

// Legacy stalls have no digest. Only an explicit operator action can adopt
// their subsequent native turn, and that action must never type a prompt.
func (r *goalRecord) canTrack(o goalObservation) bool {
	g := r.Goal
	if g == nil || g.Mode != "managed" || g.Status != "stalled" || r.Pending != nil {
		return false
	}
	eligible := g.Reason == goalMissingVerdict || g.Reason == goalCreditReason
	for _, event := range g.History {
		if event.Action == "Settings updated" || event.Action == "Objective updated" {
			continue
		}
		eligible = eligible || event.Action == "Review delivery"
		break
	}
	return eligible && o.OpenCode && o.Managed &&
		o.ThreadID != "" && o.Binding != "" && o.Binding == r.Binding && o.UserSequence > r.After && o.UserDigest != ""
}
