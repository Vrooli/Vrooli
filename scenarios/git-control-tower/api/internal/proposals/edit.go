package proposals

import (
	"context"
	"fmt"
	"strings"

	"git-control-tower/internal/trailers"
)

type EditRequest struct {
	ID               string
	ExpectedRevision int
	Subject          *string
	Body             *string
	Trailers         []trailers.Entry
	ReplaceTrailers  bool
	RemovePaths      []string
	Actor            Actor
}

// Edit changes the message or drops files and creates a new revision.
func (s *Service) Edit(ctx context.Context, repo Repo, req EditRequest) (View, []trailers.Issue, error) {
	proposal, err := s.openRevision(ctx, repo, req.ID, req.ExpectedRevision)
	if err != nil {
		return View{}, nil, err
	}
	previous := proposal.Revision
	message, changes := req.editMessage(proposal.Message)
	if len(req.RemovePaths) > 0 {
		remove, err := cleanPaths(req.RemovePaths)
		if err != nil {
			return View{}, nil, err
		}
		var kept []File
		for _, file := range proposal.Files {
			if !contains(remove, file.Path) {
				kept = append(kept, file)
			}
		}
		if len(kept) == 0 {
			return View{}, nil, fmt.Errorf("%w: removing every file empties the proposal; withdraw it instead", ErrInvalid)
		}
		if len(kept) != len(proposal.Files) {
			proposal.Files, changes = kept, append(changes, fmt.Sprintf("removed %d files", len(proposal.Files)-len(kept)))
		}
	}
	if len(changes) == 0 {
		view, err := s.Get(ctx, repo, proposal.ID)
		return view, view.Issues, err
	}
	if req.Actor.IsHuman() {
		message.OperatorEdited = true
	}
	message = finishMessage(message)
	issues := trailers.Validate(message.Subject, message.Body, message.Trailers, trailers.ValidateOptions{AgentAuthored: !req.Actor.IsHuman()})
	if !req.Actor.IsHuman() && trailers.HasErrors(issues) {
		return View{}, issues, &ValidationError{Issues: issues}
	}
	now := s.now()
	proposal.Message = message
	proposal.Revision++
	proposal.UpdatedAt = now
	proposal.Digest = Digest(proposal.BaseHead, proposal.Files, message.Rendered)
	proposal.Events = append(proposal.Events, Event{Action: "edited", Actor: req.Actor, Revision: proposal.Revision, Detail: strings.Join(changes, ", "), Timestamp: now})
	if err := s.store.Update(ctx, proposal, previous, StateOpen); err != nil {
		return View{}, nil, err
	}
	view, err := s.Get(ctx, repo, proposal.ID)
	return view, issues, err
}

// Withdraw ends an open proposal. History is kept.
func (s *Service) Withdraw(ctx context.Context, repo Repo, id, reason string, actor Actor) (View, error) {
	return s.Close(ctx, repo, id, 0, reason, "", actor)
}

func (s *Service) Close(ctx context.Context, repo Repo, id string, expectedRevision int, reason, replacementID string, actor Actor) (View, error) {
	proposal, err := s.openRevision(ctx, repo, id, expectedRevision)
	if err != nil {
		return View{}, err
	}
	now := s.now()
	proposal.UpdatedAt = now
	detail := strings.TrimSpace(reason)
	if replacementID != "" {
		if expectedRevision <= 0 || replacementID == id {
			return View{}, fmt.Errorf("%w: replacement requires a reviewed revision and a different proposal", ErrInvalid)
		}
		replacement, err := s.store.Get(ctx, replacementID)
		if err != nil {
			return View{}, err
		}
		if replacement.RepositoryID != repo.ID {
			return View{}, ErrNotFound
		}
		if replacement.State != StateOpen && replacement.State != StateCommitted {
			return View{}, fmt.Errorf("%w: replacement must be open or committed", ErrInvalid)
		}
		if err := transitionState(&proposal, StateSuperseded); err != nil {
			return View{}, err
		}
		proposal.SupersededBy = replacement.ID
		detail += fmt.Sprintf("; replaced explicitly by %s r%d", replacement.ID, replacement.Revision)
		detail += replacementOmissions(proposal, replacement)
	} else if err := transitionState(&proposal, StateWithdrawn); err != nil {
		return View{}, err
	}
	proposal.Events = append(proposal.Events, Event{Action: "withdrawn", Actor: actor, Revision: proposal.Revision, Detail: detail + "; working tree and index untouched", Timestamp: now})
	if err := s.store.Update(ctx, proposal, proposal.Revision, StateOpen); err != nil {
		return View{}, err
	}
	return s.Get(ctx, repo, id)
}

