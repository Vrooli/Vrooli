package appdata

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// FileDigest describes one bounded streaming pass over a regular file. Chunks
// counts read increments (at most SQLiteSnapshotChunkBytes each), so callers
// can report deterministic progress without loading the file into memory.
type FileDigest struct {
	SizeBytes uint64
	SHA256    string
	Chunks    int
}

// DigestFile computes the size, deterministic SHA-256 and chunk count of one
// regular file in bounded 4 MiB reads. Non-regular, empty, over-limit or
// changing files are refused rather than returning a partial digest.
func DigestFile(path string, limit int64) (FileDigest, error) {
	if limit <= 0 {
		return FileDigest{}, fmt.Errorf("%w: invalid digest limit %d", ErrWriteSnapshotTooLarge, limit)
	}
	input, err := os.Open(path)
	if err != nil {
		return FileDigest{}, err
	}
	defer input.Close()
	before, err := input.Stat()
	if err != nil {
		return FileDigest{}, err
	}
	if !before.Mode().IsRegular() {
		return FileDigest{}, ErrNotRegular
	}
	if before.Size() <= 0 || before.Size() > limit {
		return FileDigest{}, fmt.Errorf("%w: source is %d bytes (limit %d)", ErrWriteSnapshotTooLarge, before.Size(), limit)
	}
	hasher := sha256.New()
	buffer := make([]byte, SQLiteSnapshotChunkBytes)
	var total int64
	chunks := 0
	for {
		read, readErr := input.Read(buffer)
		if read > 0 {
			total += int64(read)
			if total > limit {
				return FileDigest{}, fmt.Errorf("%w: source exceeded %d bytes while streaming", ErrWriteSnapshotTooLarge, limit)
			}
			if _, writeErr := hasher.Write(buffer[:read]); writeErr != nil {
				return FileDigest{}, writeErr
			}
			chunks++
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return FileDigest{}, readErr
		}
	}
	after, err := input.Stat()
	if err != nil {
		return FileDigest{}, err
	}
	if total != before.Size() || after.Size() != before.Size() {
		return FileDigest{}, fmt.Errorf("app-data file changed while streaming: %s", path)
	}
	return FileDigest{SizeBytes: uint64(total), SHA256: hex.EncodeToString(hasher.Sum(nil)), Chunks: chunks}, nil
}
