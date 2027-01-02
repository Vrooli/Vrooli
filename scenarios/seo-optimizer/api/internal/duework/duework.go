// Package duework owns durable SEO work intent and a read-only projection for
// downstream portfolio and planner readers. It deliberately does not schedule
// or execute audits; the existing audit/recheck workflow remains authoritative
// for those operations and their receipts.
package duework

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const Contract = "seo.due-work"

var itemIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,119}$`)

//go:embed seed.json
var seedBytes []byte

var ErrConflict = errors.New("due-work revision conflict")

type PortfolioReference struct {
	LineID      string `json:"line_id"`
	MilestoneID string `json:"milestone_id"`
}

// Item contains only privacy-safe work metadata. due_at is an ISO date or UTC
// timestamp; due_meaning distinguishes a wanted-by date from a forecast.
type Item struct {
	ID             string              `json:"id"`
	Revision       uint64              `json:"revision"`
	Status         string              `json:"status"`
	SemanticType   string              `json:"semantic_type"`
	Summary        string              `json:"summary"`
	DueAt          string              `json:"due_at,omitempty"`
	DueMeaning     string              `json:"due_meaning,omitempty"`
	Timezone       string              `json:"timezone,omitempty"`
	DatePrecision  string              `json:"date_precision,omitempty"`
	PortfolioRef   *PortfolioReference `json:"portfolio_ref,omitempty"`
	OwnerRoute     string              `json:"owner_route"`
	SourceRevision string              `json:"source_revision,omitempty"`
	EvidenceURI    string              `json:"evidence_uri,omitempty"`
	UpdatedAt      string              `json:"updated_at"`
}

type Snapshot struct {
	SchemaVersion    int    `json:"schema_version"`
	Contract         string `json:"contract"`
	SourceID         string `json:"source_id"`
	SnapshotRevision uint64 `json:"snapshot_revision"`
	ObservedAt       string `json:"observed_at"`
	Completeness     string `json:"completeness"`
	Freshness        string `json:"freshness"`
	Items            []Item `json:"items"`
}

type event struct {
	Snapshot Snapshot `json:"snapshot"`
}

type Store struct {
	path string
	mu   sync.Mutex
}

func NewStore(dataDir string) *Store {
	return &Store{path: filepath.Join(dataDir, "due-work", "events.jsonl")}
}

// Read returns the latest complete or partial owner snapshot. Age is reported
// explicitly so a consumer can distinguish stale data from an empty source.
func (s *Store) Read(now time.Time, maxAge time.Duration) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lockFile()
	if err != nil {
		return Snapshot{}, err
	}
	defer unlock()
	snapshot, err := s.replay()
	if err != nil {
		return Snapshot{}, err
	}
	if snapshot.SnapshotRevision == 0 {
		return snapshot, nil
	}
	observed, err := time.Parse(time.RFC3339, snapshot.ObservedAt)
	if err != nil {
		return Snapshot{}, fmt.Errorf("invalid observed_at in due-work ledger: %w", err)
	}
	snapshot.Freshness = "fresh"
	if maxAge > 0 && now.Sub(observed) > maxAge {
		snapshot.Freshness = "stale"
	}
	return snapshot, nil
}

// Apply appends a new owner revision. A byte-equivalent item revision is an
// idempotent replay; a reused revision with different content is rejected.
func (s *Store) Apply(expectedSnapshot uint64, item Item, completeness string, now time.Time) (Snapshot, error) {
	if err := ValidateItem(item); err != nil {
		return Snapshot{}, err
	}
	if completeness != "complete" && completeness != "partial" {
		return Snapshot{}, errors.New("completeness must be complete or partial")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lockFile()
	if err != nil {
		return Snapshot{}, err
	}
	defer unlock()
	current, err := s.replay()
	if err != nil {
		return Snapshot{}, err
	}
	if expectedSnapshot != current.SnapshotRevision {
		return Snapshot{}, ErrConflict
	}
	if _, err := os.Stat(s.path); os.IsNotExist(err) {
		if err := s.append(current); err != nil {
			return Snapshot{}, err
		}
	}
	index := -1
	for i := range current.Items {
		if current.Items[i].ID == item.ID {
			index = i
			break
		}
	}
	if index < 0 {
		if item.Revision != 1 {
			return Snapshot{}, ErrConflict
		}
	} else {
		previous := current.Items[index]
		if item.Revision == previous.Revision {
			left, _ := json.Marshal(item)
			right, _ := json.Marshal(previous)
			if bytes.Equal(left, right) {
				return current, nil
			}
			return Snapshot{}, ErrConflict
		}
		if item.Revision != previous.Revision+1 {
			return Snapshot{}, ErrConflict
		}
		if !allowedTransition(previous.Status, item.Status) {
			return Snapshot{}, fmt.Errorf("invalid due-work status transition %q to %q", previous.Status, item.Status)
		}
	}
	item.UpdatedAt = now.UTC().Format(time.RFC3339)
	if index < 0 {
		current.Items = append(current.Items, item)
	} else {
		current.Items[index] = item
	}
	sort.Slice(current.Items, func(i, j int) bool { return current.Items[i].ID < current.Items[j].ID })
	current.SchemaVersion = 1
	current.Contract = Contract
	current.SourceID = "seo-optimizer"
	current.SnapshotRevision++
	current.ObservedAt = now.UTC().Format(time.RFC3339)
	current.Completeness = completeness
	current.Freshness = "fresh"
	if err := s.append(current); err != nil {
		return Snapshot{}, err
	}
	return current, nil
}

func allowedTransition(from, to string) bool {
	switch from {
	case "proposed":
		return to == "proposed" || to == "accepted" || to == "blocked" || to == "withdrawn"
	case "accepted":
		return to == "accepted" || to == "blocked" || to == "executed" || to == "withdrawn"
	case "blocked":
		return to == "blocked" || to == "accepted" || to == "withdrawn"
	case "executed":
		return to == "executed" || to == "verified" || to == "blocked"
	case "verified", "withdrawn":
		return to == from
	default:
		return false
	}
}

func ValidateItem(item Item) error {
	if !itemIDPattern.MatchString(item.ID) || item.Revision == 0 || strings.TrimSpace(item.Summary) == "" {
		return errors.New("id, positive revision, and summary are required")
	}
	switch item.Status {
	case "proposed", "accepted", "blocked", "executed", "verified", "withdrawn":
	default:
		return fmt.Errorf("unsupported due-work status %q", item.Status)
	}
	switch item.SemanticType {
	case "work_intent", "verification":
	default:
		return fmt.Errorf("unsupported semantic_type %q", item.SemanticType)
	}
	if strings.TrimSpace(item.OwnerRoute) == "" {
		return errors.New("owner_route is required")
	}
	if item.DueAt != "" {
		if item.DueMeaning != "wanted_by" && item.DueMeaning != "forecast" {
			return errors.New("due_meaning must be wanted_by or forecast when due_at is set")
		}
		if item.DatePrecision != "date" && item.DatePrecision != "instant" {
			return errors.New("date_precision must be date or instant when due_at is set")
		}
		if item.DatePrecision == "date" {
			if _, err := time.Parse("2006-01-02", item.DueAt); err != nil {
				return errors.New("date due_at must use YYYY-MM-DD")
			}
			if item.Timezone == "" || item.Timezone != strings.TrimSpace(item.Timezone) || item.Timezone == "Local" {
				return errors.New("date due_at requires a named IANA timezone")
			}
			if _, err := time.LoadLocation(item.Timezone); err != nil {
				return errors.New("date due_at requires a valid IANA timezone")
			}
		} else if _, err := time.Parse(time.RFC3339, item.DueAt); err != nil {
			return errors.New("instant due_at must be RFC3339")
		}
	}
	return nil
}

func (s *Store) replay() (Snapshot, error) {
	file, err := os.Open(s.path)
	if os.IsNotExist(err) {
		var seeded Snapshot
		if err := json.Unmarshal(seedBytes, &seeded); err != nil {
			return Snapshot{}, fmt.Errorf("decode due-work seed: %w", err)
		}
		return seeded, nil
	}
	if err != nil {
		return Snapshot{}, err
	}
	defer file.Close()
	var latest Snapshot
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 2*1024*1024)
	for scanner.Scan() {
		var row event
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return Snapshot{}, fmt.Errorf("read due-work event: %w", err)
		}
		if row.Snapshot.SchemaVersion != 1 || row.Snapshot.Contract != Contract || row.Snapshot.SourceID != "seo-optimizer" {
			return Snapshot{}, errors.New("unsupported due-work event envelope")
		}
		if row.Snapshot.SnapshotRevision < latest.SnapshotRevision {
			continue
		}
		if row.Snapshot.SnapshotRevision == latest.SnapshotRevision && latest.SnapshotRevision != 0 {
			old, _ := json.Marshal(latest)
			fresh, _ := json.Marshal(row.Snapshot)
			if !bytes.Equal(old, fresh) {
				return Snapshot{}, ErrConflict
			}
			continue
		}
		if row.Snapshot.SnapshotRevision != latest.SnapshotRevision+1 {
			return Snapshot{}, errors.New("due-work snapshot revision gap")
		}
		latest = row.Snapshot
	}
	if err := scanner.Err(); err != nil {
		return Snapshot{}, err
	}
	if latest.Items == nil {
		latest.Items = []Item{}
	}
	return latest, nil
}

func (s *Store) append(snapshot Snapshot) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := json.NewEncoder(file).Encode(event{Snapshot: snapshot}); err != nil {
		return err
	}
	return file.Sync()
}

func (s *Store) lockFile() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN); _ = file.Close() }, nil
}
