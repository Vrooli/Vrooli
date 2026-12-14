package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"git-control-tower/internal/pushsafety"
	"sort"
	"strings"
	"sync"
)

// FakeGitRunner implements GitRunner without touching the filesystem or running git.
// Use this in tests to exercise domain logic quickly and safely.
//
// The fake maintains in-memory state representing a simulated git repository:
//   - Branch: current branch info
//   - Staged: files in the index
//   - Unstaged: modified files not staged
//   - Untracked: new files not tracked
//   - Conflicts: files with merge conflicts
//
// This enables testing service logic without risk of affecting real repositories.
type FakeGitRunner struct {
	SafetyReport     *pushsafety.Report
	RecoveryArtifact pushsafety.Artifact
	RecoveryErr      error
	RecoveryCalls    int

	// Repository simulation state
	Branch         FakeBranchState
	LocalBranches  map[string]FakeBranchRef
	RemoteBranches map[string]FakeBranchRef
	Staged         map[string]string // path -> content
	Unstaged       map[string]string // path -> content diff
	Untracked      []string
	Conflicts      []string
	// StatusRecords adds already-encoded porcelain-v2 records for parser and
	// service fixtures that need rename/copy metadata without a real index.
	StatusRecords []string
	IsRepository  bool   // Whether this is a valid git repo
	GitAvailable  bool   // Whether git binary is "installed"
	RepoRoot      string // Configured repository root path
	RemoteURL     string // Configured remote URL (for GetRemoteURL)

	// Error injection for testing error paths
	StatusError          error
	DiffError            error
	StageError           error
	StageWarnings        []string // Warnings to return from Stage()
	UnstageError         error
	CommitError          error
	CommitTreeError      error
	CommitTreeOverride   string
	RevParseError        error
	LookPathError        error
	FetchError           error
	RemoteURLError       error
	ConfigError          error
	DiscardError         error
	PushError            error
	PullError            error
	CloneError           error
	LogError             error
	RemoveFromIndexError error
	BranchesError        error
	CreateBranchError    error
	CheckoutBranchError  error
	TrackRemoteError     error
	CheckRefFormatError  error
	StagedCandidateError error

	// Commit tracking
	LastCommitMsg         string
	LastCommitAuthorName  string
	LastCommitAuthorEmail string
	CommitCount           int

	// History tracking
	HistoryLines   []string
	HistoryDetails []RepoHistoryEntry

	// NumstatLines holds one `git diff --numstat` record per entry, written in
	// the tab-separated form ("<add>\t<del>\t<path>"). DiffNumstat joins them
	// into the NUL-delimited -z framing the real runner produces. A rename is
	// expressed as an empty path field followed by its two paths, e.g.
	// {"1\t0\t", "old.go", "new.go"}.
	NumstatLines []string

	// Config values
	ConfigValues map[string]string

	// Fetch tracking
	FetchCount int

	// Push/Pull tracking
	PushCount int
	PullCount int

	// Push behavior controls
	PushUpdatesRemote bool

	// File frequency simulation
	FileFrequency      map[string]int
	FileFrequencyError error

	// Call tracking for verification (protected by callsMu for concurrent access)
	callsMu sync.Mutex
	Calls   []FakeGitCall
}

// FakeBranchState represents the simulated branch state.
type FakeBranchState struct {
	Head     string
	Upstream string
	OID      string
	Ahead    int
	Behind   int
}

type FakeBranchRef struct {
	Name         string
	Upstream     string
	OID          string
	LastCommitAt string
}

// FakeGitCall records a call made to the fake for test verification.
type FakeGitCall struct {
	Method string
	Args   []string
}

