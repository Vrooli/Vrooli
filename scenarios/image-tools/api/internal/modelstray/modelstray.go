// Package modelstray finds model bytes that exist outside image-tools' receipts
// and brings them under management.
//
// Containment (internal/modelenv) stops new bytes from escaping. This package
// handles the ones that already did, and the ones that appear inside the managed
// root without a receipt. It scans the default cache locations of every library
// in the pin table, looks for files a catalog entry refers to, and for entries in
// the managed root with no install receipt. Each finding carries the bytes and
// one action: adopt (move into managed storage and record a receipt), reclaim
// (delete a copy that is already managed, or untracked bytes old enough that no
// install can still own them) or report only (software image-tools does not own,
// for example Ollama, ComfyUI or another scenario's Hugging Face models). Nothing
// is deleted or moved by a scan.
package modelstray

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"image-tools/internal/fetch"
	"image-tools/internal/modelenv"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// Finding kinds.
const (
	KindDefaultCache      = "default_cache"
	KindManagedUntracked  = "managed_untracked"
	KindManagedCache      = "managed_cache"
	KindStaging           = "staging"
	KindExternalReference = "external_reference"
)

// Owners.
const (
	OwnerCatalog = "image_tools_catalog"
	OwnerOther   = "other_application"
	OwnerUnknown = "unknown"
	OwnerManaged = "managed"
)

// Actions.
const (
	ActionAdopt      = "adopt"
	ActionReclaim    = "reclaim"
	ActionReportOnly = "report_only"
	ActionNone       = "none"
)

const (
	defaultUntrackedGrace = 24 * time.Hour
	maxWalkFiles          = 200000
	maxNameMatchFiles     = 5000
)

// Entry is one catalog model or adapter as the scan needs to see it.
type Entry struct {
	Kind      string // "model" or "adapter"
	ID        string
	Source    fetch.Source
	Installed bool
	Path      string
}

// Config wires the scanner to the catalog and the receipts.
type Config struct {
	Root string
	Home string
	// Entries lists every catalog entry with its install state.
	Entries func(ctx context.Context) ([]Entry, error)
	// Adopt records a receipt for a catalog entry whose files already sit at its
	// managed location (kind "model" or "adapter").
	Adopt func(ctx context.Context, kind, id string) error
	// Disk governs copies when the source and managed cache are on different filesystems.
	Disk sharedcapacity.DiskJobAdmitter
	Now  func() time.Time
	// UntrackedGrace is how old an unknown entry in the managed root must be
	// before it may be reclaimed (default 24h): younger ones may be an install.
	UntrackedGrace time.Duration
	// Table defaults to the embedded pin table.
	Table *modelenv.Table
}

// Scanner scans, adopts and reclaims.
type Scanner struct{ cfg Config }

// New validates cfg.
func New(cfg Config) (*Scanner, error) {
	if !filepath.IsAbs(cfg.Root) {
		return nil, errors.New("modelstray: managed root must be an absolute path")
	}
	if cfg.Home == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("modelstray: resolve home directory: %w", err)
		}
		cfg.Home = home
	}
	if cfg.Entries == nil {
		return nil, errors.New("modelstray: a catalog entry source is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.UntrackedGrace <= 0 {
		cfg.UntrackedGrace = defaultUntrackedGrace
	}
	if cfg.Table == nil {
		t := modelenv.MustLoad()
		cfg.Table = &t
	}
	return &Scanner{cfg: cfg}, nil
}

// Finding is one set of bytes that needs a decision.
type Finding struct {
	ID          string    `json:"id"`
	Path        string    `json:"path"`
	Kind        string    `json:"kind"`
	Library     string    `json:"library,omitempty"`
	Owner       string    `json:"owner"`
	CatalogIDs  []string  `json:"catalog_ids,omitempty"`
	Bytes       int64     `json:"bytes"`
	Files       int       `json:"files"`
	ModTime     time.Time `json:"modified_at,omitempty"`
	Action      string    `json:"action"`
	Destination string    `json:"destination,omitempty"`
	Reason      string    `json:"reason"`
}

// ScannedPath records a location that was inspected, so an empty report is
// distinguishable from a scan that looked nowhere.
type ScannedPath struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Source string `json:"source"`
}

// Totals sums findings by action.
type Totals struct {
	StrayBytes       int64 `json:"stray_bytes"`
	AdoptableBytes   int64 `json:"adoptable_bytes"`
	ReclaimableBytes int64 `json:"reclaimable_bytes"`
	ReportOnlyBytes  int64 `json:"report_only_bytes"`
	ManagedCacheByte int64 `json:"managed_cache_bytes"`
}

// Report is a scan result.
type Report struct {
	ScannedAt time.Time     `json:"scanned_at"`
	Root      string        `json:"managed_root"`
	Scanned   []ScannedPath `json:"scanned"`
	Findings  []Finding     `json:"findings"`
	Totals    Totals        `json:"totals"`
}

// Receipt is the durable record of an adopt or reclaim.
type Receipt struct {
	At          time.Time `json:"at"`
	Action      string    `json:"action"`
	FindingID   string    `json:"finding_id"`
	Path        string    `json:"path"`
	Destination string    `json:"destination,omitempty"`
	Bytes       int64     `json:"bytes"`
	Files       int       `json:"files"`
	Library     string    `json:"library,omitempty"`
	Owner       string    `json:"owner"`
	CatalogIDs  []string  `json:"catalog_ids,omitempty"`
	Note        string    `json:"note,omitempty"`
}

// ReceiptsPath is the append-only log of adopt and reclaim actions.
func ReceiptsPath(root string) string {
	return filepath.Join(root, "receipts", "stray-actions.jsonl")
}

func findingID(p string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(p)))
	return hex.EncodeToString(sum[:])[:12]
}
