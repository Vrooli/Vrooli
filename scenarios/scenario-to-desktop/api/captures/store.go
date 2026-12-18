package captures

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
)

// Store persists capture metadata.
type Store interface {
	List(scenarioName string) ([]Capture, error)
	Add(capture Capture) error
	Delete(scenarioName, captureID string) error
	DeleteAll(scenarioName string) ([]Capture, error)
	Summary(scenarioName string) (CapturesSummary, error)
}

// FilenameReferences is implemented by stores that can answer whether a
// content object is still referenced by metadata. It keeps deduplicated files
// alive until their final metadata record is removed.
type FilenameReferences interface {
	FilenameReferences(filename string) (int, error)
}

type PipelineAnnotator interface {
	UpdatePipelineID(scenarioName, captureID, pipelineID string) error
}

type Voider interface {
	Void(scenarioName, captureID, reason, supersededBy string) error
}

// FileStore is a JSON-file-backed Store implementation.
type FileStore struct {
	mu       sync.RWMutex
	metaPath string
	data     map[string][]Capture // keyed by scenario name
}

// NewFileStore creates a FileStore at the given metadata path, loading existing data.
func NewFileStore(metaPath string) (*FileStore, error) {
	fs := &FileStore{
		metaPath: metaPath,
		data:     make(map[string][]Capture),
	}
	if err := fs.load(); err != nil {
		return nil, err
	}
	return fs, nil
}

func (s *FileStore) load() error {
	raw, err := os.ReadFile(s.metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("reading captures metadata: %w", err)
	}
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, &s.data)
}

// commit requires the write lock. New metadata becomes visible to readers
// only after the ledger is durable. Keep the old view on failed writes.
func (s *FileStore) commit(scenario string, captures []Capture) error {
	next := maps.Clone(s.data)
	if len(captures) == 0 {
		delete(next, scenario)
	} else {
		next[scenario] = captures
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return fmt.Errorf("marshaling captures metadata: %w", err)
	}
	if err := storage.WriteFileAtomic(s.metaPath, raw, 0o600); err != nil {
		return err
	}
	s.data = next
	return nil
}

func (s *FileStore) List(scenarioName string) ([]Capture, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	caps := s.data[scenarioName]
	if caps == nil {
		return []Capture{}, nil
	}
	out := make([]Capture, len(caps))
	copy(out, caps)
	return out, nil
}

func (s *FileStore) Add(c Capture) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commit(c.ScenarioName, append(s.data[c.ScenarioName], c))
}

func (s *FileStore) update(scenario, id string, change func(*Capture)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	caps := slices.Clone(s.data[scenario])
	for i := range caps {
		if caps[i].ID == id {
			if change == nil {
				caps = slices.Delete(caps, i, i+1)
			} else {
				change(&caps[i])
			}
			return s.commit(scenario, caps)
		}
	}
	return fmt.Errorf("capture %q not found for scenario %q", id, scenario)
}

func (s *FileStore) UpdatePipelineID(scenario, id, pipelineID string) error {
	return s.update(scenario, id, func(c *Capture) { c.PipelineID = pipelineID })
}

func (s *FileStore) Void(scenario, id, reason, supersededBy string) error {
	return s.update(scenario, id, func(c *Capture) {
		now := time.Now().UTC()
		c.VoidReason = reason
		c.VoidedAt = &now
		c.SupersededBy = supersededBy
	})
}

func (s *FileStore) Delete(scenario, id string) error {
	return s.update(scenario, id, nil)
}

func (s *FileStore) DeleteAll(scenario string) ([]Capture, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted := s.data[scenario]
	if len(deleted) == 0 {
		return []Capture{}, nil
	}
	if err := s.commit(scenario, nil); err != nil {
		return nil, err
	}
	return deleted, nil
}

func (s *FileStore) Summary(scenarioName string) (CapturesSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	caps := s.data[scenarioName]
	var total int64
	for _, c := range caps {
		total += c.FileSizeBytes
	}
	return CapturesSummary{
		Count:      len(caps),
		TotalBytes: total,
	}, nil
}

func (s *FileStore) FilenameReferences(filename string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	count := 0
	for _, captures := range s.data {
		for _, capture := range captures {
			if capture.Filename == filename {
				count++
			}
		}
	}
	return count, nil
}

// OrphanFiles returns regular files in the capture directory that are not
// referenced by any durable metadata record.
func (s *FileStore) OrphanFiles(filesDir string) ([]string, error) {
	entries, err := os.ReadDir(filesDir)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	referenced := make(map[string]bool)
	for _, captures := range s.data {
		for _, capture := range captures {
			referenced[capture.Filename] = true
		}
	}
	orphans := make([]string, 0)
	for _, entry := range entries {
		if entry.Type().IsRegular() && !referenced[entry.Name()] {
			orphans = append(orphans, entry.Name())
		}
	}
	return orphans, nil
}
