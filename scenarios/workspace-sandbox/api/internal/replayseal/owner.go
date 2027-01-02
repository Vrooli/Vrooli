package replayseal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
)

var safeComponent = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

type WorkspacePathResolver func(context.Context, string) (string, error)

// Owner stores sealed snapshots under Workspace Sandbox's durable data root.
// The seal digest is the immutable identity; paths are resolved only by this
// owner and are never included in a create response.
type Owner struct {
	root    string
	resolve WorkspacePathResolver
	mu      sync.Mutex
	locks   map[string]*sync.Mutex
}

func NewOwner(root string, resolve WorkspacePathResolver) (*Owner, error) {
	if strings.TrimSpace(root) == "" || resolve == nil {
		return nil, fmt.Errorf("%w: owner root and workspace resolver are required", ErrInvalidInput)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve seal root: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("create replay seal root: %w", err)
	}
	// A previous owner process may have been interrupted while copying a
	// bounded snapshot. No request can be active before this owner is returned,
	// so stale stage trees are safe to remove now.
	if err := removeSealedTree(filepath.Join(root, ".staging")); err != nil {
		return nil, fmt.Errorf("remove interrupted replay snapshot staging: %w", err)
	}
	return &Owner{root: root, resolve: resolve, locks: make(map[string]*sync.Mutex)}, nil
}

func NewDefaultOwner(resolve WorkspacePathResolver) (*Owner, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return nil, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("workspace-sandbox")
	if err != nil {
		return nil, fmt.Errorf("resolve storage namespace: %w", err)
	}
	path, err := resolver.Path(storage.Options{ScenarioID: scenarioID}, storage.ClassData, "replay-seals")
	if err != nil {
		return nil, fmt.Errorf("resolve replay seal data path: %w", err)
	}
	return NewOwner(path, resolve)
}

type Snapshot struct {
	CaseID    string
	Role      Role
	SandboxID string
	Digest    string
	Files     uint64
	Bytes     uint64
}

type CandidateFile struct {
	Path   string
	Bytes  []byte
	SHA256 string
}

const (
	maxReviewFileBytes = 2 << 20
	maxReviewPageFiles = 64
	maxReviewPageBytes = 8 << 20
)

func (o *Owner) Create(ctx context.Context, sandboxID, caseID string, role Role) (Snapshot, error) {
	if !safeComponent.MatchString(caseID) || !safeComponent.MatchString(sandboxID) {
		return Snapshot{}, fmt.Errorf("%w: case and sandbox ids must be safe owner identifiers", ErrInvalidInput)
	}
	if role != RoleSource && role != RoleCandidate && role != RoleReference {
		return Snapshot{}, fmt.Errorf("%w: unsupported replay role", ErrInvalidInput)
	}
	unlock := o.lockRole(caseID, role)
	defer unlock()
	// A committed seal is the replay input identity. Attach it before reading
	// the current workspace again so a retry after a lost response cannot
	// silently redefine the input from a subsequently changed sandbox.
	if existing, found, err := o.existingRoleSeal(caseID, role, sandboxID); err != nil {
		return Snapshot{}, err
	} else if found {
		return existing, nil
	}
	root, err := o.resolve(ctx, sandboxID)
	if err != nil {
		return Snapshot{}, fmt.Errorf("resolve source sandbox: %w", err)
	}
	stageRoot := filepath.Join(o.root, ".staging")
	if err := os.MkdirAll(stageRoot, 0o700); err != nil {
		return Snapshot{}, fmt.Errorf("create staging root: %w", err)
	}
	stage := filepath.Join(stageRoot, uuid.NewString())
	manifest, err := SealForSandbox(root, stage, caseID, role, sandboxID)
	if err != nil {
		return Snapshot{}, err
	}
	final := o.snapshotPath(caseID, role, manifest.Digest)
	if existing, found, err := o.existingRoleSeal(caseID, role, sandboxID); err != nil {
		_ = removeSealedTree(stage)
		return Snapshot{}, err
	} else if found {
		_ = removeSealedTree(stage)
		return existing, nil
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		_ = removeSealedTree(stage)
		return Snapshot{}, fmt.Errorf("create snapshot parent: %w", err)
	}
	// Seal protects the staged tree immediately. Temporarily restore owner
	// write access so it can be atomically moved out of `.staging`; the final
	// published tree is made read-only again below.
	if err := makeWritableTree(stage); err != nil {
		_ = removeSealedTree(stage)
		return Snapshot{}, fmt.Errorf("prepare replay snapshot for publish: %w", err)
	}
	if err := os.Rename(stage, final); err != nil {
		// Rename may report either EEXIST or ENOTEMPTY when another retry
		// already published this immutable content-addressed path. Verify the
		// destination regardless of errno before treating it as idempotent.
		if _, statErr := os.Lstat(final); statErr == nil {
			if verifyErr := o.verifyAt(final, caseID, role, manifest.Digest); verifyErr == nil {
				_ = removeSealedTree(stage)
				return snapshotInfo(manifest), nil
			}
		}
		_ = removeSealedTree(stage)
		return Snapshot{}, fmt.Errorf("publish replay snapshot: %w", err)
	}
	if err := makeReadOnly(final); err != nil {
		return Snapshot{}, fmt.Errorf("protect published replay snapshot: %w", err)
	}
	return snapshotInfo(manifest), nil
}

