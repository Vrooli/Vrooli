package captures

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
)

// Service encapsulates file + metadata operations for captures.
type Service struct {
	resolver *storage.Resolver
	opts     storage.Options
	store    Store
	filesDir string
}

// NewService creates a new captures service.
func NewService(resolver *storage.Resolver, opts storage.Options, filesDir string, store Store) *Service {
	return &Service{
		resolver: resolver,
		opts:     opts,
		store:    store,
		filesDir: filesDir,
	}
}

// Store returns the underlying metadata store.
func (s *Service) Store() Store {
	return s.store
}

func (s *Service) capturesDir() (string, error) {
	if s.filesDir != "" {
		if err := os.MkdirAll(s.filesDir, 0o700); err != nil {
			return "", err
		}
		return s.filesDir, nil
	}
	return storage.EnsureClassDir(s.resolver, s.opts, storage.ClassData, 0o700)
}

// SaveCapture moves a file from srcPath into the persistent captures directory and records metadata.
func (s *Service) SaveCapture(scenarioName string, captureType CaptureType, sourceSession, srcPath string, width, height int, durationMs int64) (*Capture, error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return nil, fmt.Errorf("opening source file: %w", err)
	}
	captured, err := s.saveReader(scenarioName, captureType, sourceSession, filepath.Ext(srcPath), src, width, height, durationMs)
	closeErr := src.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return captured, fmt.Errorf("closing capture source: %w", closeErr)
	}
	_ = os.Remove(srcPath)
	return captured, nil
}

// SaveCaptureCopy persists one capture from srcPath while leaving the source
// in place. Importers use it when the source directory is a portable evidence
// pack that must remain intact after capture persistence.
func (s *Service) SaveCaptureCopy(scenarioName string, captureType CaptureType, sourceSession, srcPath string, width, height int, durationMs int64) (*Capture, error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return nil, fmt.Errorf("opening source file: %w", err)
	}
	captured, err := s.saveReader(scenarioName, captureType, sourceSession, filepath.Ext(srcPath), src, width, height, durationMs)
	closeErr := src.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return captured, fmt.Errorf("closing capture source: %w", closeErr)
	}
	return captured, nil
}

func (s *Service) saveReader(scenarioName string, captureType CaptureType, sourceSession, ext string, src io.Reader, width, height int, durationMs int64) (*Capture, error) {
	dir, err := s.capturesDir()
	if err != nil {
		return nil, fmt.Errorf("resolving captures directory: %w", err)
	}

	switch captureType {
	case CaptureScreenshot, CaptureRecording, CaptureJourney, CaptureWindowsEvidence:
	default:
		return nil, fmt.Errorf("unknown capture type")
	}
	id := uuid.New().String()
	filename := fmt.Sprintf("%s-%d-%s%s", captureType, time.Now().UnixMilli(), id, ext)
	destPath := filepath.Join(dir, filename)

	// Hash while copying so a long recording does not occupy its full size
	// in memory. Keep the original until the new metadata is durable.
	hash := sha256.New()
	size, err := storage.WriteReaderAtomic(destPath, io.TeeReader(src, hash), 0o600)
	if err != nil {
		return nil, fmt.Errorf("writing capture file: %w", err)
	}
	capturedAt := time.Now().UTC()
	capture := Capture{
		ID:            id,
		ScenarioName:  scenarioName,
		Type:          captureType,
		Filename:      filename,
		FileSizeBytes: size,
		Width:         width,
		Height:        height,
		DurationMs:    durationMs,
		Checksum:      "sha256:" + hex.EncodeToString(hash.Sum(nil)),
		SourceSession: sourceSession,
		CreatedAt:     capturedAt,
		CapturedAt:    capturedAt,
	}

	if err := s.store.Add(capture); err != nil {
		_ = os.Remove(destPath)
		return nil, fmt.Errorf("persisting capture metadata: %w", err)
	}

	return &capture, nil
}