// Refresh re-hashes current content into a new revision. Paths that became
// clean are dropped; when none remain the proposal is superseded. The
// message, including operator edits, is kept.
func (s *Service) Refresh(ctx context.Context, repo Repo, id string, expectedRevision int, actor Actor) (View, []string, error) {
	proposal, err := s.openRevision(ctx, repo, id, expectedRevision)
	if err != nil {
		return View{}, nil, err
	}
	previous := proposal.Revision
	snap, err := readSnapshot(ctx, repo)
	if err != nil {
		return View{}, nil, err
	}
	var anchor *Anchor
	if proposal.Evidence.AnchorID != "" {
		loaded, err := s.store.GetAnchor(ctx, proposal.Evidence.AnchorID)
		if err != nil {
			return View{}, nil, err
		}
		anchor = &loaded
	}
	files, excluded, err := buildFiles(ctx, repo, snap, proposal.Paths(), anchor, false)
	if err != nil {
		return View{}, nil, err
	}
	var capturedBlobs map[string][]byte
	if len(files) > 0 {
		var blobs map[string][]byte
		files, blobs, err = repo.Git.Capture(ctx, snap.head, files)
		if err != nil {
			return View{}, nil, err
		}
		files, excluded = excludeUnchangedCapture(files, excluded)
		capturedBlobs = referencedProposalBlobs(files, blobs)
	}
	dropped := droppedRefreshPaths(excluded)
	now := s.now()
	proposal.UpdatedAt = now
	if len(files) == 0 {
		if err := transitionState(&proposal, StateSuperseded); err != nil {
			return View{}, nil, err
		}
		proposal.Excluded = excluded
		proposal.Events = append(proposal.Events, Event{Action: "superseded", Actor: actor, Revision: proposal.Revision, Detail: "every path is clean or unchanged since the anchor", Timestamp: now})
		if err := s.store.Update(ctx, proposal, previous, StateOpen); err != nil {
			return View{}, nil, err
		}
		view, err := s.Get(ctx, repo, id)
		return view, dropped, err
	}
	proposal.Files, proposal.Excluded = files, excluded
	proposal.BaseHead, proposal.Branch = snap.head, snap.branch
	proposal.Revision++
	proposal.Digest = Digest(proposal.BaseHead, proposal.Files, proposal.Message.Rendered)
	detail := "re-hashed current content"
	if len(dropped) > 0 {
		detail += "; dropped " + strings.Join(dropped, ", ")
	}
	proposal.Events = append(proposal.Events, Event{Action: "refreshed", Actor: actor, Revision: proposal.Revision, Detail: detail, Timestamp: now})
	if err := s.store.UpdateWithBlobs(ctx, proposal, previous, StateOpen, capturedBlobs); err != nil {
		return View{}, nil, err
	}
	view, err := s.Get(ctx, repo, id)
	return view, dropped, err
}

func referencedProposalBlobs(files []File, captured map[string][]byte) map[string][]byte {
	if len(captured) == 0 {
		return nil
	}
	wanted := make(map[string]struct{}, len(files)*2)
	for _, file := range files {
		if file.BaseBlobID != "" {
			wanted[file.BaseBlobID] = struct{}{}
		}
		if !file.Deleted && file.BlobID != "" {
			wanted[file.BlobID] = struct{}{}
		}
	}
	retained := make(map[string][]byte, len(wanted))
	for id := range wanted {
		if content, ok := captured[id]; ok {
			retained[id] = content
		}
	}
	return retained
}