// NewFakeGitRunner creates a FakeGitRunner with sensible defaults.
// By default, it simulates a valid git repository with git available.
func NewFakeGitRunner() *FakeGitRunner {
	now := "2025-01-01 00:00:00 +0000"
	return &FakeGitRunner{
		Branch: FakeBranchState{
			Head: "main",
			OID:  "abc123def456",
		},
		LocalBranches: map[string]FakeBranchRef{
			"main": {
				Name:         "main",
				Upstream:     "origin/main",
				OID:          "abc123def456",
				LastCommitAt: now,
			},
		},
		RemoteBranches: map[string]FakeBranchRef{
			"origin/main": {
				Name:         "origin/main",
				OID:          "abc123def456",
				LastCommitAt: now,
			},
		},
		Staged:            make(map[string]string),
		Unstaged:          make(map[string]string),
		Untracked:         []string{},
		Conflicts:         []string{},
		StatusRecords:     []string{},
		IsRepository:      true,
		GitAvailable:      true,
		RepoRoot:          "/fake/repo",
		ConfigValues:      map[string]string{},
		FileFrequency:     map[string]int{},
		Calls:             []FakeGitCall{},
		PushUpdatesRemote: true,
	}
}

func (f *FakeGitRunner) recordCall(method string, args ...string) {
	f.callsMu.Lock()
	f.Calls = append(f.Calls, FakeGitCall{Method: method, Args: args})
	f.callsMu.Unlock()
}

// StatusPorcelainV2 returns simulated git status output in porcelain v2 format.
func (f *FakeGitRunner) StatusPorcelainV2(ctx context.Context, repoDir string) ([]byte, error) {
	f.recordCall("StatusPorcelainV2", repoDir)

	if f.StatusError != nil {
		return nil, f.StatusError
	}

	var buf bytes.Buffer

	// Branch headers
	buf.WriteString(fmt.Sprintf("# branch.oid %s\x00", f.Branch.OID))
	buf.WriteString(fmt.Sprintf("# branch.head %s\x00", f.Branch.Head))
	if f.Branch.Upstream != "" {
		buf.WriteString(fmt.Sprintf("# branch.upstream %s\x00", f.Branch.Upstream))
		buf.WriteString(fmt.Sprintf("# branch.ab +%d -%d\x00", f.Branch.Ahead, f.Branch.Behind))
	}

	// Staged files (index modified, worktree unchanged)
	for path := range f.Staged {
		// "1 M. N... 100644 100644 100644 hash1 hash2 path"
		buf.WriteString(fmt.Sprintf("1 M. N... 100644 100644 100644 abc123 def456 %s\x00", path))
	}

	// Unstaged files (index unchanged, worktree modified)
	for path := range f.Unstaged {
		buf.WriteString(fmt.Sprintf("1 .M N... 100644 100644 100644 abc123 def456 %s\x00", path))
	}

	// Untracked files
	for _, path := range f.Untracked {
		buf.WriteString(fmt.Sprintf("? %s\x00", path))
	}

	// Conflict files
	for _, path := range f.Conflicts {
		buf.WriteString(fmt.Sprintf("u UU N... 100644 100644 100644 100644 abc def ghi %s\x00", path))
	}

	for _, record := range f.StatusRecords {
		buf.WriteString(record)
		if !strings.HasSuffix(record, "\x00") {
			buf.WriteByte(0)
		}
	}

	return buf.Bytes(), nil
}

// Diff returns simulated diff output for the specified path.
func (f *FakeGitRunner) Diff(ctx context.Context, repoDir string, path string, staged bool) ([]byte, error) {
	f.recordCall("Diff", repoDir, path, fmt.Sprintf("staged=%v", staged))

	if f.DiffError != nil {
		return nil, f.DiffError
	}

	var diffs []string

	if staged {
		// Return diffs for staged files
		for p, content := range f.Staged {
			if path == "" || path == p {
				diffs = append(diffs, f.generateDiff(p, content))
			}
		}
	} else {
		// Return diffs for unstaged files
		for p, content := range f.Unstaged {
			if path == "" || path == p {
				diffs = append(diffs, f.generateDiff(p, content))
			}
		}
	}

	// Sort for deterministic output
	sort.Strings(diffs)
	return []byte(strings.Join(diffs, "\n")), nil
}

