package worker

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// BlobSchema identifies a content-addressed transfer blob.
const BlobSchema = "model-variant-worker-blob/v1"

// MaxBlobBytes bounds one transfer. It is deliberately larger than any current
// model artifact but still finite, so a bad client cannot fill the data root.
const MaxBlobBytes int64 = 64 << 30

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Blob is one verified content-addressed transfer object.
type Blob struct {
	Schema string `json:"schema"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// BlobDir returns the managed blob directory under a data root.
func BlobDir(root string) string {
	return filepath.Join(root, "transfer", "blobs")
}

// BlobPath returns the storage path for a digest.
func BlobPath(root, sha string) string {
	return filepath.Join(BlobDir(root), sha)
}

// PutBlob streams one object into the content-addressed store. It verifies the
// exact digest and byte count before the blob becomes visible, so a partial or
// mismatched upload can never be read by another worker.
func PutBlob(root, expectedSHA string, expectedBytes int64, reader io.Reader) (Blob, error) {
	if err := validateRoot(root); err != nil {
		return Blob{}, err
	}
	if !digestPattern.MatchString(strings.TrimSpace(expectedSHA)) {
		return Blob{}, errors.New("blob sha256 must be 64 lowercase hex characters")
	}
	if expectedBytes < 0 || expectedBytes > MaxBlobBytes {
		return Blob{}, fmt.Errorf("blob size %d is outside 0..%d", expectedBytes, MaxBlobBytes)
	}
	dir := BlobDir(root)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Blob{}, err
	}
	temp, err := os.CreateTemp(dir, ".blob-*.tmp")
	if err != nil {
		return Blob{}, err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return Blob{}, err
	}
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(reader, MaxBlobBytes+1))
	if err != nil {
		_ = temp.Close()
		return Blob{}, fmt.Errorf("write blob: %w", err)
	}
	if err := temp.Close(); err != nil {
		return Blob{}, err
	}
	if written > MaxBlobBytes {
		return Blob{}, errors.New("blob exceeds the maximum transfer size")
	}
	if expectedBytes > 0 && written != expectedBytes {
		return Blob{}, fmt.Errorf("blob is %d bytes, expected %d", written, expectedBytes)
	}
	got := hex.EncodeToString(hash.Sum(nil))
	if got != expectedSHA {
		return Blob{}, fmt.Errorf("blob digest mismatch (got %s)", got)
	}
	final := BlobPath(root, got)
	if err := os.Rename(tempPath, final); err != nil {
		return Blob{}, err
	}
	return Blob{Schema: BlobSchema, SHA256: got, Bytes: written}, nil
}

// OpenBlob opens one stored blob for streaming.
func OpenBlob(root, sha string) (io.ReadSeekCloser, int64, error) {
	if !digestPattern.MatchString(strings.TrimSpace(sha)) {
		return nil, 0, errors.New("blob sha256 must be 64 lowercase hex characters")
	}
	file, err := os.Open(BlobPath(root, sha))
	if err != nil {
		return nil, 0, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, 0, errors.New("blob is not a regular file")
	}
	return file, info.Size(), nil
}

// HasBlob reports whether a verified blob is present.
func HasBlob(root, sha string) bool {
	file, _, err := OpenBlob(root, sha)
	if err != nil {
		return false
	}
	_ = file.Close()
	return true
}

// ExportBlob copies one stored blob to dest after verifying its digest.
func ExportBlob(root, sha, dest string) error {
	file, _, err := OpenBlob(root, sha)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(dest), ".export-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(temp, hash), file); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != sha {
		return fmt.Errorf("exported blob digest mismatch (got %s)", got)
	}
	return os.Rename(tempPath, dest)
}
