package resources

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/binaryfetch"
)

// FinalizePythonWheels removes build-local files from module-only wheel trees.
// uv records the host interpreter in scripts and the install time in cache metadata.
func FinalizePythonWheels(step binaryfetch.ComposeStep, root string) error {
	if !step.ModuleOnly {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasSuffix(entry.Name(), ".dist-info") {
			continue
		}
		record := filepath.Join(root, entry.Name(), "RECORD")
		if err := removeBuildLocalWheelRecords(root, record); err != nil {
			return fmt.Errorf("finalize wheel record %s: %w", record, err)
		}
	}
	return nil
}

func removeBuildLocalWheelRecords(root, record string) error {
	data, err := os.ReadFile(record)
	if err != nil {
		return err
	}
	rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		return err
	}
	kept := rows[:0]
	cacheMetadata := filepath.Base(filepath.Dir(record)) + "/uv_cache.json"
	for _, row := range rows {
		if row[0] == cacheMetadata {
			if err := os.Remove(filepath.Join(filepath.Dir(record), "uv_cache.json")); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		dir, name, found := strings.Cut(row[0], "/")
		if !found || (dir != "bin" && dir != "Scripts") || !filepath.IsLocal(name) || filepath.Base(name) != name || strings.Contains(name, "\\") {
			kept = append(kept, row)
			continue
		}
		scriptDir := filepath.Join(root, dir)
		info, err := os.Lstat(scriptDir)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("wheel script directory %s is not a directory", scriptDir)
			}
			if err := os.Remove(filepath.Join(scriptDir, name)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	if len(kept) == len(rows) {
		return nil
	}
	var output bytes.Buffer
	if err := csv.NewWriter(&output).WriteAll(kept); err != nil {
		return err
	}
	return os.WriteFile(record, output.Bytes(), 0o644)
}
