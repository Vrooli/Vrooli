package browsertargets

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	platform "github.com/vrooli/platform-go"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

const (
	checkpointCountLimit = 32
	checkpointBytesLimit = 8 << 20
	checkpointFrameLimit = 512 << 10

	checkpointAvailable   = "available"
	checkpointUnavailable = "unavailable"
	checkpointWithheld    = "withheld"
)

// HistoryCheckpoint is the owner-facing projection of a retained agent step.
type HistoryCheckpoint struct {
	ID           uuid.UUID `json:"id"`
	AgentRunID   uuid.UUID `json:"agent_run_id"`
	ControlID    string    `json:"control_id"`
	Action       string    `json:"action"`
	CapturedAt   time.Time `json:"captured_at"`
	Availability string    `json:"availability"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
}

type historyEntry struct {
	HistoryCheckpoint
	Bytes int `json:"bytes,omitempty"`
}

type historyRepository struct {
	root    string
	profile func(string) *profiles.FileRepository
}

func (r historyRepository) directory(owner string, id uuid.UUID) string {
	return filepath.Join(r.root, owner, "history", id.String())
}

func historyImagePath(directory string, checkpointID uuid.UUID) string {
	return filepath.Join(directory, checkpointID.String()+".jpeg.protected")
}

func historyImageBinding(owner string, id, checkpointID uuid.UUID) string {
	return "bas-browser-history/v1/" + owner + "/" + id.String() + "/" + checkpointID.String()
}

func (r historyRepository) readIndex(directory string) ([]historyEntry, error) {
	files := profiles.OSFileSystem{}
	data, err := files.ReadFile(filepath.Join(directory, "index.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []historyEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	if len(entries) > checkpointCountLimit {
		return nil, errors.New("browser history index exceeds retention")
	}
	for _, entry := range entries {
		if entry.ID == uuid.Nil || entry.Bytes < 0 || entry.Bytes > checkpointFrameLimit*2 {
			return nil, errors.New("browser history index is invalid")
		}
	}
	return entries, nil
}

func (r historyRepository) save(ctx context.Context, owner string, id uuid.UUID, entry HistoryCheckpoint, image []byte) error {
	if entry.ID == uuid.Nil || len(image) > checkpointFrameLimit {
		return ErrInvalid
	}
	files := profiles.OSFileSystem{}
	directory := r.directory(owner, id)
	if err := files.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	unlock, err := platform.AcquireFileLockContext(ctx, filepath.Join(directory, "history.lock"))
	if err != nil {
		return err
	}
	defer unlock()

	entries, err := r.readIndex(directory)
	if err != nil {
		return err
	}
	// Complete cleanup after an interrupted publication before admitting more
	// data. Images are reachable only through the committed index.
	if err := removeHistoryOrphans(directory, entries); err != nil {
		return err
	}

	var sealed []byte
	if len(image) != 0 {
		sealed, err = r.profile(owner).ProtectCompanion(historyImageBinding(owner, id, entry.ID), image)
		if err != nil {
			// Still surface the action if its image could not be protected.
			entry.Availability, entry.Width, entry.Height = checkpointUnavailable, 0, 0
		}
	}
	retainedBytes := len(sealed)
	for _, previous := range entries {
		retainedBytes += previous.Bytes
	}
	first := 0
	for first < len(entries) && (len(entries)-first >= checkpointCountLimit || retainedBytes > checkpointBytesLimit) {
		retainedBytes -= entries[first].Bytes
		first++
	}
	entries = append(entries[first:], historyEntry{HistoryCheckpoint: entry, Bytes: len(sealed)})
	index, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if len(sealed) > 0 {
		if err := files.WriteFileAtomic(historyImagePath(directory, entry.ID), sealed, 0o600); err != nil {
			return err
		}
	}
	if err := files.WriteFileAtomic(filepath.Join(directory, "index.json"), index, 0o600); err != nil {
		return err
	}
	return removeHistoryOrphans(directory, entries)
}

func removeHistoryOrphans(directory string, entries []historyEntry) error {
	files := profiles.OSFileSystem{}
	children, err := files.ReadDir(directory)
	if err != nil {
		return err
	}
	retained := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.Bytes > 0 {
			retained[filepath.Base(historyImagePath(directory, entry.ID))] = true
		}
	}
	for _, child := range children {
		name := child.Name()
		if filepath.Ext(name) != ".protected" || retained[name] {
			continue
		}
		if err := files.Remove(filepath.Join(directory, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Service) authorizeHistory(owner string, id uuid.UUID) error {
	profile, err := s.repository(owner).Get(profiles.ProfileID(id.String()))
	if err != nil {
		return err
	}
	if profile == nil {
		return ErrNotFound
	}
	return nil
}

func (s *Service) History(owner string, id uuid.UUID) ([]HistoryCheckpoint, error) {
	if err := s.authorizeHistory(owner, id); err != nil {
		return nil, err
	}
	entries, err := s.history.readIndex(s.history.directory(owner, id))
	if err != nil {
		return nil, err
	}
	result := make([]HistoryCheckpoint, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry.HistoryCheckpoint)
	}
	return result, nil
}

func (s *Service) HistoryImage(owner string, id, checkpointID uuid.UUID) ([]byte, error) {
	if err := s.authorizeHistory(owner, id); err != nil {
		return nil, err
	}
	directory := s.history.directory(owner, id)
	entries, err := s.history.readIndex(directory)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.ID != checkpointID || entry.Availability != checkpointAvailable || entry.Bytes == 0 {
			continue
		}
		files := profiles.OSFileSystem{}
		sealed, err := files.ReadFile(historyImagePath(directory, checkpointID))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		return s.history.profile(owner).OpenCompanion(historyImageBinding(owner, id, checkpointID), sealed)
	}
	return nil, ErrNotFound
}
