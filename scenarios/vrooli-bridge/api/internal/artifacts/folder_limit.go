package artifacts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/scopecatalog"
)

// heldBackHere begins the detail of a prepared return that a limit set on this
// computer keeps waiting, stoppedHere that of a transfer it ended. They tell
// that apart from the node's own refusal.
const (
	heldBackHere = "Held back by a limit set on this computer: "
	stoppedHere  = "Stopped by a limit set on this computer: "
	// nothingPlaced and placedAlready are the two ways that goes on.
	nothingPlaced = ". No part of this folder was put in place, and the original is untouched."
	placedAlready = ", but the whole folder was already in place there."
)

// lacks names what the grant given on this computer does not cover for a path
// on the node, or is empty.
func lacks(node FolderNode, path string) string {
	scope, need := scopeFiles, "to operate it"
	if isFull(path) {
		scope, need = scopeAny, "full control for a full path"
	}
	if scopecatalog.Resolve(node.Scopes, scope) {
		return ""
	}
	return need
}

// limitSetHere says how little a node may still do, for a path it needs more.
func limitSetHere(node FolderNode, path string) string {
	switch {
	case lacks(node, path) == "":
		return ""
	case lacks(node, ".") == "":
		return node.Name + " may only use its own files folder"
	}
	return node.Name + " may not be used for files"
}

// heldBack means that a limit set on this computer keeps the folder waiting.
func (t FolderTransfer) heldBack() bool {
	return t.State == FolderWaiting && t.Reason == folders.ReasonNotAllowed && strings.HasPrefix(t.Detail, heldBackHere)
}

// loses reports whether ending a return now could cost the files: it still has
// time to leave, or another computer may have it and has not said so yet.
func (s *FolderService) loses(t FolderTransfer) bool {
	if t.LeaveAt.IsZero() {
		return false
	}
	agreed := t.StandbyID != "" && t.StandbySide != nil && t.StandbySide.Settings > 0
	return s.cfg.Now().Before(t.LeaveAt) || agreed && !t.StandbySide.At.After(t.LeaveAt.Add(lostAfter))
}

// noticeLimit ends a transfer that a limit set on this computer no longer
// allows, or holds it back where ending it could cost the files. The caller
// holds live.mu, so no request moves anything meanwhile. A limit set at the
// node is not looked at here: its agent keeps to that by itself and says so.
func (s *FolderService) noticeLimit(ctx context.Context, t FolderTransfer, live *liveFolder) (FolderTransfer, error) {
	if t.State.Settled() || t.HeldBy != "" {
		return t, nil
	}
	node, err := s.cfg.Nodes.FolderNode(ctx, t.NodeID)
	var missing ErrNodeNotFound
	if errors.As(err, &missing) || err == nil && node.Revoked {
		return t, nil // noticeLoss knows what that means.
	}
	if err != nil {
		return t, err // Nothing moves while it is not known.
	}
	limit := limitSetHere(node, t.There)
	if limit == "" {
		if !t.heldBack() {
			return t, nil
		}
		live.pushNow = true
		return s.change(ctx, t.ID, func(t *FolderTransfer) error {
			if t.heldBack() {
				t.set(FolderWaiting, ReasonPrepared, "")
			}
			return nil
		})
	}
	if t.heldBack() && !t.Asked && s.loses(t) {
		return t, nil
	}
	if live.receiver != nil {
		if stage, _ := live.receiver.Stage(); stage == folders.StageChecking || stage == folders.StagePlaced {
			return t, nil // Everything is here, and nothing more is taken from it.
		}
	}
	live.pushNow = true
	if at := live.closeArrival(t); at != "" {
		return s.arrived(ctx, t.ID, at)
	}
	return s.change(ctx, t.ID, func(t *FolderTransfer) error {
		switch {
		case t.State.Settled() || t.HeldBy != "":
		case s.loses(*t):
			t.Asked, t.NodeSide = false, nil
			t.set(FolderWaiting, folders.ReasonNotAllowed, heldBackHere+limit+". It goes on once that is lifted.")
		default:
			t.Done = max(t.Done, live.done)
			t.settle(FolderFailed, folders.ReasonNotAllowed, stoppedHere+limit+nothingPlaced, s.cfg.Now().UTC())
		}
		return nil
	})
}

// placedThere takes the node's word that a send is in place there, and reports
// whether that changed anything. One that was ended from here in the same moment
// is there as well, and keeps the reason it was ended for.
func (t *FolderTransfer) placedThere(path string, at time.Time) bool {
	switch {
	case t.Description == nil: // It was never told what to put there.
		return false
	case !t.State.Settled():
		t.settle(FolderSent, "", "", at)
	case t.State != FolderFailed:
		return false
	case t.Reason == folders.ReasonCancelled:
		t.set(FolderSent, t.Reason, "Cancelled"+placedAlready)
	case t.Reason == folders.ReasonNotAllowed && strings.HasPrefix(t.Detail, stoppedHere):
		t.set(FolderSent, t.Reason, strings.TrimSuffix(t.Detail, nothingPlaced)+placedAlready)
	default:
		return false
	}
	t.Arrived, t.Done = path, t.Description.Bytes
	// A removal asked before now looked for it without knowing its real name.
	t.RemovedAt, t.StaysBecause = time.Time{}, ""
	return true
}

// withinLimit is asked before a node's request moves anything. Only the node
// the files are on is limited: what another computer brings has left it. The
// caller holds live.mu.
func (d FolderDesk) withinLimit(ctx context.Context, caller string, t FolderTransfer, live *liveFolder) error {
	if caller != t.NodeID {
		return nil
	}
	now, err := d.service.noticeLimit(ctx, t, live)
	if err != nil {
		return err
	}
	if now.State == FolderFailed || now.heldBack() {
		d.goOn(t.ID)
		return folders.Refuse(now.Reason, "%s", now.Detail)
	}
	return nil
}