func (o *Owner) lockRole(caseID string, role Role) func() {
	key := caseID + "\x00" + string(role)
	o.mu.Lock()
	lock := o.locks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		o.locks[key] = lock
	}
	o.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (o *Owner) existingRoleSeal(caseID string, role Role, sandboxID string) (Snapshot, bool, error) {
	roleDir := filepath.Join(o.root, caseID, string(role))
	entries, err := os.ReadDir(roleDir)
	if os.IsNotExist(err) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("inspect existing replay seal: %w", err)
	}
	var digest string
	for _, entry := range entries {
		if !entry.IsDir() {
			return Snapshot{}, false, fmt.Errorf("%w: unexpected file in replay seal role directory", ErrTampered)
		}
		name := entry.Name()
		if len(name) != 64 {
			return Snapshot{}, false, fmt.Errorf("%w: invalid existing replay seal directory", ErrTampered)
		}
		if digest != "" {
			return Snapshot{}, false, fmt.Errorf("%w: multiple immutable seals exist for case %q role %q", ErrTampered, caseID, role)
		}
		digest = name
	}
	if digest == "" {
		return Snapshot{}, false, nil
	}
	path := filepath.Join(roleDir, digest)
	if err := o.verifyAt(path, caseID, role, digest); err != nil {
		return Snapshot{}, false, err
	}
	body, err := os.ReadFile(filepath.Join(path, manifestName))
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("read existing replay manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return Snapshot{}, false, fmt.Errorf("decode existing replay manifest: %w", err)
	}
	if manifest.SandboxID != sandboxID {
		return Snapshot{}, false, fmt.Errorf("%w: case %q role %q is already bound to another source sandbox", ErrAlreadySealed, caseID, role)
	}
	return snapshotInfo(manifest), true, nil
}

func (o *Owner) Resolve(caseID string, role Role, digest string) (string, error) {
	path := o.snapshotPath(caseID, role, digest)
	if err := o.verifyAt(path, caseID, role, digest); err != nil {
		return "", err
	}
	return path, nil
}

func (o *Owner) Verify(caseID string, role Role, digest string) error {
	return o.verifyAt(o.snapshotPath(caseID, role, digest), caseID, role, digest)
}

// ReadCandidateFile returns bounded source bytes from an owner-verified
// candidate seal. It deliberately does not return the private snapshot path;
// callers must first bind the case and digest to a durable solver receipt.
func (o *Owner) ReadCandidateFile(caseID, digest, relativePath string) ([]byte, string, error) {
	files, err := o.ReadCandidateFiles(caseID, digest, []string{relativePath})
	if err != nil {
		return nil, "", err
	}
	return files[0].Bytes, files[0].SHA256, nil
}

