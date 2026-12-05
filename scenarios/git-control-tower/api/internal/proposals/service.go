package proposals

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"git-control-tower/internal/clock"
	"git-control-tower/internal/trailers"
)

const (
	MaxCaptureBytes  = 64 << 20
	maxAnchorFiles   = 50000
	maxProposalPaths = 2000
)

// Service owns proposal lifecycle rules. It never stages or commits outside
// Apply.
type Service struct {
	store         *Store
	now           func() time.Time
	newID         func(prefix string) string
	ownerResolver trailers.Resolver
}

func NewService(store *Store) *Service {
	return &Service{store: store, now: func() time.Time { return time.Now().UTC() }, newID: newID}
}

// WithClock replaces the clock for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	clock.ApplyOverride(&s.now, now)
	return s
}

// ValidationError carries the issues that blocked an agent write.
type ValidationError struct{ Issues []trailers.Issue }

func (e *ValidationError) Error() string {
	var parts []string
	for _, issue := range e.Issues {
		if issue.Severity == trailers.SeverityError {
			parts = append(parts, issue.Key+": "+issue.Message)
		}
	}
	return ErrValidation.Error() + ": " + strings.Join(parts, "; ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

type AnchorRequest struct {
	EffortRef string
	Epoch     string
	Scopes    []string
	Actor     Actor
}

// Anchor fingerprints the files already dirty in a scope.
func (s *Service) Anchor(ctx context.Context, repo Repo, req AnchorRequest) (Anchor, error) {
	if len(req.Scopes) == 0 {
		return Anchor{}, fmt.Errorf("%w: at least one scope is required", ErrInvalid)
	}
	matcher, err := newScopeMatcher(req.Scopes)
	if err != nil {
		return Anchor{}, err
	}
	head, err := repo.Git.Head(ctx)
	if err != nil {
		return Anchor{}, err
	}
	status, err := repo.Git.Status(ctx)
	if err != nil {
		return Anchor{}, err
	}
	var dirty []string
	for _, entry := range status {
		if matcher.Match(entry.Path) {
			dirty = append(dirty, entry.Path)
		}
	}
	dirty = uniqueSorted(dirty)
	if len(dirty) > maxAnchorFiles {
		return Anchor{}, fmt.Errorf("%w: scope has %d dirty files; narrow it below %d", ErrInvalid, len(dirty), maxAnchorFiles)
	}
	contents, err := repo.Git.Hash(ctx, dirty)
	if err != nil {
		return Anchor{}, err
	}
	anchor := Anchor{
		ID: s.newID("gcta-"), RepositoryID: repo.ID, EffortRef: strings.TrimSpace(req.EffortRef),
		Epoch: trailers.NormalizeEpoch(req.Epoch), Scopes: append([]string(nil), req.Scopes...), Head: head,
		Files: make([]AnchorFile, 0, len(dirty)), CreatedBy: req.Actor, CreatedAt: s.now(),
	}
	for _, path := range dirty {
		content := contents[path]
		anchor.Files = append(anchor.Files, AnchorFile{Path: path, Mode: content.Mode, SHA256: content.SHA256, BlobID: content.BlobID, Deleted: content.Deleted})
	}
	return anchor, s.store.SaveAnchor(ctx, anchor)
}

type CreateRequest struct {
	AnchorID     string
	Work         Work
	Subject      string
	Body         string
	Trailers     []trailers.Entry
	Paths        []string
	Evidence     Evidence
	Actor        Actor
	ValidateOnly bool
}

type CreateResult struct {
	View   View
	Issues []trailers.Issue
	Stored bool
}

// Create builds a proposal from listed paths, checks them against the anchor
// and stores it unless ValidateOnly is set. Agent writes with message errors
// are refused; human writes keep the issues as warnings.
func (s *Service) Create(ctx context.Context, repo Repo, req CreateRequest) (CreateResult, error) {
	paths, err := cleanPaths(req.Paths)
	if err != nil {
		return CreateResult{}, err
	}
	if len(paths) == 0 {
		return CreateResult{}, fmt.Errorf("%w: list at least one path", ErrInvalid)
	}
	if len(paths) > maxProposalPaths {
		return CreateResult{}, fmt.Errorf("%w: %d paths exceed the %d-path limit", ErrInvalid, len(paths), maxProposalPaths)
	}
	work := normalizeWork(req.Work)
	anchor, hasAnchor, err := s.resolveAnchor(ctx, repo.ID, req.AnchorID, work)
	if err != nil {
		return CreateResult{}, err
	}
	snapshot, err := readSnapshot(ctx, repo)
	if err != nil {
		return CreateResult{}, err
	}
	var anchorPtr *Anchor
	if hasAnchor {
		anchorPtr = &anchor
	}
	files, excluded, err := buildFiles(ctx, repo, snapshot, paths, anchorPtr, true)
	if err != nil {
		return CreateResult{}, err
	}

	// Submission never alters another review package. Relationships and
	// combining are explicit revision-bound operations.
	files, blobs, err := repo.Git.Capture(ctx, snapshot.head, files)
	if err != nil {
		return CreateResult{}, err
	}

	files, excluded = excludeUnchangedCapture(files, excluded)
	if len(files) == 0 {
		return CreateResult{}, fmt.Errorf("%w: listed contents already match the commit base; staged changes remain untouched", ErrInvalid)
	}

	now := s.now()
	proposal := Proposal{
		ID: s.newID("gctp-"), RepositoryID: repo.ID, State: StateOpen, Revision: 1, CreatedBy: req.Actor,
		BaseHead: snapshot.head, Branch: snapshot.branch, Work: work, Files: files, Excluded: excluded,
		Evidence: req.Evidence, CreatedAt: now, UpdatedAt: now,
	}
	if hasAnchor {
		proposal.Evidence.AnchorID = anchor.ID
	}
	proposal.Message = buildMessage(proposal.ID, work, req.Subject, req.Body, req.Trailers, req.Actor.IsHuman())
	issues := trailers.Validate(proposal.Message.Subject, proposal.Message.Body, proposal.Message.Trailers, trailers.ValidateOptions{AgentAuthored: !req.Actor.IsHuman()})
	if !req.Actor.IsHuman() && trailers.HasErrors(issues) {
		return CreateResult{Issues: issues}, &ValidationError{Issues: issues}
	}
	proposal.Digest = Digest(proposal.BaseHead, proposal.Files, proposal.Message.Rendered)
	detail := fmt.Sprintf("%d files", len(files))
	proposal.Events = []Event{{Action: "created", Actor: req.Actor, Revision: 1, Detail: detail, Timestamp: now}}

	result := CreateResult{Issues: issues}
	if !req.ValidateOnly {
		if err := s.store.InsertWithBlobs(ctx, proposal, blobs); err != nil {
			return CreateResult{}, err
		}
		result.Stored = true
	}
	views, err := s.views(ctx, repo, []Proposal{proposal})
	if err != nil {
		return CreateResult{}, err
	}
	result.View = views[0]
	return result, nil
}

func (s *Service) resolveAnchor(ctx context.Context, repositoryID, anchorID string, work Work) (Anchor, bool, error) {
	if id := strings.TrimSpace(anchorID); id != "" {
		anchor, err := s.store.GetAnchor(ctx, id)
		if err != nil {
			return Anchor{}, false, err
		}
		if anchor.RepositoryID != repositoryID {
			return Anchor{}, false, fmt.Errorf("%w: anchor %s belongs to another repository", ErrInvalid, id)
		}
		return anchor, true, nil
	}
	if work.EffortRef == "" || work.Epoch == "" {
		return Anchor{}, false, nil
	}
	return s.store.LatestAnchor(ctx, repositoryID, work.EffortRef, work.Epoch)
}

func normalizeWork(work Work) Work {
	normalized := Work{EffortRef: strings.TrimSpace(work.EffortRef), EffortRevision: strings.TrimSpace(work.EffortRevision), Epoch: trailers.NormalizeEpoch(work.Epoch)}
	for _, run := range work.RunIDs {
		if run = strings.ToLower(strings.TrimSpace(run)); run != "" && !contains(normalized.RunIDs, run) {
			normalized.RunIDs = append(normalized.RunIDs, run)
		}
	}
	for _, plan := range work.Plans {
		if plan = strings.TrimSpace(plan); plan != "" && !contains(normalized.Plans, plan) {
			normalized.Plans = append(normalized.Plans, plan)
		}
	}
	return normalized
}

// buildMessage renders generated work trailers in registry order, then the
// caller's trailers in their order, with exact duplicates collapsed.
func buildMessage(id string, work Work, subject, body string, extra []trailers.Entry, operatorEdited bool) Message {
	entries := trailers.WorkEntries(trailers.Work{
		EffortRef: work.EffortRef, EffortRevision: work.EffortRevision, Epoch: work.Epoch, FoldedEpochs: work.FoldedEpochs,
		RunIDs: work.RunIDs, Plans: work.Plans, ProposalID: id,
	})
	for _, entry := range extra {
		if strings.TrimSpace(entry.Key) != "" {
			entries = append(entries, trailers.Entry{Key: entry.Key, Value: entry.Value})
		}
	}
	return finishMessage(Message{Subject: strings.TrimSpace(subject), Body: trailers.CleanBody(body), Trailers: entries, OperatorEdited: operatorEdited})
}

func finishMessage(message Message) Message {
	message.Subject = strings.TrimSpace(message.Subject)
	message.Body = trailers.CleanBody(message.Body)
	message.Trailers = trailers.Normalize(message.Trailers)
	message.Rendered = trailers.Render(message.Subject, message.Body, message.Trailers)
	return message
}

// snapshot is one read of repository state used to build files.
type snapshot struct {
	head   string
	branch string
	xy     map[string]string
}

func readSnapshot(ctx context.Context, repo Repo) (snapshot, error) {
	head, err := repo.Git.Head(ctx)
	if err != nil {
		return snapshot{}, err
	}
	branch, err := repo.Git.Branch(ctx)
	if err != nil {
		return snapshot{}, err
	}
	status, err := repo.Git.Status(ctx)
	if err != nil {
		return snapshot{}, err
	}
	snap := snapshot{head: head, branch: branch, xy: map[string]string{}}
	for _, entry := range status {
		snap.xy[entry.Path] = entry.XY
	}
	return snap, nil
}

// buildFiles hashes listed paths and checks them against the anchor. In
// strict mode (create) a listed path without its own change is refused; in
// lenient mode (refresh) it is excluded with a reason.
func buildFiles(ctx context.Context, repo Repo, snap snapshot, paths []string, anchor *Anchor, strict bool) ([]File, []Exclusion, error) {
	var excluded []Exclusion
	var clean []string
	for _, path := range paths {
		if _, dirty := snap.xy[path]; !dirty {
			clean = append(clean, path)
		}
	}
	if len(clean) > 0 {
		ignored, err := repo.Git.Ignored(ctx, clean)
		if err != nil {
			return nil, nil, err
		}
		if strict && len(ignored) > 0 {
			return nil, nil, fmt.Errorf("%w: ignored paths cannot be proposed: %s", ErrInvalid, strings.Join(ignored, ", "))
		}
		if strict {
			return nil, nil, fmt.Errorf("%w: paths have no uncommitted change (list files, not directories): %s", ErrInvalid, strings.Join(clean, ", "))
		}
		for _, path := range clean {
			excluded = append(excluded, Exclusion{Path: path, Reason: "now_clean", Detail: "no uncommitted change remains"})
		}
	}
	var matcher scopeMatcher
	var anchored map[string]AnchorFile
	var deltaCandidates []string
	if anchor != nil {
		var err error
		if matcher, err = newScopeMatcher(anchor.Scopes); err != nil {
			return nil, nil, err
		}
		anchored = map[string]AnchorFile{}
		for _, file := range anchor.Files {
			anchored[file.Path] = file
		}
		for path := range snap.xy {
			if matcher.Match(path) {
				deltaCandidates = append(deltaCandidates, path)
			}
		}
	}
	dirtyListed := subtract(paths, clean)
	contents, err := repo.Git.Hash(ctx, uniqueSorted(append(append([]string(nil), dirtyListed...), deltaCandidates...)))
	if err != nil {
		return nil, nil, err
	}
	changedSinceAnchor := func(path string) bool {
		prior, wasDirty := anchored[path]
		return !wasDirty || prior.ContentID() != contents[path].ContentID() || (prior.Mode != "" && prior.Mode != contents[path].Mode)
	}
	var unchanged, directories []string
	files := make([]File, 0, len(dirtyListed))
	for _, path := range dirtyListed {
		content := contents[path]
		if content.BlobID == DirectoryBlob {
			directories = append(directories, path)
			continue
		}
		file := File{Path: path, Kind: changeKind(snap.xy[path], content), SHA256: content.SHA256, BlobID: content.BlobID, Mode: content.Mode, Deleted: content.Deleted, Source: "listed"}
		switch {
		case anchor == nil:
			file.Flags = append(file.Flags, Flag{Code: FlagNoAnchor})
		case !matcher.Match(path):
			file.Flags = append(file.Flags, Flag{Code: FlagOutsideAnchorScope, Detail: anchor.ID})
		case !changedSinceAnchor(path):
			unchanged = append(unchanged, path)
			continue
		default:
			if _, wasDirty := anchored[path]; wasDirty {
				file.Flags = append(file.Flags, Flag{Code: FlagMixedPrior, Detail: anchor.ID})
			}
		}
		if file.Deleted {
			file.SHA256, file.BlobID = "", ""
		}
		files = append(files, file)
	}
	if len(directories) > 0 {
		if strict {
			return nil, nil, fmt.Errorf("%w: directories and submodules cannot be proposed: %s", ErrInvalid, strings.Join(directories, ", "))
		}
		for _, path := range directories {
			excluded = append(excluded, Exclusion{Path: path, Reason: "directory", Detail: "directories and submodules are not supported"})
		}
	}
	if len(unchanged) > 0 {
		if strict {
			return nil, nil, fmt.Errorf("%w: paths are unchanged since anchor %s: %s", ErrInvalid, anchor.ID, strings.Join(unchanged, ", "))
		}
		for _, path := range unchanged {
			excluded = append(excluded, Exclusion{Path: path, Reason: "unchanged_since_anchor", Detail: anchor.ID})
		}
	}
	listed := map[string]struct{}{}
	for _, path := range paths {
		listed[path] = struct{}{}
	}
	for _, path := range uniqueSorted(deltaCandidates) {
		if _, ok := listed[path]; !ok && changedSinceAnchor(path) {
			excluded = append(excluded, Exclusion{Path: path, Reason: "not_listed", Detail: "changed in the anchor scope since " + anchor.ID})
		}
	}
	if repo.Sandbox != nil && len(files) > 0 {
		if pending, err := repo.Sandbox(ctx); err == nil {
			for i := range files {
				for _, run := range pending[files[i].Path] {
					files[i].Flags = append(files[i].Flags, Flag{Code: FlagSandboxPending, Detail: run})
				}
			}
		}
	}
	sort.Slice(excluded, func(i, j int) bool { return excluded[i].Path < excluded[j].Path })
	return files, excluded, nil
}

func changeKind(xy string, content Content) ChangeKind {
	switch {
	case content.Deleted:
		return KindDeleted
	case xy == "??", strings.HasPrefix(xy, "A"), strings.HasPrefix(xy, "R"), strings.HasPrefix(xy, "C"):
		return KindAdded
	default:
		return KindModified
	}
}

func uniqueSorted(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok || value == "" {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func subtract(values, remove []string) []string {
	var result []string
	for _, value := range values {
		if !contains(remove, value) {
			result = append(result, value)
		}
	}
	return result
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// WithResolver supplies owning scenario reads without coupling the domain to transport.
func (s *Service) WithResolver(resolver trailers.Resolver) *Service {
	s.ownerResolver = resolver
	return s
}

// An index-only difference may be dirty while the final reviewed tree equals
// HEAD. It contributes no commit path, so retain it as an explicit exclusion.
func excludeUnchangedCapture(files []File, excluded []Exclusion) ([]File, []Exclusion) {
	kept := make([]File, 0, len(files))
	for _, file := range files {
		if (file.BlobID == file.BaseBlobID && file.Mode == file.BaseMode) || (file.Deleted && file.BaseBlobID == "") {
			excluded = append(excluded, Exclusion{Path: file.Path, Reason: "matches_commit_base", Detail: "final contents and mode already match the base; staged changes stay untouched"})
		} else {
			kept = append(kept, file)
		}
	}
	return kept, excluded
}