func (f *FakeGitRunner) ReadStagedSelection(_ context.Context, repoDir string, paths []string) ([]byte, error) {
	f.recordCall("ReadStagedSelection", append([]string{repoDir}, paths...)...)
	var records strings.Builder
	for _, path := range paths {
		if content, ok := f.Staged[path]; ok {
			fmt.Fprintf(&records, "%x\t%s\x00", []byte(content), path)
		}
	}
	return []byte(records.String()), nil
}

func (f *FakeGitRunner) generateDiff(path, content string) string {
	if content == "" {
		content = "+added line"
	}
	return fmt.Sprintf(`diff --git a/%s b/%s
index 1234567..abcdef0 100644
--- a/%s
+++ b/%s
@@ -1,1 +1,2 @@
 existing line
%s`, path, path, path, path, content)
}

// Stage simulates adding files to the index.
// Returns warnings (if any) and an error if staging failed.
func (f *FakeGitRunner) Stage(ctx context.Context, repoDir string, paths []string) ([]string, error) {
	f.recordCall("Stage", append([]string{repoDir}, paths...)...)

	if f.StageError != nil {
		return f.StageWarnings, f.StageError
	}

	// Move files from unstaged/untracked to staged
	for _, path := range paths {
		// Check if it's an unstaged modification
		if content, ok := f.Unstaged[path]; ok {
			f.Staged[path] = content
			delete(f.Unstaged, path)
			continue
		}

		// Check if it's untracked
		for i, u := range f.Untracked {
			if u == path {
				f.Staged[path] = "+new file"
				f.Untracked = append(f.Untracked[:i], f.Untracked[i+1:]...)
				break
			}
		}
	}

	return f.StageWarnings, nil
}

// Unstage simulates removing files from the index.
func (f *FakeGitRunner) Unstage(ctx context.Context, repoDir string, paths []string) error {
	f.recordCall("Unstage", append([]string{repoDir}, paths...)...)

	if f.UnstageError != nil {
		return f.UnstageError
	}

	// Move files from staged to unstaged
	for _, path := range paths {
		if content, ok := f.Staged[path]; ok {
			f.Unstaged[path] = content
			delete(f.Staged, path)
		}
	}

	return nil
}

// Commit simulates creating a commit.
func (f *FakeGitRunner) Commit(ctx context.Context, repoDir string, message string, options CommitOptions) (CommitResult, error) {
	f.recordCall("Commit", repoDir, message, options.AuthorName, options.AuthorEmail, fmt.Sprintf("no_verify=%v", options.NoVerify))

	if f.CommitError != nil {
		return CommitResult{}, f.CommitError
	}

	// Check if there are staged files
	if len(f.Staged) == 0 {
		return CommitResult{}, fmt.Errorf("nothing to commit")
	}
	tree, _ := f.fakeIndexTree()

	// Clear staged files (they're now committed)
	f.Staged = make(map[string]string)

	// Track commit
	if options.NoEdit {
		if f.LastCommitMsg == "" {
			f.LastCommitMsg = message
		}
	} else {
		f.LastCommitMsg = message
	}
	f.LastCommitAuthorName = options.AuthorName
	f.LastCommitAuthorEmail = options.AuthorEmail
	f.CommitCount++

	// Return a fake commit hash
	if f.CommitTreeOverride != "" {
		tree = f.CommitTreeOverride
	}
	result := CommitResult{Hash: fmt.Sprintf("fake%03d", f.CommitCount), Tree: tree}
	if f.CommitTreeError != nil {
		return CommitResult{Hash: result.Hash}, f.CommitTreeError
	}
	return result, nil
}

