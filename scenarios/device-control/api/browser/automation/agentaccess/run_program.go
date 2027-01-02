package agentaccess

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/google/uuid"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	workflow "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"google.golang.org/protobuf/proto"
)

// RunProgramStore is Workbench's immutable revision store, partitioned by a
// verified Agent Manager run. No method can name a personal workspace or path.
type RunProgramStore interface {
	ReadRunProgram(context.Context, uuid.UUID, uuid.UUID, int32) (*workflow.WorkflowDefinitionV2, error)
	CheckRunProgram(context.Context, *workflow.WorkflowDefinitionV2, *workflow.WorkflowDefinitionV2) error
	SaveRunProgram(context.Context, uuid.UUID, uuid.UUID, int32, *workflow.WorkflowDefinitionV2) (int32, error)
}

func (b *Broker) SetRunProgramStore(store RunProgramStore) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.programs = store
}

const runProgramPrefix = "run-"

var errRunProgram = errors.New("use a fresh managed session in the Agent Manager run that owns this workflow")

type runProgramScope struct {
	store RunProgramStore
	run   uuid.UUID
	entry *entry
}

// lockFreshRun binds the active session and grant receipt before the caller
// authorizes the specific operation. Release opMu on every successful return.
func (b *Broker) lockFreshRun(ctx context.Context, sessionID string) (_ *entry, run uuid.UUID, err error) {
	e, err := b.get(sessionID)
	if err != nil {
		return nil, uuid.Nil, err
	}
	if err = b.lockEntry(ctx, e); err != nil {
		return nil, uuid.Nil, err
	}
	defer func() {
		if err != nil {
			e.opMu.Unlock()
		}
	}()
	if e.session == nil || e.handedOff || e.backend != string(sessionpermission.BackendManaged) || e.profile.ProfileMode != "fresh" {
		return nil, uuid.Nil, errRunProgram
	}
	run, err = uuid.Parse(strings.TrimPrefix(e.callerID, "run:"))
	if err != nil || run == uuid.Nil || e.callerID != "run:"+run.String() {
		return nil, uuid.Nil, errRunProgram
	}
	credentials, err := credentialsFromContext(ctx)
	if err != nil || e.grantReceipt == "" || subtle.ConstantTimeCompare([]byte(e.grantReceipt), []byte(credentials.grantReceipt)) != 1 {
		return nil, uuid.Nil, ErrSessionNotOwned
	}
	return e, run, nil
}

// Scope the whole read or write to this active session. This checks the
// persisted grant and caller again, including revocation, handoff and quotas.
// A project ID, trace label, device owner or user tab cannot create this scope.
func (b *Broker) withRunProgram(ctx context.Context, sessionID, action string, operation func(runProgramScope) (PromotedFlow, error)) (PromotedFlow, error) {
	e, run, err := b.lockFreshRun(ctx, sessionID)
	if err != nil {
		return PromotedFlow{}, err
	}
	defer e.opMu.Unlock()
	if !e.profile.CanReadTrace() {
		return PromotedFlow{}, errRunProgram
	}
	if err := e.session.AuthorizeAction(ctx, action, "", ""); err != nil {
		return PromotedFlow{}, err
	}
	b.mu.RLock()
	store := b.programs
	b.mu.RUnlock()
	if store == nil {
		return PromotedFlow{}, errors.New("run workflow storage unavailable")
	}
	return operation(runProgramScope{store, run, e})
}

// PromoteTrace uses an active run's private drafts by default. With an
// explicit destination only the project owner may persist the preview.
func (b *Broker) PromoteTrace(ctx context.Context, sessionID string, req PromoteRequest) (PromotedFlow, error) {
	if req.ProjectID != "" {
		return b.DraftTrace(ctx, sessionID, req)
	}
	return b.withRunProgram(ctx, sessionID, "trace_promote", func(scope runProgramScope) (PromotedFlow, error) {
		draft, err := b.compileEntryTrace(scope.entry, req)
		if err != nil {
			return PromotedFlow{}, err
		}
		if err := scope.store.CheckRunProgram(ctx, nil, draft.Definition); err != nil {
			return PromotedFlow{}, err
		}
		id := uuid.NewHash(sha256.New(), scope.run, []byte(draft.TraceID+":"+draft.DraftDigest), 8)
		version, err := scope.store.SaveRunProgram(ctx, scope.run, id, 0, draft.Definition)
		if err != nil || version != 1 {
			return PromotedFlow{}, errors.New("could not save this trace as a private run workflow")
		}
		draft.WorkflowID = runProgramPrefix + id.String()
		draft.WorkflowVersion = version
		return draft, nil
	})
}

type SelectorRepair struct {
	NodeID   string `json:"node_id"`
	Selector string `json:"selector"`
}

