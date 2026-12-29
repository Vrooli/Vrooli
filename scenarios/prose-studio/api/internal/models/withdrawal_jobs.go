package models

import (
	"context"
	"errors"
)

func (s trainingStore) cleanupWithdrawalJobs(ctx context.Context, jobs []withdrawalJob) []withdrawalCleanup {
	out := make([]withdrawalCleanup, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, s.cleanupWithdrawalJob(ctx, j))
	}
	return out
}

func (s trainingStore) cleanupWithdrawalJob(ctx context.Context, j withdrawalJob) withdrawalCleanup {
	c := withdrawalCleanup{JobID: j.ID, ObservedAt: now()}
	if s.forge == nil {
		c.State = "stop-unverified"
		c.Reason = "Forge controller unavailable; stop not confirmed."
		return c
	}
	job, err := s.status(ctx, j.ID)
	if err != nil {
		return s.retryUnverifiedStop(ctx, j, c)
	}
	c.ForgeState = job.State
	for _, file := range job.Result.Artifact.Files {
		if file.SHA256 != "" {
			c.ArtifactDigest = append(c.ArtifactDigest, file.SHA256)
		}
	}
	if terminalJobState(job.State) {
		c.State = "terminal"
		c.Reason = "Forge job already terminal in state " + job.State + "; affected adapter lineage quarantined."
		return c
	}
	if !needsWithdrawalStop(job.State) {
		c.State = "quarantined"
		c.Reason = "Adapter lineage quarantined; evaluation, promotion and use are denied."
		return c
	}
	return s.stopWithdrawalJob(ctx, j, job.State, c)
}

func terminalJobState(state string) bool {
	switch state {
	case "cancelled", "failed", "rejected", "qualified":
		return true
	default:
		return false
	}
}

func needsWithdrawalStop(state string) bool {
	switch state {
	case "exported", "evaluated":
		return false
	default:
		return true
	}
}

func (s trainingStore) retryUnverifiedStop(ctx context.Context, j withdrawalJob, c withdrawalCleanup) withdrawalCleanup {
	if j.Submitted != "" {
		if queueStopsConfirmed(ctx, j.ID, &c) != nil {
			return withdrawalUnverified(c, "Forge status unavailable and capacity stop not confirmed.")
		}
	}
	_, _ = s.forge(ctx, "jobs", "cancel", "--id", j.ID, "--reason", withdrawalStopReason, "--json")
	after, err := s.status(ctx, j.ID)
	if err != nil {
		return withdrawalUnverified(c, "Forge status unavailable; stop not confirmed. Repeat withdrawal after Forge recovers.")
	}
	c.ForgeState = after.State
	if after.State == "cancelled" && (j.Submitted == "" || c.QueueState == "finished") {
		c.State, c.Reason, c.VerifiedAt = "stopped", "Forge ledger confirmed cancellation after status recovery.", now()
		return c
	}
	return withdrawalUnverified(c, "Forge ledger did not confirm cancellation; stop not confirmed.")
}

func (s trainingStore) stopWithdrawalJob(ctx context.Context, j withdrawalJob, state string, c withdrawalCleanup) withdrawalCleanup {
	queueRequired := j.Submitted != "" || state == "running" || state == "admitted"
	if queueRequired {
		if err := queueStopsConfirmed(ctx, j.ID, &c); err != nil {
			return withdrawalUnverified(c, err.Error())
		}
	}
	_, cancelErr := s.forge(ctx, "jobs", "cancel", "--id", j.ID, "--reason", withdrawalStopReason, "--json")
	after, err := s.status(ctx, j.ID)
	if err != nil {
		return withdrawalUnverified(c, "Forge ledger status unavailable after cancellation request; stop not confirmed.")
	}
	c.ForgeState = after.State
	if after.State != "cancelled" {
		if terminalJobState(after.State) {
			c.State, c.Reason, c.VerifiedAt = "terminal", "Forge reports terminal state "+after.State+"; no active trainer remains.", now()
			return c
		}
		reason := "Forge ledger did not confirm cancellation"
		if cancelErr != nil {
			reason += " (request declined)"
		}
		return withdrawalUnverified(c, reason+"; stop not confirmed.")
	}
	if queueRequired && c.QueueState != "finished" {
		return withdrawalUnverified(c, "Capacity queue stop not confirmed.")
	}
	c.State, c.VerifiedAt = "stopped", now()
	c.Reason = "Forge ledger confirmed cancellation"
	if queueRequired {
		c.Reason += " and capacity queue confirmed finished"
	}
	c.Reason += "."
	return c
}

func queueStopsConfirmed(ctx context.Context, id string, c *withdrawalCleanup) error {
	c.QueueState = inspectQueue(ctx, id).State
	if c.QueueState == "finished" {
		return nil
	}
	if !capacityStopAttempted(ctx, id, c) {
		return errors.New("Capacity queue did not confirm stop.")
	}
	return nil
}

func capacityStopAttempted(ctx context.Context, id string, c *withdrawalCleanup) bool {
	if !cancelQueue(ctx, id) {
		c.QueueState = inspectQueue(ctx, id).State
		return false
	}
	c.QueueState = inspectQueue(ctx, id).State
	return c.QueueState == "finished"
}

func withdrawalUnverified(c withdrawalCleanup, reason string) withdrawalCleanup {
	c.State = "stop-unverified"
	c.Reason = reason
	c.VerifiedAt = ""
	c.ObservedAt = now()
	return c
}

const withdrawalStopReason = "Sample permission withdrawn"
