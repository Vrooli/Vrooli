package releasedesk

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
)

// ReleasePath is where a release's notes are kept in the repository.
func ReleasePath(version string) string { return "docs/releases/" + version + ".md" }

var githubRemote = regexp.MustCompile(`^(?:https?://(?:[^@/]+@)?github\.com/|git@github\.com:|ssh://git@github\.com/)([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// CompareURL builds the GitHub compare page link from the remote URL. It is
// computed offline: nothing is fetched or sent.
func CompareURL(remote, base, head string) (string, string) {
	m := githubRemote.FindStringSubmatch(strings.TrimSpace(remote))
	if m == nil {
		return "", ""
	}
	escape := func(ref string) string {
		parts := strings.Split(ref, "/")
		for i := range parts {
			parts[i] = url.PathEscape(parts[i])
		}
		return strings.Join(parts, "/")
	}
	return fmt.Sprintf("https://github.com/%s/%s/compare/%s...%s?expand=1", m[1], m[2], escape(base), escape(head)), m[1] + "/" + m[2]
}

// Handoff renders exactly what would leave the machine. Copy stays locked
// until the privacy check passes on this exact body.
func (s *Service) Handoff(ctx context.Context, repoID, id string) (*pb.ReleaseHandoff, error) {
	d, snap, view, err := s.reviewedHandoff(ctx, repoID, id)
	if err != nil {
		return nil, err
	}
	repo, err := s.Repos(ctx, repoID)
	if err != nil {
		return nil, err
	}
	base := strings.TrimPrefix(d.BaseRef, "refs/heads/")
	head := strings.TrimPrefix(d.HeadRef, "refs/heads/")
	compareURL, name := CompareURL(repo.RemoteURL, base, head)
	view.RepositoryName = name
	if compareURL != "" && !s.draftEvidenceChanged(d, snap) {
		// The named remote comparison is useful only while both local branch
		// names still resolve to the commits behind the draft.
		currentBase, baseErr := ResolveRef(ctx, s.Git, repo.Dir, d.BaseRef)
		currentHead, headErr := ResolveRef(ctx, s.Git, repo.Dir, d.HeadRef)
		if baseErr == nil && headErr == nil && currentBase == snap.Base.Commit && currentHead == snap.Head.Commit {
			view.CompareUrl = compareURL
		}
	}
	if view.RepositoryName == "" {
		view.RepositoryName = repo.Name
	}
	view.Destination = fmt.Sprintf("Pull request %s ← %s", base, head)
	if view.RepositoryName != "" {
		view.Destination = view.RepositoryName + " · " + view.Destination
	}
	if _, err := os.Lstat(filepath.Join(repo.Dir, filepath.FromSlash(view.ReleasePath))); err == nil {
		view.ReleaseFileExists = true
	}
	view.GithubPublish = s.publishCapability(ctx, repo)
	return view, nil
}

// draftEvidenceChanged uses the same section basis as the draft editor.
func (s *Service) draftEvidenceChanged(d *Desk, snap *Snapshot) bool {
	current := s.currentFingerprints(snap)
	for _, section := range d.Draft.Sections {
		if sectionEvidenceChanged(d, section, current) {
			return true
		}
	}
	return false
}

// reviewedHandoff owns the exact copy subject and its privacy gate. Repository
// presentation and remote capabilities are independent of that review.
func (s *Service) reviewedHandoff(ctx context.Context, repoID, id string) (*Desk, *Snapshot, *pb.ReleaseHandoff, error) {
	d, snap, err := s.LoadDesk(ctx, repoID, id)
	if err != nil {
		return nil, nil, nil, err
	}
	body := DraftMarkdown(&d.Draft)
	suggested, reason, alt, altReason := SuggestVersion(snap)
	version := d.Version
	if version == "" {
		version = suggested
	}
	privacy := s.privacyView(d)
	view := &pb.ReleaseHandoff{
		Title: d.Draft.Title, BodyMarkdown: body, Version: version, SuggestedVersion: suggested, VersionReason: reason,
		AlternativeVersion: alt, AlternativeReason: altReason, ReleasePath: ReleasePath(version), BodyDigest: digestOf([]byte(body)),
		WordCount: int32(WordCount(body)), Privacy: privacy,
	}
	switch {
	case len(d.Draft.Sections) == 0:
		view.CopyLockedReason = "Write the draft first."
	case !privacy.Passed:
		view.CopyLockedReason = fmt.Sprintf("Resolve %d privacy %s first.", privacy.Open, plural(int(privacy.Open), "flag", "flags"))
	default:
		view.CopyUnlocked = true
	}
	return d, snap, view, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// PreparedRelease is a checked release file ready for the writer.
type PreparedRelease struct {
	Repo    Repo
	Path    string
	Content []byte
}

// PrepareReleaseFile checks every precondition for saving the release file:
// a valid version, a passing privacy check on the exact body the operator
// confirmed, and no existing file at the path.
func (s *Service) PrepareReleaseFile(ctx context.Context, repoID, id, version, expectedDigest string) (PreparedRelease, error) {
	if !ValidVersion(version) {
		return PreparedRelease{}, inputErr("versions look like v3.3.0")
	}
	_, _, handoff, err := s.reviewedHandoff(ctx, repoID, id)
	if err != nil {
		return PreparedRelease{}, err
	}
	if !handoff.CopyUnlocked {
		return PreparedRelease{}, inputErr("%s", handoff.CopyLockedReason)
	}
	if version != handoff.Version {
		return PreparedRelease{}, inputErr("the desk's release version is %s; set the version before saving", handoff.Version)
	}
	if expectedDigest == "" || expectedDigest != handoff.BodyDigest {
		return PreparedRelease{}, inputErr("the draft changed since you reviewed it; review the body again")
	}
	repo, err := s.Repos(ctx, repoID)
	if err != nil {
		return PreparedRelease{}, err
	}
	rel := ReleasePath(version)
	if _, err := os.Lstat(filepath.Join(repo.Dir, filepath.FromSlash(rel))); err == nil {
		return PreparedRelease{}, inputErr("%s already exists; the desk never overwrites a release file", rel)
	}
	return PreparedRelease{Repo: repo, Path: rel, Content: []byte(handoff.BodyMarkdown)}, nil
}

var ErrReleaseExists = errors.New("release file already exists")

// WriteReleaseFile creates the release file and nothing else. It refuses
// symlinked parents, never overwrites, and never touches the index: the new
// file arrives unstaged for the operator to review and commit.
func WriteReleaseFile(dir, rel string, content []byte) error {
	if !releaseFile.MatchString(rel) {
		return fmt.Errorf("refusing to write %q: release files live at docs/releases/vX.Y.Z.md", rel)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := ensureReleaseDirectories(root); err != nil {
		return err
	}
	target := filepath.FromSlash(rel)
	f, err := root.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return ErrReleaseExists
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		_ = root.Remove(target)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ContentDigest is the digest reported for a saved file.
func ContentDigest(content []byte) string { return digestOf(content) }

func ensureReleaseDirectories(root *os.Root) error {
	current := ""
	for _, part := range []string{"docs", "releases"} {
		current = filepath.Join(current, part)
		if err := root.Mkdir(current, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err := root.Lstat(current)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("refusing to write through %s: it is not a plain directory", current)
		}
	}

	return nil
}

func (s *Service) publishCapability(ctx context.Context, repo Repo) *pb.PublishCapability {
	publisher := s.Publisher
	if publisher == nil {
		publisher = LockedPublisher{}
	}
	publish := publisher.Capability(ctx, repo)
	// The desk has no publish operation. Even a connected publisher only
	// changes the explanation; creating the pull request stays a future,
	// separately authorized capability.
	capability := &pb.PublishCapability{Available: false, State: "locked", Reason: publish.Reason, ConnectionState: publish.ConnectionState}
	if publish.Available {
		capability.Reason = "GitHub is connected, but publishing from the Release Desk is not enabled. Copy the body or open the compare page."
	}

	return capability
}