// The caller may replace exactly one action locator. Assertion selectors,
// values, action kinds, order and execution policy remain immutable.
func repairedSelector(before *workflow.WorkflowDefinitionV2, repair SelectorRepair) (*workflow.WorkflowDefinitionV2, error) {
	if repair.NodeID == "" || !stableTraceSelector.MatchString(repair.Selector) {
		return nil, errors.New("use a click or input node ID and a stable #id, data-testid or aria-label selector")
	}
	after := proto.Clone(before).(*workflow.WorkflowDefinitionV2)
	for _, node := range after.Nodes {
		if node.GetId() != repair.NodeID {
			continue
		}
		if traceActionSelector(node.Action) == repair.Selector {
			return nil, errors.New("the selector has not changed")
		}
		if click := node.Action.GetClick(); click != nil {
			click.Selector = repair.Selector
			return after, nil
		}
		if input := node.Action.GetInput(); input != nil {
			input.Selector = repair.Selector
			return after, nil
		}
	}
	return nil, errors.New("choose an existing click or input step; repairing an outcome check requires a new trace")
}

func runProgramID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimPrefix(raw, runProgramPrefix))
	if err != nil || id == uuid.Nil || raw != runProgramPrefix+id.String() {
		return uuid.Nil, errRunProgram
	}
	return id, nil
}

func (b *Broker) runProgram(ctx context.Context, sessionID, workflowID string, version int32, repair *SelectorRepair) (PromotedFlow, error) {
	id, err := runProgramID(workflowID)
	if err != nil || version <= 0 {
		return PromotedFlow{}, errRunProgram
	}
	kind := "trace_read"
	if repair != nil {
		kind = "trace_promote"
	}
	return b.withRunProgram(ctx, sessionID, kind, func(scope runProgramScope) (PromotedFlow, error) {
		before, err := scope.store.ReadRunProgram(ctx, scope.run, id, version)
		if err != nil || before == nil {
			return PromotedFlow{}, errRunProgram
		}
		def := before
		if repair != nil {
			def, err = repairedSelector(before, *repair)
			if err != nil {
				return PromotedFlow{}, err
			}
		}
		if err := scope.store.CheckRunProgram(ctx, before, def); err != nil {
			return PromotedFlow{}, err
		}
		nodes, err := orderedLinearActions(def)
		if err != nil {
			return PromotedFlow{}, err
		}
		references, err := replayParameters(nodes)
		if err != nil {
			return PromotedFlow{}, err
		}
		encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(def)
		if err != nil {
			return PromotedFlow{}, err
		}
		digest := sha256.Sum256(encoded)
		if repair != nil {
			next, err := scope.store.SaveRunProgram(ctx, scope.run, id, version, def)
			if err != nil || next != version+1 {
				return PromotedFlow{}, errors.New("the workflow changed or could not be saved; revalidate the latest version")
			}
			version = next
		}
		return PromotedFlow{Definition: def, SessionID: sessionID, WorkflowID: workflowID, WorkflowVersion: version,
			DraftDigest: hex.EncodeToString(digest[:]), TraceID: def.GetMetadata().GetLabels()["trace_id"],
			RequiredParameters: references, ActionCount: len(nodes) / 2}, nil
	})
}

type RunProgramReader interface {
	ReadPromotedRun(context.Context, string, string, int32) (PromotedFlow, error)
}

func (b *Broker) ReadPromotedRun(ctx context.Context, sessionID, workflowID string, version int32) (PromotedFlow, error) {
	return b.runProgram(ctx, sessionID, workflowID, version, nil)
}

// Lookup selects one owner by key format and never retries a denied private
// lookup against another catalog.
func LoadPromotedWorkflow(ctx context.Context, reader RunProgramReader, catalog WorkflowCatalog, scope ProjectScopeAuthorizer, sessionID, workflowID string, version int32) (*basapi.GetWorkflowResponse, error) {
	if !strings.HasPrefix(workflowID, runProgramPrefix) {
		return LoadScopedPromotedWorkflow(ctx, catalog, scope, workflowID, version)
	}
	result, err := reader.ReadPromotedRun(ctx, sessionID, workflowID, version)
	if err != nil || result.WorkflowID != workflowID || result.WorkflowVersion != version || result.Definition == nil {
		return nil, errRunProgram
	}
	return &basapi.GetWorkflowResponse{Workflow: &basapi.WorkflowSummary{Id: result.WorkflowID, Version: result.WorkflowVersion, FlowDefinition: result.Definition}}, nil
}

type TracePromoter interface {
	PromoteTrace(context.Context, string, PromoteRequest) (PromotedFlow, error)
}

// Both transports use this write decision. Empty means the active run only.
// An explicit project never falls back to local storage on a denied grant.
func SavePromotedTrace(ctx context.Context, broker TracePromoter, catalog WorkflowCatalog, scope ProjectScopeAuthorizer, sessionID string, req PromoteRequest) (PromotedFlow, error) {
	if strings.TrimSpace(req.ProjectID) != req.ProjectID {
		return PromotedFlow{}, errors.New("use the exact project ID or omit it for a run-owned draft")
	}
	result, err := broker.PromoteTrace(ctx, sessionID, req)
	if err != nil {
		return PromotedFlow{}, err
	}
	if req.ProjectID != "" {
		return PersistPromotedFlow(ctx, catalog, scope, req.ProjectID, result)
	}
	if _, err := runProgramID(result.WorkflowID); err != nil || result.WorkflowVersion < 1 || result.Definition == nil {
		return PromotedFlow{}, errRunProgram
	}
	return result, nil
}
