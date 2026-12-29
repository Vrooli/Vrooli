// Package heldcopy previews and recovers app data on another computer.
//
// It is for a computer that knows nothing of the folder yet. It reads the
// folder's own description and lists the repository through a throwaway,
// read-only connection. Only confirmation permits attaching the repository
// and restoring into a separate private folder. The engine owns all keys.
package heldcopy

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/sources"
)

// Bundle reads the description a backup folder carries.
type Bundle interface {
	ReadExisting(ctx context.Context, bundleRoot string) (destinations.ExistingBundle, error)
}

// Engine lists a repository read-only. It is all this package can do with one.
type Engine interface {
	RepoInventoryAt(ctx context.Context, repo, absolutePath string) ([]engine.Snapshot, error)
}

// ErrNotACopy refuses a folder that is no backup this program wrote.
type ErrNotACopy struct{ Why string }

func (e ErrNotACopy) Error() string { return "no backup in this folder: " + e.Why }

// ErrNoPassword means the key that opens the backup is not on this computer.
var ErrNoPassword = errors.New("the password of this backup is not on this computer")

// Copy is what a folder says about itself.
type Copy struct {
	DestinationID string
	Name          string
	Folder        string
	MadeAt        time.Time
	// Computer is what the computer that made it called itself.
	Computer     string
	RepositoryID string
}

// Item is the newest saved state of one thing an app registered.
type Item struct {
	Name, Kind, SnapshotID string
	At                     time.Time
	Bytes                  int64
	Files                  int64
}

// Owner is an app, with what the backup holds of it.
type Owner struct {
	Name  string
	Items []Item
}

// Holdings is everything a backup folder holds, by app.
type Holdings struct {
	Copy   Copy
	Owners []Owner
	// Unread counts saved states whose labels are not ones this program writes.
	Unread int
}

type Service struct {
	Bundle Bundle
	Engine Engine
}

// Describe reads the folder's own words about itself and nothing else.
func (s *Service) Describe(ctx context.Context, folder string) (Copy, error) {
	found, err := s.read(ctx, folder)
	if err != nil {
		return Copy{}, err
	}
	return describe(found.Metadata), nil
}

func (s *Service) read(ctx context.Context, folder string) (destinations.ExistingBundle, error) {
	if !filepath.IsAbs(folder) || strings.TrimSpace(folder) != folder || len(folder) > 4096 {
		return destinations.ExistingBundle{}, ErrNotACopy{"give the folder's full path"}
	}
	found, err := s.Bundle.ReadExisting(ctx, filepath.Clean(folder))
	if err != nil {
		return found, ErrNotACopy{err.Error()}
	}
	m := found.Metadata
	if !label.MatchString(m.DestinationID) || !destinations.ValidSlug(m.Name) || len(m.Name) > 128 {
		return found, ErrNotACopy{"invalid backup identity"}
	}
	// The manifest is untrusted. A symbolic link must not redirect an
	// inventory to a repository outside this bundle.
	actual, err := filepath.EvalSymlinks(m.RepositoryPath)
	if err != nil || actual != m.RepositoryPath {
		return found, ErrNotACopy{"use the original folder, without links"}
	}
	return found, nil
}

// The folder's words are somebody else's: they are shortened and cleaned before
// anybody sees them.
func describe(meta destinations.BundleMetadata) Copy {
	return Copy{DestinationID: meta.DestinationID, Name: meta.Name, Folder: meta.BundleRoot, MadeAt: meta.CreatedAt, Computer: plain(meta.Host), RepositoryID: meta.RepositoryUniqueID}
}

const longest = 80

func plain(text string) string {
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, text))
	if runes := []rune(text); len(runes) > longest {
		text = string(runes[:longest])
	}
	return text
}

// label is what an owner, a name, a kind or a snapshot id may look like.
var label = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._:-]{0,127}$`)

// List says what the folder holds: for every app, the newest state of each
// thing it saved.
func (s *Service) List(ctx context.Context, folder string) (Holdings, error) {
	found, err := s.read(ctx, folder)
	if err != nil {
		return Holdings{}, err
	}
	meta := found.Metadata
	snapshots, err := s.Engine.RepoInventoryAt(ctx, meta.Name, meta.RepositoryPath)
	if err != nil {
		if text := err.Error(); strings.Contains(text, "passphrase") && (strings.Contains(text, "not configured") || strings.Contains(text, "read repository passphrase")) {
			return Holdings{}, ErrNoPassword
		}
		return Holdings{}, fmt.Errorf("list what the backup holds: %w", err)
	}
	held := Holdings{Copy: describe(meta)}
	// A confirmation names snapshot IDs, so a repeated ID can never be
	// allowed to identify two different choices.
	occurrences := make(map[string]int, len(snapshots))
	for _, snapshot := range snapshots {
		occurrences[snapshot.ID]++
	}
	newest := map[[2]string]Item{}
	for _, snapshot := range snapshots {
		tags := map[string]string{}
		ambiguous := false
		for _, tag := range snapshot.Tags {
			key, value, _ := strings.Cut(tag, ":")
			if _, seen := tags[key]; seen && strings.HasPrefix(key, "dbm") {
				ambiguous = true
			}
			tags[key] = value
		}
		// Kept copies of single folders belong to no app.
		if tags["dbm.kind"] == "kept" {
			continue
		}
		owner, name, kind := tags["dbm.owner"], tags["dbm.name"], tags["dbm.kind"]
		at, timeErr := time.Parse(time.RFC3339Nano, snapshot.StartTime)
		if snapshot.Incomplete || ambiguous || occurrences[snapshot.ID] != 1 || tags["dbm"] != "true" || tags["dbm.destination_id"] != meta.DestinationID ||
			!label.MatchString(owner) || !label.MatchString(name) || !sources.SourceKind(kind).Valid() || !label.MatchString(snapshot.ID) || timeErr != nil || snapshot.SizeBytes < 0 || snapshot.FileCount < 0 {
			held.Unread++
			continue
		}
		key := [2]string{owner, name}
		if before, seen := newest[key]; !seen || at.After(before.At) || at.Equal(before.At) && snapshot.ID > before.SnapshotID {
			newest[key] = Item{Name: name, Kind: kind, SnapshotID: snapshot.ID, At: at, Bytes: snapshot.SizeBytes, Files: snapshot.FileCount}
		}
	}
	keys := make([][2]string, 0, len(newest))
	for key := range newest {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b [2]string) int { return slices.Compare(a[:], b[:]) })
	for _, key := range keys {
		if last := len(held.Owners) - 1; last < 0 || held.Owners[last].Name != key[0] {
			held.Owners = append(held.Owners, Owner{Name: key[0]})
		}
		owner := &held.Owners[len(held.Owners)-1]
		owner.Items = append(owner.Items, newest[key])
	}
	return held, nil
}
