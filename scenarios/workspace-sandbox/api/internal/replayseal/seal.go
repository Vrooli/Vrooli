// Package replayseal creates immutable-by-policy snapshots for blind bounty
// replays. The returned manifest is the trust anchor: callers must retain it
// outside the candidate workspace and pass it back to Verify after execution.
package replayseal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const manifestName = ".vrooli-replay-seal.json"

// MaxSnapshotBytes is a per-seal admission bound. The F9 flow stores several
// immutable copies per case, so an unbounded source tree could exceed the
// cohort's total storage budget before the runner could inspect the result.
const MaxSnapshotBytes int64 = 512 << 20

var (
	ErrInvalidInput  = errors.New("invalid replay seal input")
	ErrTampered      = errors.New("sealed replay content was modified")
	ErrAlreadySealed = errors.New("replay role already has an immutable seal")
)

// Role distinguishes candidate-visible source from scorer-only reference data.
// The caller is responsible for placing reference snapshots in a path the
// solver cannot access; filesystem mode bits are defense in depth, not a
// substitute for process isolation.
type Role string

const (
	RoleSource    Role = "source"
	RoleCandidate Role = "candidate"
	RoleReference Role = "reference"
)

// Entry identifies one regular file in a sealed tree.
type Entry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest is a portable content inventory. Digest covers the canonical JSON
// representation of CaseID, Role and sorted Entries (excluding Digest).
type Manifest struct {
	Version   int     `json:"version"`
	CaseID    string  `json:"caseId"`
	Role      Role    `json:"role"`
	SandboxID string  `json:"sandboxId,omitempty"`
	Entries   []Entry `json:"entries"`
	Digest    string  `json:"digest"`
}

// SealRequest is the transport-neutral contract for an owner API adapter.
// Destination and Root must be resolved from trusted server configuration;
// adapters must never accept either path from a solver.
type SealRequest struct {
	Root        string `json:"root"`
	Destination string `json:"destination"`
	CaseID      string `json:"caseId"`
	Role        Role   `json:"role"`
}

// VerifyRequest binds verification to the externally retained expected seal.
type VerifyRequest struct {
	Snapshot string   `json:"snapshot"`
	Expected Manifest `json:"expected"`
}

// Sealer is the narrow owner contract suitable for wiring behind Connect RPC.
// Implementations must keep destination/snapshot resolution server-side.
type Sealer interface {
	Seal(SealRequest) (Manifest, error)
	Verify(VerifyRequest) error
}

// FilesystemSealer implements Sealer. Callers must construct requests from
// owner configuration, never directly from untrusted solver input.
type FilesystemSealer struct{}

func (FilesystemSealer) Seal(req SealRequest) (Manifest, error) {
	return Seal(req.Root, req.Destination, req.CaseID, req.Role)
}

func (FilesystemSealer) Verify(req VerifyRequest) error {
	return Verify(req.Snapshot, req.Expected)
}

// Seal copies root into destination and returns a manifest suitable for
// storage outside the candidate's filesystem view. destination must not exist.
func Seal(root, destination, caseID string, role Role) (Manifest, error) {
	return seal(root, destination, caseID, role, "")
}

// SealForSandbox binds the immutable seal to the owner-issued sandbox ID.
// Create retries can then attach the original digest only for the same source
// sandbox, preventing a case/role retry from silently aliasing another tree.
func SealForSandbox(root, destination, caseID string, role Role, sandboxID string) (Manifest, error) {
	if sandboxID == "" || !safeComponent.MatchString(sandboxID) {
		return Manifest{}, fmt.Errorf("%w: sandbox ID must be a safe owner identifier", ErrInvalidInput)
	}
	return seal(root, destination, caseID, role, sandboxID)
}

func seal(root, destination, caseID string, role Role, sandboxID string) (Manifest, error) {
	if strings.TrimSpace(caseID) == "" || (role != RoleSource && role != RoleCandidate && role != RoleReference) {
		return Manifest{}, ErrInvalidInput
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return Manifest{}, fmt.Errorf("resolve source: %w", err)
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return Manifest{}, fmt.Errorf("resolve destination: %w", err)
	}
	if sameOrNested(destination, root) || sameOrNested(root, destination) {
		return Manifest{}, fmt.Errorf("%w: source and destination overlap", ErrInvalidInput)
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return Manifest{}, fmt.Errorf("%w: source must be a directory", ErrInvalidInput)
	}
	if _, err := os.Lstat(destination); err == nil {
		return Manifest{}, fmt.Errorf("%w: destination already exists", ErrInvalidInput)
	} else if !os.IsNotExist(err) {
		return Manifest{}, fmt.Errorf("inspect destination: %w", err)
	}
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return Manifest{}, fmt.Errorf("create destination parent: %w", err)
	}
	tmp, err := os.MkdirTemp(parent, ".replay-seal-*")
	if err != nil {
		return Manifest{}, fmt.Errorf("create staging directory: %w", err)
	}
	defer os.RemoveAll(tmp)

	m := Manifest{Version: 1, CaseID: caseID, Role: role, SandboxID: sandboxID, Entries: []Entry{}}
	var copiedBytes int64
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == manifestName {
			return fmt.Errorf("%w: source contains reserved seal manifest path", ErrInvalidInput)
		}
		if d.Type()&os.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			return fmt.Errorf("%w: unsupported file type at %s", ErrInvalidInput, rel)
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(tmp, filepath.FromSlash(rel)), 0o700)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		outPath := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
			return err
		}
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o400)
		if err != nil {
			return err
		}
		h := sha256.New()
		remaining := MaxSnapshotBytes - copiedBytes
		n, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(in, remaining+1))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if n > remaining {
			return fmt.Errorf("%w: replay snapshot exceeds %d byte limit", ErrInvalidInput, MaxSnapshotBytes)
		}
		copiedBytes += n
		m.Entries = append(m.Entries, Entry{Path: rel, SHA256: hex.EncodeToString(h.Sum(nil)), Size: n})
		return nil
	})
	if err != nil {
		return Manifest{}, fmt.Errorf("snapshot source: %w", err)
	}
	sort.Slice(m.Entries, func(i, j int) bool { return m.Entries[i].Path < m.Entries[j].Path })
	m.Digest, err = digestManifest(m)
	if err != nil {
		return Manifest{}, err
	}
	body, err := json.Marshal(m)
	if err != nil {
		return Manifest{}, err
	}
	if err := os.WriteFile(filepath.Join(tmp, manifestName), body, 0o400); err != nil {
		return Manifest{}, fmt.Errorf("write seal manifest: %w", err)
	}
	if err := makeReadOnly(tmp); err != nil {
		return Manifest{}, fmt.Errorf("protect snapshot: %w", err)
	}
	if err := os.Rename(tmp, destination); err != nil {
		return Manifest{}, fmt.Errorf("publish snapshot: %w", err)
	}
	return m, nil
}