// SaveEvidenceSummary verifies the retained source and saves a small
// allowlisted projection. Raw recordings, screenshots and journey payloads
// remain private and must never be labeled redacted by a matrix.
func (s *Service) SaveEvidenceSummary(scenario, session, id string, kind CaptureType) (*Capture, error) {
	if scenario == "" || session == "" || id == "" {
		return nil, fmt.Errorf("incomplete capture identity")
	}
	rows, err := s.store.List(scenario)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ID != id {
			continue
		}
		if row.Type != kind || row.ScenarioName != scenario || row.SourceSession != session ||
			row.VoidedAt != nil || row.SupersededBy != "" || row.FileSizeBytes <= 0 {
			return nil, fmt.Errorf("capture does not match the active session")
		}
		dir, err := s.capturesDir()
		if err != nil {
			return nil, err
		}
		path, err := capturePath(dir, row.Filename)
		if err != nil {
			return nil, err
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		hash := sha256.New()
		size, err := io.Copy(hash, file)
		closeErr := file.Close()
		if err != nil || closeErr != nil || size != row.FileSizeBytes || row.Checksum != "sha256:"+hex.EncodeToString(hash.Sum(nil)) {
			return nil, fmt.Errorf("retained capture failed checksum verification")
		}
		summary := struct {
			ID         string      `json:"capture_id"`
			Kind       CaptureType `json:"type"`
			Size       int64       `json:"size_bytes"`
			Checksum   string      `json:"checksum"`
			CapturedAt time.Time   `json:"captured_at"`
		}{id, kind, size, row.Checksum, row.CapturedAt}
		data, err := json.Marshal(summary)
		if err != nil {
			return nil, err
		}
		return s.saveReader(scenario, CaptureJourney, session, ".json", bytes.NewReader(data), 0, 0, 0)
	}
	return nil, fmt.Errorf("capture not found")
}

// DeleteCapture removes a single capture file and its metadata.
func (s *Service) DeleteCapture(scenarioName, captureID string) error {
	caps, err := s.store.List(scenarioName)
	if err != nil {
		return err
	}
	for _, c := range caps {
		if c.ID == captureID {
			dir, err := s.capturesDir()
			if err != nil {
				return err
			}
			path, err := capturePath(dir, c.Filename)
			if err != nil {
				return err
			}
			if err := s.store.Delete(scenarioName, captureID); err != nil {
				return err
			}
			return s.removeUnreferenced(c.Filename, path)
		}
	}
	return fmt.Errorf("capture %q not found", captureID)
}

func (s *Service) VoidCapture(scenarioName, captureID, reason, supersededBy string) error {
	voider, ok := s.store.(Voider)
	if !ok {
		return fmt.Errorf("capture store does not support voiding")
	}
	return voider.Void(scenarioName, captureID, reason, supersededBy)
}

func (s *Service) removeUnreferenced(name, path string) error {
	if refs, ok := s.store.(FilenameReferences); ok {
		n, err := refs.FilenameReferences(name)
		if err != nil || n > 0 {
			return err
		}
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// CleanAll removes all captures for a scenario.
func (s *Service) CleanAll(scenarioName string) error {
	deleted, err := s.store.DeleteAll(scenarioName)
	if err != nil {
		return err
	}
	dir, err := s.capturesDir()
	if err != nil {
		return nil // metadata already cleaned, file cleanup is best-effort
	}
	for _, c := range deleted {
		if path, err := capturePath(dir, c.Filename); err == nil {
			_ = s.removeUnreferenced(c.Filename, path)
		}
	}
	return nil
}

// OrphanFiles reports regular capture files with no durable metadata owner.
func (s *Service) OrphanFiles() ([]string, error) {
	dir, err := s.capturesDir()
	if err != nil {
		return nil, err
	}
	if store, ok := s.store.(interface {
		OrphanFiles(string) ([]string, error)
	}); ok {
		return store.OrphanFiles(dir)
	}
	return nil, fmt.Errorf("capture store does not support orphan detection")
}

// CaptureFilePath resolves the absolute path for serving a capture file.
func (s *Service) CaptureFilePath(scenarioName, captureID string) (string, error) {
	caps, err := s.store.List(scenarioName)
	if err != nil {
		return "", err
	}
	for _, c := range caps {
		if c.ID == captureID && c.VoidedAt == nil {
			dir, err := s.capturesDir()
			if err != nil {
				return "", err
			}
			return capturePath(dir, c.Filename)
		}
	}
	return "", fmt.Errorf("capture %q not found", captureID)
}

// All producers write flat, regular files. Reject aliases before a read
// or cleanup so metadata cannot expose sibling evidence or the whole root.
func capturePath(dir, filename string) (string, error) {
	if !filepath.IsLocal(filename) || filename == "." || filepath.Base(filename) != filename || strings.ContainsAny(filename, "/\\:") {
		return "", fmt.Errorf("invalid capture filename")
	}
	path := filepath.Join(dir, filename)
	info, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err == nil && !info.Mode().IsRegular() {
		return "", fmt.Errorf("capture must be a regular file")
	}
	return path, nil
}
