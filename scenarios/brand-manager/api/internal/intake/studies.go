package intake

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// The ZIP's CRC covers the bytes as archived. The migration manifest is
// what detects a study that was lost or damaged before the backup began.
func verifyStudies(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "studies.json"))
	if err != nil {
		return err
	}
	var report struct {
		Files int
		Bytes int64
	}
	if err = json.Unmarshal(raw, &report); err != nil {
		return err
	}
	path := filepath.Join(dir, "studies")
	data, err := os.ReadFile(filepath.Join(path, "checksums.json"))
	if errors.Is(err, fs.ErrNotExist) && report.Files == 0 && report.Bytes == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	var sums map[string]string
	if err = json.Unmarshal(data, &sums); err != nil || sums == nil || len(sums) != report.Files {
		return errors.New("study inventory does not match the import report")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	var total int64
	for name, expected := range sums {
		if !fs.ValidPath(name) {
			return errors.New("invalid study filename")
		}
		file, err := root.FS().Open(name)
		if err != nil {
			return err
		}
		hash := sha256.New()
		size, err := io.Copy(hash, file)
		file.Close()
		if err != nil {
			return err
		}
		if hex.EncodeToString(hash.Sum(nil)) != expected {
			return fmt.Errorf("study checksum mismatch: %q", name)
		}
		total += size
	}
	if total != report.Bytes {
		return errors.New("study size does not match the import report")
	}
	return nil
}