// Verify checks that the stored seal and every regular file match expected.
// expected should come from a trusted record outside the tested workspace.
func Verify(snapshot string, expected Manifest) error {
	if expected.Version != 1 || expected.CaseID == "" || (expected.Role != RoleSource && expected.Role != RoleCandidate && expected.Role != RoleReference) {
		return fmt.Errorf("%w: malformed expected manifest", ErrInvalidInput)
	}
	d, err := digestManifest(expected)
	if err != nil || d != expected.Digest {
		return fmt.Errorf("%w: expected manifest digest mismatch", ErrTampered)
	}
	want := make(map[string]Entry, len(expected.Entries))
	var expectedBytes int64
	for _, e := range expected.Entries {
		if !safeRelative(e.Path) || e.Size < 0 || e.Size > MaxSnapshotBytes-expectedBytes {
			return fmt.Errorf("%w: invalid manifest entry", ErrInvalidInput)
		}
		if _, duplicate := want[e.Path]; duplicate {
			return fmt.Errorf("%w: duplicate manifest entry", ErrInvalidInput)
		}
		want[e.Path] = e
		expectedBytes += e.Size
	}
	rootInfo, err := os.Lstat(snapshot)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: snapshot directory unavailable", ErrTampered)
	}
	manifestPath := filepath.Join(snapshot, manifestName)
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil || !manifestInfo.Mode().IsRegular() || manifestInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: manifest unavailable", ErrTampered)
	}
	body, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("%w: manifest unavailable", ErrTampered)
	}
	var actual Manifest
	if err := json.Unmarshal(body, &actual); err != nil || !manifestsEqual(actual, expected) {
		return ErrTampered
	}
	seen := make(map[string]bool, len(want))
	copyBuffer := make([]byte, 32<<10)
	err = filepath.WalkDir(snapshot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == snapshot || path == filepath.Join(snapshot, manifestName) {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			return ErrTampered
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(snapshot, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		e, ok := want[rel]
		if !ok || seen[rel] {
			return ErrTampered
		}
		seen[rel] = true
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.CopyBuffer(h, io.LimitReader(f, e.Size+1), copyBuffer)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if n != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
			return ErrTampered
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrTampered) {
			return ErrTampered
		}
		return fmt.Errorf("verify snapshot: %w", err)
	}
	if len(seen) != len(want) {
		return ErrTampered
	}
	return nil
}

func safeRelative(path string) bool {
	return path != "" && !filepath.IsAbs(path) && filepath.ToSlash(filepath.Clean(filepath.FromSlash(path))) == path && path != "." && !strings.HasPrefix(path, "../")
}

func sameOrNested(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

func digestManifest(m Manifest) (string, error) {
	type unsigned struct {
		Version   int     `json:"version"`
		CaseID    string  `json:"caseId"`
		Role      Role    `json:"role"`
		SandboxID string  `json:"sandboxId,omitempty"`
		Entries   []Entry `json:"entries"`
	}
	entries := append([]Entry(nil), m.Entries...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	b, err := json.Marshal(unsigned{Version: m.Version, CaseID: m.CaseID, Role: m.Role, SandboxID: m.SandboxID, Entries: entries})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func manifestsEqual(a, b Manifest) bool {
	if a.Version != b.Version || a.CaseID != b.CaseID || a.Role != b.Role || a.SandboxID != b.SandboxID || a.Digest != b.Digest || len(a.Entries) != len(b.Entries) {
		return false
	}
	for i := range a.Entries {
		if a.Entries[i] != b.Entries[i] {
			return false
		}
	}
	return true
}

func makeReadOnly(root string) error {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, path)
		} else if err := os.Chmod(path, 0o400); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i], 0o500); err != nil {
			return err
		}
	}
	return nil
}
