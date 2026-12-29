// Package runaccess binds the durable run, live registry and verified case
// approval at the Connect boundary. No run ID or request key is a credential.
package runaccess

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach/jobcase"

	"vrooli-bridge/internal/audit"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/dispatch"
	"vrooli-bridge/internal/runs"
)

// Access is shared by the run and artifact handlers. An unwired dependency
// closes the case path while leaving the owner path alone.
type Access struct {
	Runs  runs.Service
	Nodes dispatch.NodeReader
	Audit audit.Sink
}

type Case struct {
	Run   runs.Run
	Job   jobcase.Job
	Until time.Time
}

func (a *Access) Check(ctx context.Context, id string) (Case, error) {
	caller, until, err := auth.CaseCaller(ctx)
	if err != nil {
		return Case{}, auth.ToConnectError(err)
	}
	denied := auth.ToConnectError(auth.ErrCaseDenied)
	if a == nil || a.Runs == nil || a.Nodes == nil || a.Audit == nil || id == "" {
		return Case{}, denied
	}
	run, err := a.Runs.Lookup(ctx, id)
	if err != nil || run.ID != id || run.OwnerID != caller.OwnerID || run.RequestFingerprint != caller.Scopes[0] {
		return Case{}, denied
	}
	c, err := a.Review(ctx, run, false)
	if err != nil || time.Until(until) <= 0 {
		return Case{}, denied
	}
	c.Until = until // a shorter-lived viewer token never extends with the job
	return c, nil
}

// Review matches an authenticated node's report to the actual enrollment.
// Only an exit can arrive after expiry or a reduction of scopes. It confirms
// termination without opening execution, logs, artifacts or service access.
func (a *Access) Review(ctx context.Context, run runs.Run, exit bool) (Case, error) {
	denied := auth.ToConnectError(auth.ErrCaseDenied)
	if a == nil || a.Nodes == nil || !run.HasCaseFingerprint() {
		return Case{}, denied
	}
	node, err := a.Nodes.GetTarget(ctx, run.NodeID)
	if err != nil || node.ID != run.NodeID || node.Kind != "agent" || node.Revoked {
		return Case{}, denied
	}
	job := dispatch.Job{NodeID: run.NodeID, RequestID: run.RequestID, Scenario: run.Scenario, Verb: run.Verb, Args: run.Args, TimeoutSeconds: run.TimeoutSeconds}
	reviewed := job.Case(node)
	until, err := reviewed.Check(run.OwnerID, run.RequestFingerprint)
	if err != nil {
		return Case{}, denied
	}
	if !exit {
		manifest, _, err := dispatch.BuildManifest()
		if err != nil || dispatch.Admit(job, node, manifest) != nil || time.Until(until) <= 0 {
			return Case{}, denied
		}
	}
	return Case{Run: run, Job: reviewed, Until: until}, nil
}

// Record is a fail-closed authorization receipt for a stop or evidence read.
// The durable run still owns the actual cancellation outcome.
func (a *Access) Record(ctx context.Context, c Case, detail string) error {
	_, err := a.Audit.Append(ctx, audit.Record{Action: audit.ActionDispatch, Actor: c.Run.OwnerID, NodeID: c.Run.NodeID, Scenario: c.Run.Scenario, Verb: c.Run.Verb, RunID: c.Run.ID, Outcome: audit.OutcomeAccepted, Detail: detail})
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("case audit unavailable"))
	}
	if time.Until(c.Until) <= 0 {
		return auth.ToConnectError(auth.ErrUnauthenticated)
	}
	return nil
}
