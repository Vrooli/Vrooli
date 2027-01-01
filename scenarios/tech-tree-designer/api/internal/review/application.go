package review

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	atlas "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	domain "tech-tree-designer/internal/atlas"
)

// Authority is resolved by the grant owner, independently from an artifact
// owner. Check must bind the live grant to the exact selection, operation,
// relevant bases, allowed effects and required owner validation.
type Authority interface {
	Check(context.Context, string, *pb.Proposal, *pb.Entry) error
}

// Owner is only implemented by adapters that guarantee idempotent conditional
// writes. A failed lookup is unknown, never equivalent to a confirmed absence.
// A successful empty lookup certifies that the operation has no effect in flight.
type Owner interface {
	Lookup(ctx context.Context, operation string) (receipt string, err error)
	Apply(ctx context.Context, operation, grant string, proposal *pb.Proposal, entry *pb.Entry, text string) (receipt string, err error)
}

const (
	accept    = pb.ApplicationAction_APPLICATION_ACTION_ACCEPT_MAPPING
	dispatch  = pb.ApplicationAction_APPLICATION_ACTION_DISPATCH
	reconcile = pb.ApplicationAction_APPLICATION_ACTION_RECONCILE
	cancel    = pb.ApplicationAction_APPLICATION_ACTION_CANCEL
)

func pending(p *pb.Proposal) bool {
	for _, r := range p.Receipts {
		if r.State == "unknown" || r.State == "applying" {
			return true
		}
	}
	return false
}

func overall(receipts []*pb.EntryReceipt) string {
	complete := 0
	state := "held"
	for _, r := range receipts {
		switch r.State {
		case "applied":
			complete++
		case "unknown", "applying":
			return "recovering"
		case "conflicted":
			state = "conflicted"
		case "cancelled":
			state = "cancelled"
		}
	}
	if complete == len(receipts) {
		return "applied"
	}
	if complete > 0 && state != "cancelled" {
		return "partial"
	}
	return state
}

func appendEvent(ctx context.Context, tx *sql.Tx, p *pb.Proposal, r *pb.EntryReceipt) error {
	r.UpdatedAt = stamp()
	_, err := tx.ExecContext(ctx, "INSERT INTO review_event(id,revision,path,state,receipt) VALUES(?,?,?,?,?)", p.Summary.Id, p.Summary.Revision, r.Path, r.State, marshal(r))
	return err
}

