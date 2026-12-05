package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const activeDatasetConfigName = "active-dataset.json"
const maxActiveDatasetConfigBytes = 8 << 10

type activeDatasetConfig struct {
	Version         int    `json:"version"`
	ActiveDatasetID string `json:"activeDatasetId"`
}

// LoadActiveDatasetID reads the optional, operator-managed recovery selection
// from ConfigDir. Normal installations omit this file and use the newest local
// dataset. The file only selects which one local dataset the app opens; it does
// not add a dataset picker or change API authorization.
func LoadActiveDatasetID(configDir string) (string, error) {
	if strings.TrimSpace(configDir) == "" {
		return "", errors.New("config directory is required")
	}
	path := filepath.Join(configDir, activeDatasetConfigName)
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("open local recovery selection: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxActiveDatasetConfigBytes+1))
	if err != nil {
		return "", fmt.Errorf("read local recovery selection: %w", err)
	}
	if len(data) > maxActiveDatasetConfigBytes {
		return "", fmt.Errorf("local recovery selection exceeds %d bytes", maxActiveDatasetConfigBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config activeDatasetConfig
	if err := decoder.Decode(&config); err != nil {
		return "", fmt.Errorf("decode local recovery selection: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return "", errors.New("local recovery selection must contain exactly one JSON document")
	}
	if config.Version != 1 || strings.TrimSpace(config.ActiveDatasetID) == "" {
		return "", errors.New("local recovery selection requires version 1 and a non-empty activeDatasetId")
	}
	return strings.TrimSpace(config.ActiveDatasetID), nil
}
