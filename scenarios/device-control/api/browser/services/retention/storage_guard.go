package retention

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

// Keep the receipts for objects the local directory owner cannot retire.
// Check both selection and the last locked step before removal.
func recordingHold(root string, id uuid.UUID) error {
	inv, err := readInventory(filepath.Join(root, id.String()), id)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return ErrExactInventoryInvalid
	}
	if inv.externalCount() != 0 {
		return ErrExactExternalArtifacts
	}
	for _, binding := range inv.ArtifactBindings {
		if binding.ObjectKey != "" || (binding.Storage != "execution_file" && binding.Storage != "inline") {
			return ErrExactInventoryInvalid
		}
	}
	return nil
}

func decodeReceipt(root *os.Root, name string, limit int64, receipt any) error {
	file, err := storage.OpenAssetFile(root, name)
	if err != nil {
		return err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || stat.Size() > limit {
		return ErrExactInventoryInvalid
	}
	dec := json.NewDecoder(io.LimitReader(file, limit+1))
	if dec.Decode(receipt) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		return ErrExactInventoryInvalid
	}
	return nil
}

// A capture can be nested under a caller-selected output directory. Inspect
// only execution summaries and directory IDs, never the captured page files.
func captureEvidence(folder string) ([]uuid.UUID, error) {
	root, err := storage.OpenAssetDirectory(filepath.Dir(folder), filepath.Base(folder))
	if err != nil {
		return nil, ErrExactInventoryInvalid
	}
	defer root.Close()
	var ids []uuid.UUID
	err = fs.WalkDir(root.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return ErrExactInventoryInvalid
		}
		if entry.IsDir() {
			name := entry.Name()
			if rel == "." {
				name = filepath.Base(folder)
			}
			if id, err := uuid.Parse(name); err == nil {
				ids = append(ids, id)
			}
			return nil
		}
		if entry.Name() != "result.json" {
			return nil
		}
		dir := root
		if parent := path.Dir(rel); parent != "." {
			if uuid.Validate(path.Base(parent)) != nil {
				return nil
			}
			dir, err = storage.OpenAssetDirectory(folder, strings.Split(parent, "/")...)
			if err != nil {
				return ErrExactInventoryInvalid
			}
			defer dir.Close()
		}
		var receipt struct {
			Artifacts []struct {
				Metadata struct {
					URL string `json:"view_url"`
				} `json:"metadata"`
			} `json:"capture_artifacts"`
		}
		if err := decodeReceipt(dir, entry.Name(), 16<<20, &receipt); err != nil {
			return ErrExactInventoryInvalid
		}
		for _, artifact := range receipt.Artifacts {
			if url := artifact.Metadata.URL; url != "" && !storage.LocalArtifactURL(url) {
				return ErrExactExternalArtifacts
			}
		}
		return nil
	})
	return ids, err
}

// StorageWarnings reports held executions without exposing object names or paths.
func (report *Report) StorageWarnings() []string {
	var warnings []string
	for _, item := range report.Skipped {
		if item.Reason == ErrExactExternalArtifacts.Error() || item.Reason == ErrExactInventoryInvalid.Error() {
			warnings = append(warnings, item.ExecutionID.String()+": "+item.Reason)
		}
	}
	return warnings
}