func (f *FakeGitRunner) fakeIndexTree() (string, error) {
	paths := make([]string, 0, len(f.Staged))
	for path := range f.Staged {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var candidate strings.Builder
	for _, path := range paths {
		candidate.WriteString(path)
		candidate.WriteByte(0)
		candidate.WriteString(f.Staged[path])
		candidate.WriteByte(0)
	}
	sum := sha256.Sum256([]byte(candidate.String()))
	return fmt.Sprintf("fake-tree-%x", sum[:]), nil
}

// RevParse simulates git rev-parse operations.
func (f *FakeGitRunner) RevParse(ctx context.Context, repoDir string, args ...string) ([]byte, error) {
	f.recordCall("RevParse", append([]string{repoDir}, args...)...)

	if f.RevParseError != nil {
		return nil, f.RevParseError
	}

	for _, arg := range args {
		if out, err, handled := f.revParseSingleArg(repoDir, arg); handled {
			return out, err
		}
	}

	return []byte(""), nil
}

func (f *FakeGitRunner) WriteTree(ctx context.Context, repoDir string) (string, error) {
	f.recordCall("WriteTree", repoDir)
	return f.fakeIndexTree()
}

// revParseSingleArg resolves a single rev-parse argument.
// Returns (output, error, true) if handled, or (nil, nil, false) if the arg is unrecognized.
func (f *FakeGitRunner) revParseSingleArg(repoDir, arg string) ([]byte, error, bool) {
	switch arg {
	case "HEAD":
		if f.Branch.OID == "" {
			return nil, fmt.Errorf("fatal: ambiguous argument 'HEAD'"), true
		}
		return []byte(f.Branch.OID + "\n"), nil, true
	case "@{u}":
		return f.revParseUpstream()
	case "--is-inside-work-tree":
		if f.IsRepository {
			return []byte("true\n"), nil, true
		}
		return nil, fmt.Errorf("fatal: not a git repository"), true
	case "--show-toplevel":
		if f.IsRepository {
			return []byte(repoDir + "\n"), nil, true
		}
		return nil, fmt.Errorf("fatal: not a git repository"), true
	}

	return f.revParseRefLookup(arg)
}

func (f *FakeGitRunner) revParseUpstream() ([]byte, error, bool) {
	upstream := strings.TrimSpace(f.Branch.Upstream)
	if upstream == "" {
		return nil, fmt.Errorf("fatal: no upstream configured"), true
	}
	if ref, ok := f.RemoteBranches[upstream]; ok {
		return []byte(ref.OID + "\n"), nil, true
	}
	return nil, fmt.Errorf("fatal: unknown upstream ref"), true
}

func (f *FakeGitRunner) revParseRefLookup(arg string) ([]byte, error, bool) {
	if ref, ok := f.RemoteBranches[arg]; ok {
		return []byte(ref.OID + "\n"), nil, true
	}
	if strings.HasPrefix(arg, "refs/remotes/") {
		key := strings.TrimPrefix(arg, "refs/remotes/")
		if ref, ok := f.RemoteBranches[key]; ok {
			return []byte(ref.OID + "\n"), nil, true
		}
	}
	return nil, nil, false
}

// LastCommitMessage returns the simulated last commit subject.
func (f *FakeGitRunner) LastCommitMessage(ctx context.Context, repoDir string) (string, error) {
	f.recordCall("LastCommitMessage", repoDir)
	if strings.TrimSpace(f.LastCommitMsg) == "" {
		return "", fmt.Errorf("no commits")
	}
	return f.LastCommitMsg, nil
}

// LookPath simulates checking for the git binary.
func (f *FakeGitRunner) LookPath() (string, error) {
	f.recordCall("LookPath")

	if f.LookPathError != nil {
		return "", f.LookPathError
	}
	if !f.GitAvailable {
		return "", fmt.Errorf("executable file not found in $PATH")
	}
	return "/usr/bin/git", nil
}

// ConfigGet returns a configured git config value.
func (f *FakeGitRunner) ConfigGet(ctx context.Context, repoDir string, key string) (string, error) {
	f.recordCall("ConfigGet", repoDir, key)

	if f.ConfigError != nil {
		return "", f.ConfigError
	}

	if value, ok := f.ConfigValues[key]; ok {
		return value, nil
	}
	return "", fmt.Errorf("config not found")
}

// ResolveRepoRoot returns the configured repository root.
func (f *FakeGitRunner) ResolveRepoRoot(_ context.Context) string {
	f.recordCall("ResolveRepoRoot")

	if !f.IsRepository {
		return ""
	}
	return f.RepoRoot
}

// FetchRemote simulates fetching from a remote.
func (f *FakeGitRunner) FetchRemote(ctx context.Context, repoDir string, remote string, cred *StoredCredential) error {
	f.recordCall("FetchRemote", repoDir, remote)

	if f.FetchError != nil {
		return f.FetchError
	}

	f.FetchCount++
	return nil
}

// FetchRemoteBranch simulates fetching a single branch from a remote.
func (f *FakeGitRunner) FetchRemoteBranch(ctx context.Context, repoDir string, remote string, branch string, cred *StoredCredential) error {
	f.recordCall("FetchRemoteBranch", repoDir, remote, branch)

	if f.FetchError != nil {
		return f.FetchError
	}

	f.FetchCount++
	return nil
}

// GetRemoteURL returns the configured remote URL.
func (f *FakeGitRunner) GetRemoteURL(ctx context.Context, repoDir string, remote string) (string, error) {
	f.recordCall("GetRemoteURL", repoDir, remote)

	if f.RemoteURLError != nil {
		return "", f.RemoteURLError
	}

	if f.RemoteURL == "" {
		return "", fmt.Errorf("fatal: No such remote '%s'", remote)
	}
	return f.RemoteURL, nil
}

// Discard simulates discarding changes.
func (f *FakeGitRunner) Discard(ctx context.Context, repoDir string, paths []string, untracked bool) error {
	f.recordCall("Discard", append([]string{repoDir, fmt.Sprintf("untracked=%v", untracked)}, paths...)...)

	if f.DiscardError != nil {
		return f.DiscardError
	}

	if untracked {
		// Remove from untracked list
		for _, path := range paths {
			for i, u := range f.Untracked {
				if u == path {
					f.Untracked = append(f.Untracked[:i], f.Untracked[i+1:]...)
					break
				}
			}
		}
	} else {
		// Remove from unstaged (tracked files reverted)
		for _, path := range paths {
			delete(f.Unstaged, path)
		}
	}

	return nil
}

// Push simulates pushing to a remote.
func (f *FakeGitRunner) Push(ctx context.Context, repoDir string, remote string, branch string, sourceOID string, setUpstream bool, cred *StoredCredential) error {
	f.recordCall("Push", repoDir, remote, branch, sourceOID, fmt.Sprintf("setUpstream=%v", setUpstream))

	if f.PushError != nil {
		return f.PushError
	}

	f.PushCount++

	// Simulate push by updating ahead count
	if f.Branch.Ahead > 0 {
		f.Branch.Ahead = 0
	}

	if f.PushUpdatesRemote {
		if remote == "" {
			remote = "origin"
		}
		if branch != "" && (sourceOID != "" || f.Branch.OID != "") {
			key := fmt.Sprintf("%s/%s", remote, branch)
			ref := f.RemoteBranches[key]
			ref.Name = key
			ref.OID = sourceOID
			if ref.OID == "" {
				ref.OID = f.Branch.OID
			}
			f.RemoteBranches[key] = ref
		}
	}

	return nil
}

// Pull simulates pulling from a remote.
func (f *FakeGitRunner) Pull(ctx context.Context, repoDir string, remote string, branch string, cred *StoredCredential) error {
	f.recordCall("Pull", repoDir, remote, branch)

	if f.PullError != nil {
		return f.PullError
	}

	f.PullCount++

	// Simulate pull by updating behind count
	if f.Branch.Behind > 0 {
		f.Branch.Behind = 0
	}

	return nil
}

// Clone simulates cloning a repository to a destination.
func (f *FakeGitRunner) Clone(ctx context.Context, destination string, url string, cred *StoredCredential) error {
	f.recordCall("Clone", destination, url)

	if f.CloneError != nil {
		return f.CloneError
	}

	if strings.TrimSpace(destination) != "" {
		f.RepoRoot = destination
	}
	return nil
}

func (f *FakeGitRunner) LogGraph(ctx context.Context, repoDir string, limit int, grep string) ([]byte, error) {
	f.recordCall("LogGraph", repoDir, fmt.Sprintf("limit=%d grep=%q", limit, grep))

	if f.LogError != nil {
		return nil, f.LogError
	}

	lines := f.HistoryLines
	if grep != "" {
		filtered := make([]string, 0, len(lines))
		for _, line := range lines {
			if strings.Contains(line, grep) {
				filtered = append(filtered, line)
			}
		}
		lines = filtered
	}
	if limit > 0 && len(lines) > limit {
		lines = lines[:limit]
	}
	return []byte(strings.Join(lines, "\n")), nil
}

func (f *FakeGitRunner) LogDetails(ctx context.Context, repoDir string, limit int, grep string) ([]byte, error) {
	f.recordCall("LogDetails", repoDir, fmt.Sprintf("limit=%d grep=%q", limit, grep))

	if f.LogError != nil {
		return nil, f.LogError
	}

	entries := f.HistoryDetails
	if grep != "" {
		filtered := make([]RepoHistoryEntry, 0, len(entries))
		for _, entry := range entries {
			if strings.Contains(entry.Subject, grep) {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}

	var out strings.Builder
	for _, entry := range entries {
		message := entry.FullMessage
		if message == "" {
			message = entry.Subject
		}
		out.WriteString(fmt.Sprintf("\x1e%s\x00%s\x00%s\x00%s\x00\n", entry.Hash, entry.Author, entry.Date, message))
		for _, file := range entry.Files {
			out.WriteString(file + "\x00")
		}
	}

	return []byte(out.String()), nil
}

func (f *FakeGitRunner) DiffNumstat(ctx context.Context, repoDir string, staged bool, paths ...string) ([]byte, error) {
	f.recordCall("DiffNumstat", append([]string{repoDir, fmt.Sprintf("staged=%v", staged)}, paths...)...)
	if f.DiffError != nil {
		return nil, f.DiffError
	}
	if len(f.NumstatLines) == 0 {
		return nil, nil
	}
	return []byte(strings.Join(f.NumstatLines, "\x00") + "\x00"), nil
}

func (f *FakeGitRunner) RemoveFromIndex(ctx context.Context, repoDir string, paths []string) error {
	f.recordCall("RemoveFromIndex", append([]string{repoDir}, paths...)...)

	if f.RemoveFromIndexError != nil {
		return f.RemoveFromIndexError
	}

	for _, path := range paths {
		delete(f.Staged, path)
		delete(f.Unstaged, path)
	}
	return nil
}

// ShowCommitDiff simulates showing a diff for a specific commit.
func (f *FakeGitRunner) ShowCommitDiff(ctx context.Context, repoDir string, commit string, path string) ([]byte, error) {
	f.recordCall("ShowCommitDiff", repoDir, commit, path)

	if f.DiffError != nil {
		return nil, f.DiffError
	}

	// Return a simulated commit diff
	if path != "" {
		return []byte(f.generateDiff(path, "+committed change")), nil
	}

	// If no path, return all staged files as a simulated commit
	var diffs []string
	for p := range f.Staged {
		diffs = append(diffs, f.generateDiff(p, "+committed change"))
	}
	return []byte(strings.Join(diffs, "\n")), nil
}

// ShowFileAtCommit simulates getting file content at a specific commit.
func (f *FakeGitRunner) ShowFileAtCommit(ctx context.Context, repoDir string, commit string, path string) ([]byte, error) {
	f.recordCall("ShowFileAtCommit", repoDir, commit, path)

	if f.DiffError != nil {
		return nil, f.DiffError
	}

	// Return simulated file content
	return []byte("line 1\nline 2\nline 3\nmodified line\nline 5\n"), nil
}

// CatFile returns the content of a file in the working tree.
func (f *FakeGitRunner) CatFile(ctx context.Context, repoDir string, path string) ([]byte, error) {
	f.recordCall("CatFile", repoDir, path)

	if f.DiffError != nil {
		return nil, f.DiffError
	}

	// Return simulated file content
	return []byte("line 1\nline 2\nline 3\nline 4\nline 5\n"), nil
}

// ListStagedFiles returns file paths that are currently staged in the index.
func (f *FakeGitRunner) ListStagedFiles(ctx context.Context, repoDir string) ([]string, error) {
	f.recordCall("ListStagedFiles", repoDir)

	if f.StatusError != nil {
		return nil, f.StatusError
	}

	var files []string
	for path := range f.Staged {
		files = append(files, path)
	}
	sort.Strings(files)
	return files, nil
}

// ReadStagedCandidate returns the fake index bytes without consulting the
// simulated working tree.
func (f *FakeGitRunner) ReadStagedCandidate(ctx context.Context, repoDir string) (map[string][]byte, error) {
	f.recordCall("ReadStagedCandidate", repoDir)
	if f.StagedCandidateError != nil {
		return nil, f.StagedCandidateError
	}
	files := make(map[string][]byte, len(f.Staged))
	for path, content := range f.Staged {
		files[path] = []byte(content)
	}
	return files, nil
}

// ListTrackedFiles returns all tracked files in the repository.
func (f *FakeGitRunner) ListTrackedFiles(ctx context.Context, repoDir string) ([]string, error) {
	f.recordCall("ListTrackedFiles", repoDir)

	if f.StatusError != nil {
		return nil, f.StatusError
	}

	// Return simulated tracked files based on staged and unstaged
	var files []string
	for path := range f.Staged {
		files = append(files, path)
	}
	for path := range f.Unstaged {
		files = append(files, path)
	}
	sort.Strings(files)
	return files, nil
}

// ListUntrackedFiles returns all untracked files (respects .gitignore).
func (f *FakeGitRunner) ListUntrackedFiles(ctx context.Context, repoDir string) ([]string, error) {
	f.recordCall("ListUntrackedFiles", repoDir)

	if f.StatusError != nil {
		return nil, f.StatusError
	}

	// Return the untracked files
	result := make([]string, len(f.Untracked))
	copy(result, f.Untracked)
	sort.Strings(result)
	return result, nil
}

func (f *FakeGitRunner) Branches(ctx context.Context, repoDir string) ([]byte, error) {
	f.recordCall("Branches", repoDir)
	if f.BranchesError != nil {
		return nil, f.BranchesError
	}

	var lines []string
	localNames := make([]string, 0, len(f.LocalBranches))
	for name := range f.LocalBranches {
		localNames = append(localNames, name)
	}
	sort.Strings(localNames)
	for _, name := range localNames {
		ref := f.LocalBranches[name]
		line := fmt.Sprintf("refs/heads/%s|%s|%s|%s|%s", name, name, ref.Upstream, ref.OID, ref.LastCommitAt)
		lines = append(lines, line)
	}

	remoteNames := make([]string, 0, len(f.RemoteBranches))
	for name := range f.RemoteBranches {
		remoteNames = append(remoteNames, name)
	}
	sort.Strings(remoteNames)
	for _, name := range remoteNames {
		ref := f.RemoteBranches[name]
		line := fmt.Sprintf("refs/remotes/%s|%s|%s|%s|%s", name, name, ref.Upstream, ref.OID, ref.LastCommitAt)
		lines = append(lines, line)
	}

	return []byte(strings.Join(lines, "\n")), nil
}

func (f *FakeGitRunner) CreateBranch(ctx context.Context, repoDir string, name string, from string) error {
	f.recordCall("CreateBranch", repoDir, name, from)
	if f.CreateBranchError != nil {
		return f.CreateBranchError
	}
	if _, exists := f.LocalBranches[name]; exists {
		return fmt.Errorf("branch already exists")
	}
	oid := f.Branch.OID
	if strings.TrimSpace(from) != "" {
		oid = "from-" + from
	}
	f.LocalBranches[name] = FakeBranchRef{
		Name:         name,
		Upstream:     "",
		OID:          oid,
		LastCommitAt: "2025-01-01 00:00:00 +0000",
	}
	return nil
}

func (f *FakeGitRunner) CheckoutBranch(ctx context.Context, repoDir string, name string) error {
	f.recordCall("CheckoutBranch", repoDir, name)
	if f.CheckoutBranchError != nil {
		return f.CheckoutBranchError
	}
	ref, exists := f.LocalBranches[name]
	if !exists {
		return fmt.Errorf("branch not found")
	}
	f.Branch.Head = name
	f.Branch.Upstream = ref.Upstream
	return nil
}

func (f *FakeGitRunner) TrackRemoteBranch(ctx context.Context, repoDir string, remote string, name string) error {
	f.recordCall("TrackRemoteBranch", repoDir, remote, name)
	if f.TrackRemoteError != nil {
		return f.TrackRemoteError
	}
	remoteName := fmt.Sprintf("%s/%s", remote, name)
	ref, exists := f.RemoteBranches[remoteName]
	if !exists {
		return fmt.Errorf("remote branch not found")
	}
	f.LocalBranches[name] = FakeBranchRef{
		Name:         name,
		Upstream:     remoteName,
		OID:          ref.OID,
		LastCommitAt: ref.LastCommitAt,
	}
	f.Branch.Head = name
	f.Branch.Upstream = remoteName
	return nil
}

func (f *FakeGitRunner) CheckRefFormat(ctx context.Context, repoDir string, name string) error {
	f.recordCall("CheckRefFormat", repoDir, name)
	if f.CheckRefFormatError != nil {
		return f.CheckRefFormatError
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || strings.Contains(trimmed, " ") {
		return fmt.Errorf("invalid branch name")
	}
	return nil
}

func (f *FakeGitRunner) SetUpstream(ctx context.Context, repoDir string, branch string, upstream string) error {
	f.recordCall("SetUpstream", repoDir, branch, upstream)
	branch = strings.TrimSpace(branch)
	upstream = strings.TrimSpace(upstream)
	if branch == "" || upstream == "" {
		return fmt.Errorf("branch and upstream are required")
	}
	f.Branch.Upstream = upstream
	return nil
}

// SetRemoteURL simulates updating a remote's URL.
func (f *FakeGitRunner) SetRemoteURL(ctx context.Context, repoDir string, remote string, url string) error {
	f.recordCall("SetRemoteURL", repoDir, remote, url)

	if f.RemoteURLError != nil {
		return f.RemoteURLError
	}

	f.RemoteURL = url
	return nil
}

// LsRemote simulates listing references from a remote.
func (f *FakeGitRunner) LsRemote(ctx context.Context, repoDir string, remote string, cred *StoredCredential) error {
	f.recordCall("LsRemote", repoDir, remote)

	if f.FetchError != nil {
		return f.FetchError
	}

	if f.RemoteURL == "" {
		return fmt.Errorf("fatal: No such remote '%s'", remote)
	}

	return nil
}

// GrepContent simulates searching file contents.
func (f *FakeGitRunner) GrepContent(ctx context.Context, repoDir string, opts GrepOptions) ([]byte, error) {
	f.recordCall("GrepContent", repoDir, opts.Pattern)

	// Return empty result by default (no matches)
	return []byte{}, nil
}

func (f *FakeGitRunner) LogFileFrequency(ctx context.Context, repoDir string, commitLimit int) (map[string]int, error) {
	f.recordCall("LogFileFrequency", repoDir, fmt.Sprintf("limit=%d", commitLimit))

	if f.FileFrequencyError != nil {
		return nil, f.FileFrequencyError
	}

	result := make(map[string]int, len(f.FileFrequency))
	for k, v := range f.FileFrequency {
		result[k] = v
	}
	return result, nil
}

func (f *FakeGitRunner) InspectPushSafety(ctx context.Context, repo, remote, branch string, cred *StoredCredential) pushsafety.Report {
	if f.SafetyReport != nil {
		return *f.SafetyReport
	}
	return pushsafety.Report{Complete: true, State: "clear", Head: f.Branch.OID, Remote: remote, Branch: branch}
}
func (f *FakeGitRunner) PreparePushRecovery(ctx context.Context, repo, root string, r pushsafety.Report, cred *StoredCredential) (pushsafety.Artifact, error) {
	f.RecoveryCalls++
	return f.RecoveryArtifact, f.RecoveryErr
}

func (f *FakeGitRunner) GetPushRecovery(ctx context.Context, repo, root, key string) (pushsafety.Artifact, error) {
	return f.RecoveryArtifact, f.RecoveryErr
}
