package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/vrooli/api-core/storage"
)

// The recording sidecar is also the durable source of content type. Older
// captures without a sidecar can be read as bytes, never as a lease-bound clip.
type evidenceReceipt struct {
	Kind     string `json:"kind,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
	LeaseID  string `json:"lease_id,omitempty"`
	SHA256   string `json:"sha256"`
}

var artifactID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// Never cache a resolved path by ID. A new lease can map the same ID to
// different data. Reads must neither create storage nor fall back to primary.
func (s *Service) artifactPath(ctx context.Context, id string) (string, error) {
	if !artifactID.MatchString(id) || !filepath.IsLocal(id+".bin") {
		return "", errors.New("invalid artifact id")
	}
	if s.fileRoots == nil {
		return "", errors.New("evidence storage is unavailable")
	}
	root, err := s.fileRoots.PickRequired(ctx, storage.ClassData)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(root) {
		return "", errors.New("invalid evidence root")
	}
	return filepath.Join(root, "evidence", id+".bin"), nil
}

func (s *Service) openEvidence(ctx context.Context, id string, write bool) (*os.Root, string, error) {
	path, err := s.artifactPath(ctx, id)
	if err != nil {
		return nil, "", err
	}
	dir, name := filepath.Dir(path), filepath.Base(path)
	if write {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, "", err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, "", err
	}
	if !info.IsDir() {
		return nil, "", errors.New("invalid evidence directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, "", errors.New("evidence directory changed")
	}
	return root, name, nil
}

func (s *Service) persistArtifact(ctx context.Context, id string, data []byte, kind string) error {
	return s.persistEvidence(ctx, id, data, evidenceReceipt{Kind: kind})
}

func (s *Service) persistRecording(ctx context.Context, id string, data []byte, deviceID, leaseID string) error {
	if deviceID == "" || leaseID == "" {
		return errors.New("recording requires a device and lease identity")
	}
	return s.persistEvidence(ctx, id, data, evidenceReceipt{Kind: "video", DeviceID: deviceID, LeaseID: leaseID})
}

func digestBytes(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// Exclusive creation prevents both ID reuse and writes through a link. A
// partially written pair cannot pass the checksum stored before the payload.
func createEvidenceFile(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if err = errors.Join(writeErr, f.Close()); err != nil {
		_ = root.Remove(name)
	}
	return err
}

func (s *Service) persistEvidence(ctx context.Context, id string, data []byte, receipt evidenceReceipt) error {
	root, name, err := s.openEvidence(ctx, id, true)
	if err != nil {
		return fmt.Errorf("open evidence: %w", err)
	}
	defer root.Close()
	// Reserve a new pair only. Publishing a receipt for an older raw
	// capture would associate those bytes with the wrong lease.
	if _, err := root.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return fs.ErrExist
		}
		return err
	}
	receipt.SHA256 = digestBytes(data)
	meta, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	if len(meta) > 4096 {
		return errors.New("evidence metadata too large")
	}
	if err := createEvidenceFile(root, name+".provenance", meta); err != nil {
		return fmt.Errorf("retain provenance: %w", err)
	}
	if err := createEvidenceFile(root, name, data); err != nil {
		_ = root.Remove(name + ".provenance")
		return fmt.Errorf("retain evidence: %w", err)
	}
	s.fileRoots.RecordWrite(ctx)
	return nil
}

func openEvidenceFile(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("invalid evidence file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		f.Close()
		return nil, errors.New("evidence file changed")
	}
	return f, nil
}

// Stop hashing or streaming when a viewer cancels a seek. The restricted
// interface keeps io.Copy from bypassing Read through os.File.WriteTo.
type evidenceStream struct {
	io.ReadSeekCloser
	ctx context.Context
}

func (s evidenceStream) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.ReadSeekCloser.Read(p)
}

// Hash the file descriptor that will actually be served. Checking the
// receipt before sending headers also covers partial range requests.
func verifyEvidenceFile(root *os.Root, name string, f io.ReadSeeker) (evidenceReceipt, error) {
	meta, err := openEvidenceFile(root, name+".provenance")
	if errors.Is(err, fs.ErrNotExist) {
		return evidenceReceipt{}, nil
	}
	if err != nil {
		return evidenceReceipt{}, err
	}
	defer meta.Close()
	metadata, err := io.ReadAll(io.LimitReader(meta, 4097))
	var receipt evidenceReceipt
	if err != nil || len(metadata) > 4096 || json.Unmarshal(metadata, &receipt) != nil ||
		len(receipt.SHA256) != 2*sha256.Size {
		return evidenceReceipt{}, errors.New("invalid evidence metadata")
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return evidenceReceipt{}, err
	}
	if receipt.SHA256 != hex.EncodeToString(hash.Sum(nil)) {
		return evidenceReceipt{}, errors.New("evidence does not match its retained content")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return evidenceReceipt{}, err
	}
	if receipt.Kind == "" && receipt.DeviceID != "" && receipt.LeaseID != "" {
		receipt.Kind = "video"
	}
	return receipt, nil
}

func (s *Service) openArtifact(ctx context.Context, id string) (io.ReadSeekCloser, evidenceReceipt, error) {
	if err := ctx.Err(); err != nil {
		return nil, evidenceReceipt{}, err
	}
	root, name, err := s.openEvidence(ctx, id, false)
	if err != nil {
		return nil, evidenceReceipt{}, err
	}
	defer root.Close()
	f, err := openEvidenceFile(root, name)
	if err != nil {
		return nil, evidenceReceipt{}, err
	}
	stream := evidenceStream{ReadSeekCloser: f, ctx: ctx}
	receipt, err := verifyEvidenceFile(root, name, stream)
	if err != nil {
		f.Close()
		return nil, evidenceReceipt{}, err
	}
	return stream, receipt, nil
}

func (s *Service) readChapter(ctx context.Context, id, deviceID, leaseID string) ([]byte, error) {
	f, r, err := s.openArtifact(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read recording %q: %w", id, err)
	}
	defer f.Close()
	if r.Kind != "video" || r.DeviceID == "" || r.DeviceID != deviceID || r.LeaseID == "" || r.LeaseID != leaseID {
		return nil, fmt.Errorf("recording %q has no matching device lease", id)
	}
	return io.ReadAll(f)
}

// OpenArtifact resolves the request's current route and verifies any
// receipt. The caller closes the stream. Lease identities stay private.
func (s *Service) OpenArtifact(ctx context.Context, id string) (io.ReadSeekCloser, string, error) {
	f, r, err := s.openArtifact(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return f, r.Kind, nil
}
