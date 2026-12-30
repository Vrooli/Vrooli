package appdata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"

	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
)

var ErrRemovalChanged = errors.New("the files changed during removal. The changed files were kept")

// Removal identifies exactly what a person agreed to discard. The records
// contain opaque hashes. They cannot supply paths to a recovery operation.
type Removal struct {
	Places   map[string]string `json:"places,omitempty"`
	Copies   map[string]string `json:"copies,omitempty"`
	Releases map[string]string `json:"releases,omitempty"`
}

func validDigest(text string) bool {
	_, err := hex.DecodeString(text)
	return len(text) == sha256.Size*2 && err == nil
}

func (r *Removal) valid(release string) bool {
	for key, value := range r.Places {
		if !validDigest(key) || !validDigest(value) {
			return false
		}
	}
	for id, value := range r.Copies {
		if !validCopyID(id) || !validDigest(value) {
			return false
		}
	}
	for id, value := range r.Releases {
		if !repocontract.IsAppRelease(id) || !validDigest(value) {
			return false
		}
	}
	return r.Releases[release] != ""
}

func (r *Removal) Same(other *Removal) bool {
	return r != nil && other != nil && maps.Equal(r.Releases, other.Releases) &&
		maps.Equal(r.Places, other.Places) && maps.Equal(r.Copies, other.Copies)
}

// An interrupted cleanup may have finished some targets already. Missing
// targets are harmless. A new or changed target needs a fresh decision.
func covers(reviewed, remaining map[string]string) bool {
	for id, value := range remaining {
		if reviewed[id] != value {
			return false
		}
	}
	return true
}

func (s Store) settleDeletion(ctx context.Context, reviewed *Removal) error {
	if reviewed == nil { // Earlier terminal installers did not journal a review.
		return s.Delete()
	}
	current, err := s.ReviewRemoval(ctx, true, "")
	if err != nil {
		return err
	}
	if covers(reviewed.Places, current.Places) && covers(reviewed.Copies, current.Copies) {
		return s.Delete()
	}
	// A later pruning pass cannot assume the normal lifetime of a copy
	// after the reviewed data has changed.
	copies, err := s.records()
	if err != nil {
		return err
	}
	for _, kept := range copies {
		if !kept.Mine() {
			kept.Why, kept.Nothing = WhyCutOff, false
			if err := s.record(kept); err != nil {
				return err
			}
		}
	}
	return ErrRemovalChanged
}

// ReviewRemoval reads just the selected copy, or everything that would be
// removed with the app's data. A removal that keeps the data must still work
// if the disk holding that data is disconnected.
func (s Store) ReviewRemoval(ctx context.Context, all bool, id string) (*Removal, error) {
	r := &Removal{}
	if s.desktop {
		if _, owned, err := s.Ownership(); err != nil {
			return nil, err
		} else if !owned {
			return nil, ownerError(OwnerUnknown)
		}
	}
	if !all && id == "" {
		return r, nil
	}
	if all {
		dirs, err := s.stored()
		if err != nil {
			return nil, err
		}
		r.Places = make(map[string]string)
		for _, dir := range dirs {
			key, value, err := s.reviewPlace(ctx, dir)
			if err != nil {
				return nil, err
			}
			if value != "" {
				r.Places[key] = value
			}
		}
	}
	copies, err := s.records()
	if err != nil {
		return nil, err
	}
	r.Copies = make(map[string]string)
	for _, kept := range copies {
		if !all && kept.ID() != id {
			continue
		}
		digest, err := s.reviewCopy(ctx, kept)
		if err != nil {
			return nil, err
		}
		r.Copies[kept.ID()] = digest
	}
	if id != "" && r.Copies[id] == "" {
		return nil, errRecord
	}
	return r, nil
}

func (s Store) reviewPlace(ctx context.Context, dir string) (string, string, error) {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return "", "", nil
	} else if err != nil {
		return "", "", err
	}
	real, err := s.real(dir)
	if err != nil {
		return "", "", err
	}
	digest, err := storage.TreeDigest(ctx, real)
	if err != nil {
		return "", "", err
	}
	key := sha256.Sum256([]byte(dir))
	value := sha256.Sum256([]byte(fmt.Sprintf("%q %x", real, digest)))
	return hex.EncodeToString(key[:]), hex.EncodeToString(value[:]), nil
}

func (s Store) reviewCopy(ctx context.Context, kept Copy) (string, error) {
	h := sha256.New()
	if err := json.NewEncoder(h).Encode(kept); err != nil {
		return "", err
	}
	paths := []string{s.path(kept.ID())}
	paths = append(paths, slices.Sorted(maps.Values(kept.Elsewhere))...)
	for _, dir := range paths {
		digest, err := storage.TreeDigest(ctx, dir)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%q %x\n", dir, digest)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
