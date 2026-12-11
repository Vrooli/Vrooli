// Package datasetbuild turns operator data into an immutable, rights-pinned
// dataset manifest with deterministic splits and explicit scrub facts.
//
// It is intentionally conservative. A training split is refused unless the
// operator attests that PII and secrets were handled, duplicates were removed,
// and the license was reviewed. The builder can reject contaminated rows or
// redact the detected spans; it never silently trains on them.
package datasetbuild

import (
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

// SpecSchema is the dataset-build specification version.
const SpecSchema = "model-variant-dataset-spec/v1"

// Spec is one operator-authored dataset build request.
type Spec struct {
	Schema    string                 `json:"schema"`
	ID        string                 `json:"id"`
	Revision  string                 `json:"revision"`
	Source    string                 `json:"source"`
	License   string                 `json:"license"`
	Rights    modelvariant.RightsPin `json:"rights"`
	OutputDir string                 `json:"output_dir"`
	Sources   []Source               `json:"sources"`
	Split     SplitSpec              `json:"split"`
	Scrub     ScrubSpec              `json:"scrub"`
	// PinFields names row fields whose string values are local files that must
	// be pinned into the split. This is how an image/audio dataset binds the
	// media it references, not only its JSONL manifest.
	PinFields  []string                `json:"pin_fields,omitempty"`
	Seed       int64                   `json:"seed,omitempty"`
	Provenance modelvariant.Provenance `json:"provenance"`
	Notes      []string                `json:"notes,omitempty"`
}

// Source is one input file or directory.
type Source struct {
	Path    string   `json:"path"`
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
	Format  string   `json:"format,omitempty"` // jsonl (default) or json
	// GroupFields are no-leakage identities when GroupMode is overlap.
	GroupFields []string `json:"group_fields,omitempty"`
	// GroupMode is composite (default) or overlap. Overlap coalesces rows when
	// any declared field matches; use it for audio speaker and environment IDs.
	GroupMode string `json:"group_mode,omitempty"`
}

// SplitSpec controls deterministic group assignment.
type SplitSpec struct {
	// Strategy is "group_hash" (default) or "row_hash". Group hashing keeps all
	// rows with one source grouping identity in a single split.
	Strategy string             `json:"strategy,omitempty"`
	Ratios   map[string]float64 `json:"ratios"`
	Salt     string             `json:"salt,omitempty"`
	// Field is an explicit split column. When set, every row must carry one of
	// train/dev/heldout in that field and the hash assignment is skipped. Use it
	// for pre-partitioned media datasets. The builder rejects explicit splits
	// that separate rows sharing a declared group identity.
	Field string `json:"field,omitempty"`
}

// ScrubSpec controls contamination handling.
type ScrubSpec struct {
	// Mode is "reject" (default) or "redact". A report-only mode belongs to the
	// separate scan command, not to a training build.
	Mode            string   `json:"mode,omitempty"`
	Replacement     string   `json:"replacement,omitempty"`
	AllowKinds      []string `json:"allow_kinds,omitempty"`
	LicenseReviewed bool     `json:"license_reviewed"`
	Reviewer        string   `json:"reviewer,omitempty"`
}

// Report is the durable build receipt.
type Report struct {
	Schema         string                 `json:"schema"`
	DatasetID      string                 `json:"dataset_id"`
	Revision       string                 `json:"revision"`
	ManifestPath   string                 `json:"manifest_path"`
	ManifestSHA256 string                 `json:"manifest_sha256"`
	InputFiles     []string               `json:"input_files"`
	RowsRead       int                    `json:"rows_read"`
	RowsWritten    int                    `json:"rows_written"`
	Duplicates     int                    `json:"duplicates_removed"`
	Redactions     map[string]int         `json:"redactions,omitempty"`
	RejectedKinds  map[string]int         `json:"rejected_kinds,omitempty"`
	Splits         map[string]SplitReport `json:"splits"`
	GroupCount     int                    `json:"group_count"`
	PinnedFiles    int                    `json:"pinned_files,omitempty"`
	Rebalanced     []string               `json:"rebalanced,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`
}

// SplitReport describes one written split.
type SplitReport struct {
	Rows   int    `json:"rows"`
	Groups int    `json:"groups"`
	File   string `json:"file"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}