// Store intent before dispatch, then append acknowledgement separately. The
// application ID and owner receipt survive cancellation, retries and restarts.
func (s *Service) events(ctx context.Context, p *pb.Proposal, changed []*pb.EntryReceipt, req *pb.ApplySelectionRequest, hash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if req != nil {
		if err = record(ctx, tx, req, hash, req.Revision); err != nil {
			return err
		}
	}
	for _, r := range changed {
		if err = appendEvent(ctx, tx, p, r); err != nil {
			return err
		}
	}
	state := overall(p.Receipts)
	if err = appendEvent(ctx, tx, p, &pb.EntryReceipt{State: state}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) ApplySelection(ctx context.Context, r *pb.ApplySelectionRequest) (*pb.Proposal, error) {
	return s.mutate(ctx, r, func(hash string) (uint32, error) {
		p, err := s.exact(ctx, r.Id, r.Revision)
		if err != nil {
			return 0, err
		}
		if p.Selection == nil || r.SelectionDigest != p.Selection.Digest {
			return 0, precondition("a matching reviewed selection is required")
		}
		if r.Action < accept || r.Action > cancel {
			return 0, invalid("choose a supported application action")
		}
		if r.Action != reconcile && r.Action != cancel && p.HeadRevision != r.Revision {
			return 0, conflict("superseded revisions cannot authorize new effects")
		}
		if p.Summary.State == "cancelled" || p.Summary.State == "applied" {
			return 0, precondition("this selection is closed. Create an amendment for a new change")
		}
		if pending(p) && r.Action != reconcile {
			return 0, precondition("reconcile outstanding owner receipts before taking a new action")
		}
		selected := make([]*pb.Entry, 0, len(p.Selection.Paths))
		isLocal := true
		for _, name := range p.Selection.Paths {
			e := entryAt(p, name)
			if e == nil {
				return 0, precondition("selected entry is missing")
			}
			selected = append(selected, e)
			isLocal = isLocal && e.Owner == local
		}
		if len(p.Receipts) == 0 {
			for _, e := range selected {
				operation := "atlas-review-" + digest([]byte(p.Selection.Digest+"/"+e.Path))
				if e.Owner == local {
					operation = "atlas-review-" + p.Selection.Digest
				}
				p.Receipts = append(p.Receipts, &pb.EntryReceipt{Path: e.Path, OperationId: operation, State: "pending"})
			}
		}
		// Preserve manifest order after reloading the most recent event for each entry.
		byPath := map[string]*pb.EntryReceipt{}
		for _, receipt := range p.Receipts {
			byPath[receipt.Path] = receipt
		}
		p.Receipts = nil
		for _, e := range selected {
			receipt := byPath[e.Path]
			if receipt == nil {
				return 0, precondition("incomplete receipt history, reconcile with the owner")
			}
			p.Receipts = append(p.Receipts, receipt)
		}
		if len(protocolOwners(selected)) > 0 {
			generation := byPath[generationPath]
			if generation == nil {
				generation = &pb.EntryReceipt{Path: generationPath, OperationId: "atlas-generate-" + p.Selection.Digest, State: "pending"}
			}
			p.Receipts = append(p.Receipts, generation)
		}
		if r.Action == cancel {
			for _, receipt := range p.Receipts {
				if receipt.State != "applied" {
					receipt.State = "cancelled"
					receipt.Detail = "No further action. Prior effects remain."
				}
			}
			return r.Revision, s.events(ctx, p, p.Receipts, r, hash)
		}
		if r.Action == accept && !isLocal {
			return 0, denied("a local mapping decision cannot publish repository artifacts")
		}
		if r.Action == dispatch && isLocal {
			return 0, invalid("use Accept mapping for an authored decision")
		}
		if r.Action == dispatch {
			if err = s.qualify(ctx, r.GrantRef, p, selected); err != nil {
				return 0, err
			}
		}
		if r.Action == reconcile && !pending(p) {
			return 0, precondition("there are no outstanding acknowledgements")
		}
		if r.Action != reconcile {
			if _, err = s.checkSelection(ctx, p, p.Selection.Paths); err != nil {
				return 0, err
			}
		}
		if r.Action == dispatch {
			if err := s.checkWorld(ctx, p, selected); err != nil {
				return 0, err
			}
		}
		if isLocal {
			err = s.applyWorld(ctx, p, r, selected, hash)
		} else {
			err = s.applyOwners(ctx, p, r, selected, hash)
		}
		return r.Revision, err
	})
}

func (s *Service) worldRequest(ctx context.Context, p *pb.Proposal, entries []*pb.Entry) (*atlas.CommitWorldRequest, error) {
	request := &atlas.CommitWorldRequest{WorldId: p.Summary.WorldId, ExpectedRevision: p.Summary.WorldRevision, Message: p.Summary.Title, RequestId: "atlas-review-" + p.Selection.Digest}
	for _, e := range entries {
		if e.Owner != local {
			continue
		}
		content, err := s.pinned(ctx, e.Digest)
		if err != nil {
			return nil, err
		}
		request.Changes = append(request.Changes, &atlas.Change{Kind: e.Kind, Id: strings.SplitN(e.Path, "/", 3)[2], Json: content, Remove: e.Operation == "remove"})
	}
	return request, nil
}

// Surface invalid graph deltas at review. For a mixed selection, repeat this
// check immediately before any repository operation can begin.
func (s *Service) checkWorld(ctx context.Context, p *pb.Proposal, entries []*pb.Entry) error {
	request, err := s.worldRequest(ctx, p, entries)
	if err != nil || len(request.Changes) == 0 {
		return err
	}
	if s.world == nil {
		return precondition("Atlas workspace unavailable")
	}
	if err := s.checkMappings(ctx, p, request); err != nil {
		return err
	}
	err = s.world.ValidateReviewedCommit(ctx, request)
	switch {
	case errors.Is(err, domain.ErrConflict):
		return conflict("the world changed, amend the proposal against its current revision")
	case errors.Is(err, domain.ErrInvalid), errors.Is(err, domain.ErrLimit), errors.Is(err, domain.ErrMissing):
		return precondition("cannot apply authored changes: %v", err)
	}
	return err
}

func (s *Service) applyWorld(ctx context.Context, p *pb.Proposal, r *pb.ApplySelectionRequest, entries []*pb.Entry, hash string) error {
	if s.world == nil {
		return precondition("Atlas workspace unavailable")
	}
	var group []*pb.EntryReceipt
	var edited []*pb.Entry
	ready := true
	for i, receipt := range p.Receipts {
		if i < len(entries) && entries[i].Owner == local {
			group = append(group, receipt)
			edited = append(edited, entries[i])
		} else if receipt.State != "applied" {
			ready = false
		}
	}
	if len(group) == 0 || group[0].State == "applied" {
		return nil
	}
	if r.Action == reconcile && group[0].State != "unknown" && group[0].State != "applying" {
		return nil
	}
	request, err := s.worldRequest(ctx, p, edited)
	if err != nil {
		return err
	}
	set := func(state, detail, ref string) {
		for _, receipt := range group {
			receipt.State = state
			receipt.Detail = detail
			receipt.ReceiptRef = ref
		}
	}
	recorded := r
	if len(group) != len(entries) {
		recorded = nil // repository dispatch already retained the request
		if r.Action == dispatch && !ready {
			set("held", "Waiting for repository owners.", "")
			return s.events(ctx, p, group, nil, "")
		}
	}
	ack, err := s.world.LookupCommit(ctx, request)
	if err != nil {
		return precondition("Atlas receipt lookup failed. No changes dispatched")
	}
	if ack == nil && r.Action != reconcile {
		if err := s.checkMappings(ctx, p, request); err != nil {
			if recorded != nil {
				return err
			}
			set("held", "The current provider evidence no longer matches this decision. Amend before accepting.", "")
			return s.events(ctx, p, group, nil, "")
		}
		if r.Action == dispatch {
			if err := s.authority.Check(ctx, r.GrantRef, p, edited[0]); err != nil {
				set("held", "Grant unavailable. The plan has not changed.", "")
				return s.events(ctx, p, group, nil, "")
			}
		}
		set("applying", "Awaiting Atlas commit.", "")
		if err = s.events(ctx, p, group, recorded, hash); err != nil {
			return err
		}
		recorded = nil // request identity was recorded atomically with intent
		var response *atlas.CommitWorldResponse
		response, err = s.world.CommitReviewed(ctx, request)
		ack = response.GetCommit()
	}
	switch {
	case ack != nil:
		set("applied", "Recorded in the authored plan. Implementation remains unverified.", fmt.Sprintf("atlas/%s@%d", request.WorldId, ack.Revision))
	case errors.Is(err, domain.ErrConflict):
		set("conflicted", "The world changed. Inspect the differences and amend this proposal.", "")
	case errors.Is(err, domain.ErrInvalid), errors.Is(err, domain.ErrLimit), errors.Is(err, domain.ErrMissing):
		set("conflicted", err.Error(), "")
	case err != nil:
		set("unknown", "Commit acknowledgement missing. Reconcile with Atlas before retrying.", "")
	default:
		set("held", "Atlas has no commit for this request. Review the current world before retrying.", "")
	}
	return s.events(ctx, p, group, recorded, hash)
}

func (s *Service) applyOwners(ctx context.Context, p *pb.Proposal, r *pb.ApplySelectionRequest, entries []*pb.Entry, hash string) error {
	// Reconciliation performs lookup only. A new explicit request and current
	// grant are required even after a definitive no-effect answer.
	if err := s.events(ctx, p, p.Receipts, r, hash); err != nil {
		return err
	}
	applied := map[string]bool{}
	for i, e := range entries {
		rec := p.Receipts[i]
		if e.Owner == local {
			continue
		}
		if rec.State == "applied" {
			applied[e.Path] = true
			continue
		}
		if r.Action == reconcile && rec.State != "unknown" && rec.State != "applying" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		owner := s.owner(e)
		rec.State, rec.Detail = "held", "A prerequisite is still pending."
		ready := true
		for _, dep := range e.Requires {
			ready = ready && applied[dep]
		}
		if ready || r.Action == reconcile {
			if owner == nil {
				rec.State, rec.Detail = "unknown", "Owner unavailable. Receipt lookup is still required."
			} else if err := s.visitOwner(ctx, owner, p, r, e, rec); err != nil {
				return err
			}
		}
		if err := s.events(ctx, p, []*pb.EntryReceipt{rec}, nil, ""); err != nil {
			return err
		}
		applied[e.Path] = rec.State == "applied"
	}
	if err := s.generate(ctx, p, r, entries); err != nil {
		return err
	}
	return s.applyWorld(ctx, p, r, entries, hash)
}

func (s *Service) visitOwner(ctx context.Context, owner Owner, p *pb.Proposal, r *pb.ApplySelectionRequest, e *pb.Entry, rec *pb.EntryReceipt) error {
	ref, err := owner.Lookup(ctx, rec.OperationId)
	switch {
	case err != nil:
		rec.State, rec.Detail = "unknown", "Owner lookup unavailable. Reconcile before retry."
		return nil
	case ref != "":
		rec.State, rec.Detail, rec.ReceiptRef = "applied", "Confirmed by owner.", ref
		return nil
	case r.Action == reconcile:
		rec.State, rec.Detail = "held", "Owner reports no effect. Recheck authority before retry."
		return nil
	}
	text, err := s.pinned(ctx, e.Digest)
	if err != nil {
		return err
	}
	base, mode, err := s.base(e.Path)
	if err != nil || mode != e.BaseMode || mode != "" && digest([]byte(base)) != e.BaseDigest {
		rec.State, rec.Detail = "conflicted", "File or permissions changed. Amend the base."
		return nil
	}
	if err := s.authority.Check(ctx, r.GrantRef, p, e); err != nil {
		rec.State, rec.Detail = "held", "Grant unavailable, expired, revoked or outside scope."
		return nil
	}
	rec.State, rec.Detail = "applying", "Awaiting owner acknowledgement."
	if err := s.events(ctx, p, []*pb.EntryReceipt{rec}, nil, ""); err != nil {
		return err
	}
	ref, err = owner.Apply(ctx, rec.OperationId, r.GrantRef, p, e, text)
	if fileConflict(err) {
		rec.State, rec.Detail = "conflicted", "File or permissions changed during application."
	} else if err != nil || ref == "" {
		rec.State, rec.Detail = "unknown", "Acknowledgement missing. Query the owner before retry."
	} else {
		rec.State, rec.Detail, rec.ReceiptRef = "applied", "Effect confirmed. Re-observe the source separately.", ref
	}
	return nil
}
