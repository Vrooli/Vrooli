// Package variantcatalog is the durable index of promoted model variants and
// the current variant per serving role.
//
// It records what was promoted, why, its exact artifact and evaluation, and what
// it replaced. It deliberately does not edit a serving resource's policy: a
// promotion produces a receipt and a serving projection that the serving owner
// applies through its own review path.
package variantcatalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

const Schema = "model-variant-catalog/v1"

var (
	idPattern     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Variant is one promoted candidate.
type Variant struct {
	Schema         string                        `json:"schema"`
	ID             string                        `json:"id"`
	JobID          string                        `json:"job_id"`
	PlanSHA256     string                        `json:"plan_sha256"`
	ExperimentID   string                        `json:"experiment_id"`
	ArmID          string                        `json:"arm_id"`
	Role           string                        `json:"role"`
	Recipe         string                        `json:"recipe"`
	ArtifactKind   string                        `json:"artifact_kind,omitempty"`
	Artifact       modelvariant.ArtifactPin      `json:"artifact"`
	Evaluation     modelvariant.EvaluationResult `json:"evaluation"`
	RuntimeTargets []modelvariant.RuntimePin     `json:"runtime_targets"`
	PromotedAt     time.Time                     `json:"promoted_at"`
	Previous       string                        `json:"previous,omitempty"`
	State          string                        `json:"state"`
	ReceiptRef     string                        `json:"receipt_ref,omitempty"`
	ReceiptSHA256  string                        `json:"receipt_sha256,omitempty"`
}

// Rollback is one durable rollback event.
type Rollback struct {
	At         time.Time `json:"at"`
	Role       string    `json:"role"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Reason     string    `json:"reason"`
	ReceiptRef string    `json:"receipt_ref,omitempty"`
	ReceiptSHA string    `json:"receipt_sha256,omitempty"`
}

// Index is the catalog state.
type Index struct {
	Schema    string             `json:"schema"`
	Variants  map[string]Variant `json:"variants"`
	Roles     map[string]string  `json:"roles"`
	Rollbacks []Rollback         `json:"rollbacks,omitempty"`
	UpdatedAt time.Time          `json:"updated_at"`
}

// Store is a portable filesystem catalog.
type Store struct {
	Path string
	Now  func() time.Time
}

// NewStore returns a catalog rooted at path (the index file).
func NewStore(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return nil, errors.New("variant catalog path must be absolute")
	}
	return &Store{Path: filepath.Clean(path), Now: time.Now}, nil
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Load reads the index, returning an empty one when the file does not exist.
func (s *Store) Load() (Index, error) {
	body, err := os.ReadFile(s.Path)
	if os.IsNotExist(err) {
		return Index{Schema: Schema, Variants: map[string]Variant{}, Roles: map[string]string{}}, nil
	}
	if err != nil {
		return Index{}, fmt.Errorf("read variant catalog: %w", err)
	}
	var index Index
	if err := json.Unmarshal(body, &index); err != nil {
		return Index{}, fmt.Errorf("decode variant catalog: %w", err)
	}
	if index.Schema == "" {
		index.Schema = Schema
	}
	if index.Variants == nil {
		index.Variants = map[string]Variant{}
	}
	if index.Roles == nil {
		index.Roles = map[string]string{}
	}
	if index.Schema != Schema {
		return Index{}, fmt.Errorf("variant catalog schema must be %q", Schema)
	}
	return index, nil
}

// Promote records a qualified variant and makes it current for its role.
func (s *Store) Promote(variant Variant) (Index, error) {
	if err := ValidateVariant(variant); err != nil {
		return Index{}, err
	}
	index, err := s.Load()
	if err != nil {
		return Index{}, err
	}
	if _, exists := index.Variants[variant.ID]; exists {
		return Index{}, fmt.Errorf("variant %q already exists", variant.ID)
	}
	now := s.now()
	variant.Schema = Schema
	variant.State = "promoted"
	variant.PromotedAt = now
	variant.Previous = index.Roles[variant.Role]
	receipt, err := s.writeReceipt(variant)
	if err != nil {
		return Index{}, err
	}
	variant.ReceiptRef = receipt.Ref
	variant.ReceiptSHA256 = receipt.SHA256
	index.Variants[variant.ID] = variant
	index.Roles[variant.Role] = variant.ID
	if previous, ok := index.Variants[variant.Previous]; ok {
		previous.State = "superseded"
		index.Variants[previous.ID] = previous
	}
	index.UpdatedAt = now
	if err := s.writeIndex(index); err != nil {
		return Index{}, err
	}
	return index, nil
}

// Rollback restores the variant the current one replaced.
func (s *Store) Rollback(role, reason string) (Index, error) {
	role = strings.TrimSpace(role)
	if role == "" {
		return Index{}, errors.New("rollback role is required")
	}
	if strings.TrimSpace(reason) == "" {
		return Index{}, errors.New("rollback reason is required")
	}
	index, err := s.Load()
	if err != nil {
		return Index{}, err
	}
	currentID := index.Roles[role]
	if currentID == "" {
		return Index{}, fmt.Errorf("role %q has no current variant", role)
	}
	current, ok := index.Variants[currentID]
	if !ok {
		return Index{}, fmt.Errorf("catalog is missing current variant %q", currentID)
	}
	if current.Previous == "" {
		return Index{}, fmt.Errorf("variant %q has no previous variant to restore", currentID)
	}
	previous, ok := index.Variants[current.Previous]
	if !ok {
		return Index{}, fmt.Errorf("catalog is missing previous variant %q", current.Previous)
	}
	now := s.now()
	current.State = "rolled_back"
	index.Variants[current.ID] = current
	previous.State = "promoted"
	index.Variants[previous.ID] = previous
	index.Roles[role] = previous.ID
	rollback := Rollback{At: now, Role: role, From: current.ID, To: previous.ID, Reason: reason}
	receipt, err := s.writeReceipt(map[string]any{"schema": "model-variant-rollback/v1", "rollback": rollback})
	if err != nil {
		return Index{}, err
	}
	rollback.ReceiptRef = receipt.Ref
	rollback.ReceiptSHA = receipt.SHA256
	index.Rollbacks = append(index.Rollbacks, rollback)
	index.UpdatedAt = now
	if err := s.writeIndex(index); err != nil {
		return Index{}, err
	}
	return index, nil
}

// Current returns the current variant for a role.
func (s *Store) Current(role string) (Variant, bool, error) {
	index, err := s.Load()
	if err != nil {
		return Variant{}, false, err
	}
	id := index.Roles[strings.TrimSpace(role)]
	if id == "" {
		return Variant{}, false, nil
	}
	variant, ok := index.Variants[id]
	return variant, ok, nil
}

// List returns variants in promotion order.
func (s *Store) List() ([]Variant, error) {
	index, err := s.Load()
	if err != nil {
		return nil, err
	}
	out := make([]Variant, 0, len(index.Variants))
	for _, variant := range index.Variants {
		out = append(out, variant)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PromotedAt.Equal(out[j].PromotedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].PromotedAt.Before(out[j].PromotedAt)
	})
	return out, nil
}

// ValidateVariant checks a promotion record.
func ValidateVariant(variant Variant) error {
	if !idPattern.MatchString(variant.ID) {
		return errors.New("variant id is invalid")
	}
	if strings.TrimSpace(variant.JobID) == "" || strings.TrimSpace(variant.Role) == "" || strings.TrimSpace(variant.Recipe) == "" {
		return errors.New("variant needs a job id, role, and recipe")
	}
	switch strings.ToLower(strings.TrimSpace(variant.ArtifactKind)) {
	case "", "model", "adapter":
	default:
		return fmt.Errorf("variant artifact kind %q must be model or adapter", variant.ArtifactKind)
	}
	if !digestPattern.MatchString(variant.PlanSHA256) {
		return errors.New("variant plan digest must be 64 lowercase hex characters")
	}
	if err := modelvariant.ValidateArtifactPin(variant.Artifact); err != nil {
		return fmt.Errorf("variant artifact: %w", err)
	}
	if err := modelvariant.ValidateEvaluation(variant.Evaluation); err != nil {
		return fmt.Errorf("variant evaluation: %w", err)
	}
	if variant.Evaluation.JobID != variant.JobID {
		return errors.New("variant evaluation belongs to a different job")
	}
	if len(variant.RuntimeTargets) == 0 {
		return errors.New("variant needs at least one runtime target")
	}
	return nil
}

type receiptRef struct {
	Ref    string
	SHA256 string
}

func (s *Store) writeReceipt(value any) (receiptRef, error) {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return receiptRef{}, err
	}
	body = append(body, '\n')
	dir := filepath.Join(filepath.Dir(s.Path), "receipts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return receiptRef{}, err
	}
	sum := sha256.Sum256(body)
	name := hex.EncodeToString(sum[:])[:24] + ".json"
	path := filepath.Join(dir, name)
	if err := writeAtomic(path, body); err != nil {
		return receiptRef{}, err
	}
	return receiptRef{Ref: path, SHA256: hex.EncodeToString(sum[:])}, nil
}

func (s *Store) writeIndex(index Index) error {
	body, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	return writeAtomic(s.Path, body)
}

func writeAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".variantcatalog-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}