func (s *Service) openRevision(ctx context.Context, repo Repo, id string, expectedRevision int) (Proposal, error) {
	proposal, err := s.store.Get(ctx, id)
	if err != nil {
		return Proposal{}, err
	}
	if proposal.RepositoryID != repo.ID {
		return Proposal{}, fmt.Errorf("proposal %s: %w", id, ErrNotFound)
	}
	if proposal.State != StateOpen {
		return Proposal{}, fmt.Errorf("%w: proposal %s is %s", ErrNotOpen, id, proposal.State)
	}
	if expectedRevision > 0 && expectedRevision != proposal.Revision {
		return Proposal{}, fmt.Errorf("%w: expected revision %d, current %d", ErrConflict, expectedRevision, proposal.Revision)
	}
	return proposal, nil
}

// SubjectEvidence is the proposal part of an apply intent digest: the
// retained proposal digest and destination branch. Strict mode also binds
// current working contents; preserved-files mode deliberately excludes later
// working edits. Human control separately binds HEAD, mode and staged contents.
func (s *Service) SubjectEvidence(ctx context.Context, repo Repo, subjectContext string) ([]byte, error) {
	id, revision, ok := ParseSubjectContext(subjectContext)
	if !ok {
		return nil, fmt.Errorf("%w: subject context must be proposal:<id>@<revision>", ErrInvalid)
	}
	proposal, err := s.openRevision(ctx, repo, id, revision)
	if err != nil {
		return nil, err
	}
	contents := map[string]Content{}
	if !KeepsLaterChanges(subjectContext) {
		contents, err = repo.Git.Hash(ctx, proposal.Paths())
		if err != nil {
			return nil, err
		}
	}
	var builder strings.Builder
	builder.WriteString(proposal.Digest)
	branch, err := repo.Git.Branch(ctx)
	if err != nil {
		return nil, err
	}
	builder.WriteString("\x00branch=" + branch)
	if !KeepsLaterChanges(subjectContext) {
		for _, path := range proposal.Paths() {
			builder.WriteString("\x00" + path + "=" + contents[path].ContentID())
		}
	}
	return []byte(builder.String()), nil
}

func (req EditRequest) editMessage(message Message) (Message, []string) {
	var changes []string
	if req.Subject != nil && strings.TrimSpace(*req.Subject) != message.Subject {
		message.Subject, changes = *req.Subject, append(changes, "subject")
	}
	if req.Body != nil && trailers.CleanBody(*req.Body) != message.Body {
		message.Body, changes = *req.Body, append(changes, "body")
	}
	if req.ReplaceTrailers {
		var replaced []trailers.Entry
		for _, entry := range req.Trailers {
			if strings.TrimSpace(entry.Key) != "" {
				replaced = append(replaced, trailers.Entry{Key: entry.Key, Value: entry.Value})
			}
		}
		message.Trailers, changes = replaced, append(changes, "trailers")
	}
	return message, changes
}

func droppedRefreshPaths(excluded []Exclusion) []string {
	var dropped []string
	for _, exclusion := range excluded {
		if exclusion.Reason == "now_clean" || exclusion.Reason == "unchanged_since_anchor" || exclusion.Reason == "matches_commit_base" {
			dropped = append(dropped, exclusion.Path)
		}
	}
	return dropped
}

func replacementOmissions(proposal, replacement Proposal) string {
	var omitted []string
	for _, f := range proposal.Files {
		if !contains(replacement.Paths(), f.Path) {
			omitted = append(omitted, f.Path)
		}
	}
	if len(omitted) > 0 {
		return "; replacement does not include: " + strings.Join(omitted, ", ")
	}
	return ""
}
