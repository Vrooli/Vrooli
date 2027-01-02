package proposals

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"git-control-tower/internal/trailers"
)

// List returns proposals in queue order with read-time facts.
func (s *Service) List(ctx context.Context, repo Repo, filter ListFilter) ([]View, int, error) {
	filter.RepositoryID = repo.ID
	proposals, err := s.store.List(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	open, err := s.store.CountOpen(ctx, repo.ID)
	if err != nil {
		return nil, 0, err
	}
	views, err := s.views(ctx, repo, proposals)
	return views, open, err
}

// Get returns one proposal with read-time facts. The repository must be the
// proposal's repository.
func (s *Service) Get(ctx context.Context, repo Repo, id string) (View, error) {
	proposal, err := s.store.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	if proposal.RepositoryID != repo.ID {
		return View{}, fmt.Errorf("proposal %s: %w", id, ErrNotFound)
	}
	views, err := s.views(ctx, repo, []Proposal{proposal})
	if err != nil {
		return View{}, err
	}
	return views[0], nil
}

// RepositoryOf returns the repository a proposal belongs to.
func (s *Service) RepositoryOf(ctx context.Context, id string) (string, error) {
	proposal, err := s.store.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return proposal.RepositoryID, nil
}

// views adds freshness, dynamic flags and issues. Shared repository reads
// run once per call, not once per proposal.
func (s *Service) views(ctx context.Context, repo Repo, proposals []Proposal) ([]View, error) {
	views := make([]View, 0, len(proposals))
	var shared *readContext
	for _, proposal := range proposals {
		view := View{Proposal: proposal, CurrentRevision: proposal.Revision}
		view.Issues = trailers.Validate(proposal.Message.Subject, proposal.Message.Body, proposal.Message.Trailers, trailers.ValidateOptions{AgentAuthored: !proposal.CreatedBy.IsHuman() && !proposal.Message.OperatorEdited})
		if proposal.State != StateOpen {
			view.Freshness = Freshness{State: FreshnessNotApplicable, CheckedAt: s.now()}
			view.Review = ProjectReview(EligibilityFacts{
				State: proposal.State, SubjectRevision: proposal.Revision, CurrentRevision: proposal.Revision,
				Captured: Captured(proposal),
			})
			views = append(views, view)
			continue
		}
		if shared == nil {
			loaded, err := s.loadReadContext(ctx, repo)
			if err != nil {
				return nil, err
			}
			shared = &loaded
		}
		view.Freshness = s.freshness(ctx, repo, proposal, *shared)
		view.Files = withDynamicFlags(proposal, *shared)
		view.Review = ProjectReview(EligibilityFacts{
			State: proposal.State, SubjectRevision: proposal.Revision, CurrentRevision: proposal.Revision,
			Captured: Captured(proposal), PriorWorkPaths: UncertainPaths(proposal),
			Branch: proposal.Branch, CurrentBranch: shared.branch,
			StatusChecked: true, StatusError: errors.Join(shared.headErr, shared.stagedErr, shared.branchErr) != nil,
			ContentDrift: view.Freshness.Drifted, KeepLaterChanges: true,
			BaseChanged:          view.Freshness.BaseChanged,
			StagedVersionDiffers: flaggedPaths(view.Files, FlagStagedVersionDiffers),
			ForeignStaged:        view.Freshness.ForeignStaged,
		})
		views = append(views, view)
	}
	return views, nil
}

func flaggedPaths(files []File, code string) []string {
	var paths []string
	for _, file := range files {
		for _, flag := range file.Flags {
			if flag.Code == code {
				paths = append(paths, file.Path)
				break
			}
		}
	}
	return paths
}

type readContext struct {
	head      string
	headErr   error
	branch    string
	branchErr error
	staged    map[string]struct{}
	stagedErr error
	index     map[string]IndexEntry
	openPaths map[string][]string
}

func (s *Service) loadReadContext(ctx context.Context, repo Repo) (readContext, error) {
	var rc readContext
	rc.head, rc.headErr = repo.Git.Head(ctx)
	rc.branch, rc.branchErr = repo.Git.Branch(ctx)
	staged, err := repo.Git.StagedPaths(ctx)
	rc.stagedErr = err
	rc.index, err = repo.Git.IndexEntries(ctx, staged)
	rc.stagedErr = errors.Join(rc.stagedErr, err)
	rc.staged = map[string]struct{}{}
	for _, path := range staged {
		rc.staged[path] = struct{}{}
	}
	open, err := s.store.List(ctx, ListFilter{RepositoryID: repo.ID, Limit: 200})
	if err != nil {
		return readContext{}, err
	}
	rc.openPaths = map[string][]string{}
	for _, proposal := range open {
		for _, file := range proposal.Files {
			rc.openPaths[file.Path] = append(rc.openPaths[file.Path], proposal.ID)
		}
	}
	return rc, nil
}

func (s *Service) freshness(ctx context.Context, repo Repo, proposal Proposal, rc readContext) Freshness {
	fresh := Freshness{State: FreshnessFresh, CurrentHead: rc.head, CheckedAt: s.now()}
	if err := errors.Join(rc.headErr, rc.stagedErr, rc.branchErr); err != nil {
		fresh.State, fresh.Detail = FreshnessUnknown, "repository read failed: "+err.Error()
		return fresh
	}
	if proposal.Branch == "" || rc.branch != proposal.Branch {
		fresh.State, fresh.Detail = FreshnessUnknown, "Destination branch changed or is detached. Check out the intended named branch and adopt a new revision."
		return fresh
	}
	paths := proposal.Paths()
	contents, err := repo.Git.Hash(ctx, paths)
	if err != nil {
		fresh.State, fresh.Detail = FreshnessUnknown, "content hash failed: "+err.Error()
		return fresh
	}
	fresh.recordWorkingContents(proposal, contents)
	if rc.head != proposal.BaseHead {
		changed, err := repo.Git.ChangedPaths(ctx, proposal.BaseHead, rc.head, paths)
		if err != nil {
			fresh.State, fresh.Detail = FreshnessUnknown, "base comparison failed: "+err.Error()
			return fresh
		}
		fresh.BaseChanged = changed
	}
	fresh.ForeignStaged = rc.foreignStaged(paths)
	switch {
	case len(fresh.Drifted) > 0:
		fresh.State = FreshnessDrifted
	case len(fresh.BaseChanged) > 0:
		fresh.State = FreshnessBaseMoved
	}
	return fresh
}

// withDynamicFlags replaces read-time flags: shared paths with other open
// proposals and paths already staged.
func withDynamicFlags(proposal Proposal, rc readContext) []File {
	files := make([]File, 0, len(proposal.Files))
	for _, file := range proposal.Files {
		copyFile := file
		copyFile.Flags = nil
		for _, flag := range file.Flags {
			switch flag.Code {
			case FlagOtherOpenProposal, FlagAlreadyStaged, FlagStagedVersionDiffers:
				continue
			}
			copyFile.Flags = append(copyFile.Flags, flag)
		}
		for _, other := range rc.openPaths[file.Path] {
			if other != proposal.ID {
				copyFile.Flags = append(copyFile.Flags, Flag{Code: FlagOtherOpenProposal, Detail: other})
			}
		}
		if _, staged := rc.staged[file.Path]; staged {
			copyFile.Flags = append(copyFile.Flags, Flag{Code: FlagAlreadyStaged})
			entry, exists := rc.index[file.Path]
			if file.Captured && !matchesIndex(file, entry, exists) {
				copyFile.Flags = append(copyFile.Flags, Flag{Code: FlagStagedVersionDiffers, Detail: "A different version is staged. Review or unstage it before committing the proposal version."})
			}
		}
		files = append(files, copyFile)
	}
	return files
}

func (fresh *Freshness) recordWorkingContents(proposal Proposal, contents map[string]Content) {
	fresh.CurrentBlobs = map[string]string{}
	for _, file := range proposal.Files {
		current := contents[file.Path].ContentID()
		fresh.CurrentBlobs[file.Path] = current
		if current != file.ContentID() || contents[file.Path].SHA256 != file.SHA256 || (file.Captured && !file.Deleted && contents[file.Path].Mode != file.Mode) {
			fresh.Drifted = append(fresh.Drifted, file.Path)
		}
	}
}

func (rc readContext) foreignStaged(paths []string) []string {
	var foreign []string
	inProposal := map[string]struct{}{}
	for _, path := range paths {
		inProposal[path] = struct{}{}
	}
	for path := range rc.staged {
		if _, ok := inProposal[path]; !ok {
			foreign = append(foreign, path)
		}
	}
	sort.Strings(foreign)
	return foreign
}

func matchesIndex(file File, entry IndexEntry, exists bool) bool {
	if file.Deleted {
		return !exists
	}
	return exists && entry.BlobID == file.BlobID && entry.Mode == file.Mode
}