// ReadCandidateFiles verifies a candidate seal once and then checks each
// returned file against its manifest entry. This supports bounded review
// pages without exposing a host path or rescanning the full tree per file.
func (o *Owner) ReadCandidateFiles(caseID, digest string, relativePaths []string) ([]CandidateFile, error) {
	if len(relativePaths) == 0 || len(relativePaths) > maxReviewPageFiles {
		return nil, fmt.Errorf("%w: candidate review page must contain 1 to %d files", ErrInvalidInput, maxReviewPageFiles)
	}
	seen := make(map[string]struct{}, len(relativePaths))
	for _, relativePath := range relativePaths {
		if relativePath == "" || filepath.IsAbs(relativePath) || filepath.ToSlash(filepath.Clean(relativePath)) != relativePath || relativePath == "." || relativePath == manifestName || strings.HasPrefix(relativePath, "../") {
			return nil, fmt.Errorf("%w: candidate path must be a clean relative path", ErrInvalidInput)
		}
		if _, duplicate := seen[relativePath]; duplicate {
			return nil, fmt.Errorf("%w: candidate review page contains duplicate paths", ErrInvalidInput)
		}
		seen[relativePath] = struct{}{}
	}
	root, err := o.Resolve(caseID, RoleCandidate, digest)
	if err != nil {
		return nil, err
	}
	manifestBody, err := os.ReadFile(filepath.Join(root, manifestName))
	if err != nil {
		return nil, fmt.Errorf("%w: candidate manifest unavailable", ErrTampered)
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestBody, &manifest); err != nil || manifest.CaseID != caseID || manifest.Role != RoleCandidate || manifest.Digest != digest {
		return nil, fmt.Errorf("%w: candidate manifest identity mismatch", ErrTampered)
	}
	entries := make(map[string]Entry, len(manifest.Entries))
	for _, entry := range manifest.Entries {
		entries[entry.Path] = entry
	}
	files := make([]CandidateFile, 0, len(relativePaths))
	var totalBytes int64
	for _, relativePath := range relativePaths {
		entry, found := entries[relativePath]
		if !found {
			return nil, fmt.Errorf("%w: candidate file is not in the seal manifest", ErrInvalidInput)
		}
		path := filepath.Join(root, filepath.FromSlash(relativePath))
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: candidate file unavailable", ErrTampered)
		}
		if info.Size() > maxReviewFileBytes || totalBytes+info.Size() > maxReviewPageBytes {
			return nil, fmt.Errorf("%w: candidate review page exceeds byte bound", ErrInvalidInput)
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("read candidate file: %w", err)
		}
		openedInfo, err := file.Stat()
		if err != nil || !openedInfo.Mode().IsRegular() || !os.SameFile(info, openedInfo) {
			_ = file.Close()
			return nil, fmt.Errorf("%w: candidate file changed during review", ErrTampered)
		}
		body, readErr := io.ReadAll(io.LimitReader(file, maxReviewFileBytes+1))
		closeErr := file.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read candidate file: %w", readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close candidate file: %w", closeErr)
		}
		if int64(len(body)) > maxReviewFileBytes || totalBytes+int64(len(body)) > maxReviewPageBytes {
			return nil, fmt.Errorf("%w: candidate review page exceeds byte bound", ErrInvalidInput)
		}
		sum := sha256.Sum256(body)
		fileDigest := hex.EncodeToString(sum[:])
		if int64(len(body)) != entry.Size || fileDigest != entry.SHA256 {
			return nil, fmt.Errorf("%w: candidate file changed after seal verification", ErrTampered)
		}
		totalBytes += int64(len(body))
		files = append(files, CandidateFile{Path: relativePath, Bytes: body, SHA256: fileDigest})
	}
	return files, nil
}

func (o *Owner) snapshotPath(caseID string, role Role, digest string) string {
	return filepath.Join(o.root, caseID, string(role), digest)
}

func (o *Owner) verifyAt(path, caseID string, role Role, digest string) error {
	if !safeComponent.MatchString(caseID) || !safeComponent.MatchString(digest) || (role != RoleSource && role != RoleCandidate && role != RoleReference) {
		return fmt.Errorf("%w: invalid seal identity", ErrInvalidInput)
	}
	if decoded, err := hex.DecodeString(digest); err != nil || len(decoded) != 32 {
		return fmt.Errorf("%w: seal digest must be SHA-256", ErrInvalidInput)
	}
	body, err := os.ReadFile(filepath.Join(path, manifestName))
	if err != nil {
		return fmt.Errorf("%w: sealed manifest unavailable", ErrTampered)
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil || manifest.CaseID != caseID || manifest.Role != role || manifest.Digest != digest {
		return fmt.Errorf("%w: seal identity mismatch", ErrTampered)
	}
	return Verify(path, manifest)
}

func snapshotInfo(m Manifest) Snapshot {
	var total uint64
	for _, entry := range m.Entries {
		if entry.Size > 0 {
			total += uint64(entry.Size)
		}
	}
	return Snapshot{CaseID: m.CaseID, Role: m.Role, SandboxID: m.SandboxID, Digest: m.Digest, Files: uint64(len(m.Entries)), Bytes: total}
}

func removeSealedTree(path string) error {
	_ = filepath.Walk(path, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr == nil && info.IsDir() {
			_ = os.Chmod(p, 0o700)
		} else if walkErr == nil {
			_ = os.Chmod(p, 0o600)
		}
		return nil
	})
	return os.RemoveAll(path)
}

func makeWritableTree(path string) error {
	var dirs []string
	if err := filepath.WalkDir(path, func(p string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		return os.Chmod(p, 0o600)
	}); err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i], 0o700); err != nil {
			return err
		}
	}
	return nil
}
