package agentsessions

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
)

func writeJSONLAtomic[T any](path string, values []T) error {
	parentDir := filepath.Dir(path)
	if err := os.MkdirAll(parentDir, 0o750); err != nil {
		return err
	}
	tempFile, err := os.CreateTemp(parentDir, "tmp-*.jsonl")
	if err != nil {
		return err
	}
	tempName := tempFile.Name()
	defer func() {
		if rmErr := os.Remove(tempName); rmErr != nil && !os.IsNotExist(rmErr) {
			slog.Debug("agentsessions: remove temp jsonl failed", "err", rmErr, "path", tempName)
		}
	}()
	for _, value := range values {
		data, err := json.Marshal(value)
		if err != nil {
			if closeErr := tempFile.Close(); closeErr != nil {
				slog.Debug("agentsessions: close temp jsonl failed", "err", closeErr)
			}
			return err
		}
		if _, err := tempFile.Write(append(data, '\n')); err != nil {
			if closeErr := tempFile.Close(); closeErr != nil {
				slog.Debug("agentsessions: close temp jsonl failed", "err", closeErr)
			}
			return err
		}
	}
	if err := tempFile.Sync(); err != nil {
		if closeErr := tempFile.Close(); closeErr != nil {
			slog.Debug("agentsessions: close temp jsonl failed", "err", closeErr)
		}
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tempName, 0o600); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}
