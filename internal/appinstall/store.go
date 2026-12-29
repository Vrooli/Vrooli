package appinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/config"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// Files beside the release folders in ~/.vrooli/apps/<id>/. Each release has
// its signed entry and the list of its files there, written before its folder
// gets its name, so a folder without an entry was not put there by this package
// and is never touched.
const (
	entrySuffix    = ".entry.json"
	filesSuffix    = ".files.json"
	checkedSuffix  = ".checked.json"
	incomingPrefix = appdata.IncomingPrefix
	storeVersion   = 1
	maxEntryBytes  = 3 << 20
	maxKeptBytes   = 32 << 20 // The list of a package with the most files allowed.
	filePerm       = 0o644
)

// checked was an optimization in format 1. Its stat-based summary cannot
// authorize replacement or deletion. Old summaries are ignored and pruned.
type checked struct {
	SchemaVersion int      `json:"schema_version"`
	Look          string   `json:"look_sha256"`
	Changed       []string `json:"changed_files"`
}

// releaseFiles is what a release's files were when it was unpacked. It needs no
// signature of its own: together its files give the fingerprint that is signed.
type releaseFiles struct {
	SchemaVersion int               `json:"schema_version"`
	SHA256        map[string]string `json:"sha256"`
}

// placed is one release on this disk.
type placed struct {
	Release
	path  string
	entry component.Entry
}

// handedOver stands where the name of a signature belongs when an app came
// straight from another computer. No key vouches for it, so it never passes for
// a signed one. A later Vrooli writes it, and a person may go back to this one.
const handedOver = "handed-over"

// folder is one app's folder in the apps folder.
type folder struct {
	app   string
	dir   string
	key   []byte
	data  appdata.Store
	owner appdata.DesktopOwner
}

func (f folder) path(name string) string { return filepath.Join(f.dir, name) }

// pointer returns the current pointer, and false when there is none.
func (f folder) pointer() (repocontract.AppPointer, bool, error) {
	pointer, err := repocontract.ReadAppPointer(f.dir, f.app)
	if errors.Is(err, fs.ErrNotExist) {
		return pointer, false, nil
	}
	return pointer, err == nil, err
}

func (f folder) writePointer(current, previous string) error {
	pointer := repocontract.NewAppPointer(f.app, current, previous)
	if err := pointer.Validate(f.app); err != nil {
		return err
	}
	return pointerFailure(writeJSON(f.path(repocontract.AppPointerFile), pointer))
}

// release reads one release's signed entry.
func (f folder) release(id string) (*placed, error) {
	if !repocontract.IsAppRelease(id) {
		return nil, errors.New("invalid app release")
	}
	var signed component.SignedEntry
	if err := readJSON(f.path(id+entrySuffix), &signed); err != nil {
		return nil, fmt.Errorf("its description cannot be read: %w", err)
	}
	if signed.Signature.Algorithm == handedOver {
		return nil, errors.New("it came from another computer, and this Vrooli is too old to check that. The app keeps working. Update Vrooli to change it or to remove it")
	}
	if err := signed.Verify(string(f.key)); err != nil {
		return nil, fmt.Errorf("its description is not signed with this Vrooli's key: %w", err)
	}
	if signed.Entry.Kind != component.KindApp || signed.Entry.ID != f.app || signed.Entry.Release() != id {
		return nil, errors.New("its description is for something else")
	}
	release, err := releaseOf(signed.Entry)
	if err != nil {
		return nil, err
	}
	return &placed{Release: release, path: f.path(id), entry: signed.Entry}, nil
}

func releaseOf(entry component.Entry) (Release, error) {
	released, err := entry.Released()
	if err != nil {
		return Release{}, err
	}
	return Release{ID: entry.Release(), Version: entry.Version, Publisher: entry.Publisher, ReleasedAt: released, DownloadBytes: uint64(entry.Size), ArchiveBytes: uint64(entry.Size), ExpandedBytes: uint64(entry.ExpandedBytes), Entries: uint64(entry.Entries)}, nil
}

// changedFiles names the changed, new and missing files. A trailing slash
// identifies an empty folder. A folder with contents is represented by them.
func (f folder) changedFiles(ctx context.Context, p *placed) ([]string, error) {
	// Read bytes even if the sizes and timestamps are unchanged. Planning
	// cannot create a cache that a later deletion trusts.
	signed, err := f.signedFiles(ctx, p)
	if err != nil {
		return nil, err
	}
	return differences(ctx, p.path, signed)
}

// signedFiles reads the list of a release's files and holds it against the
// signed fingerprint, so a changed list cannot hide a changed file.
func (f folder) signedFiles(ctx context.Context, p *placed) (map[string]string, error) {
	var kept releaseFiles
	if err := readJSON(f.path(p.ID+filesSuffix), &kept); err != nil {
		return nil, fmt.Errorf("the list of its files cannot be read: %w", err)
	}
	if kept.SchemaVersion != storeVersion {
		return nil, errors.New("unsupported app file index version")
	}
	files := make([]binaryfetch.TreeFile, 0, len(kept.SHA256))
	for path, digest := range kept.SHA256 {
		files = append(files, binaryfetch.TreeFile{Path: path, SHA256: digest})
	}
	digest, err := binaryfetch.DigestTreeFiles(ctx, files)
	if err != nil {
		return nil, fmt.Errorf("the list of its files is damaged: %w", err)
	}
	if digest != p.entry.TreeSHA256 {
		return nil, errors.New("the list of its files is not the signed one")
	}
	// Only after verification add the directories named by the entry. An
	// empty string can never be a verified file digest.
	for _, dir := range p.entry.EmptyDirectories {
		kept.SHA256[dir] = ""
	}
	return kept.SHA256, nil
}

// writeFiles keeps the list of a tree that was just checked against its entry.
func (f folder) writeFiles(ctx context.Context, id, tree string) error {
	files, err := binaryfetch.TreeFiles(ctx, tree)
	if err != nil {
		return err
	}
	kept := releaseFiles{SchemaVersion: storeVersion, SHA256: make(map[string]string, len(files))}
	for _, file := range files {
		kept.SHA256[file.Path] = file.SHA256
	}
	return writeJSON(f.path(id+filesSuffix), kept)
}

func differences(ctx context.Context, tree string, signed map[string]string) ([]string, error) {
	missing, changed := maps.Clone(signed), []string{}
	parents := make(map[string]bool)
	for name := range signed {
		for parent := path.Dir(name); parent != "." && !parents[parent]; parent = path.Dir(parent) {
			parents[parent] = true
		}
	}
	extra := make(map[string]bool)
	err := filepath.WalkDir(tree, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || file == tree {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, err := filepath.Rel(tree, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		delete(extra, path.Dir(name))
		want, known := signed[name]
		delete(missing, name)
		if entry.IsDir() {
			switch {
			case known && want != "":
				changed = append(changed, name)
			case !known && !parents[name]:
				extra[name] = true
			}
			return nil
		}
		// Packages have no links or special files, and a file that cannot be
		// read is not known to be the signed one.
		if known && entry.Type().IsRegular() {
			got, err := binaryfetch.FileDigestContext(ctx, file)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == nil && got == want {
				return nil
			}
		}
		changed = append(changed, name)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for name := range extra {
		changed = append(changed, name+"/")
	}
	for name, want := range missing {
		if want == "" {
			name += "/"
		}
		changed = append(changed, name)
	}
	slices.Sort(changed)
	return changed, nil
}

// sweep deletes what no longer has a use: unfinished work, releases that the
// pointer does not name, and Vrooli's own copies of data that no release here
// left. It only knows files this package wrote, and never deletes a release that
// was changed or a copy that is a person's.
func (f folder) sweep(ctx context.Context) error {
	pointer, _, err := f.pointer()
	if err != nil {
		return nil // Damaged. Keep everything until a person or an update repairs it.
	}
	kept := map[string]bool{pointer.Current: true, pointer.Previous: true}
	failures := []error{f.eachRelease(func(id string) error {
		if kept[id] {
			return nil
		}
		changed, err := f.mine(ctx, id)
		if err == nil && changed == 0 {
			return f.dropRelease(id)
		}
		kept[id] = true
		if _, marked := os.Lstat(f.path(id + asideSuffix)); err != nil || marked == nil {
			return err
		}
		return f.leave(id, changed)
	})}
	// What the copy that came with Vrooli left is kept until a second update.
	kept[""] = pointer.Current != "" && pointer.Previous == ""
	failures = append(failures, f.data.Prune(func(c appdata.Copy) bool { return kept[c.Release] }))
	return errors.Join(failures...)
}

// eachRelease visits every release with an entry, and clears unfinished work.
func (f folder) eachRelease(visit func(id string) error) error {
	return f.walkReleases(visit, os.RemoveAll)
}

// Look at the same releases for review and cleanup. A signed release from
// an interrupted update may have no pointer or set-aside mark yet. Review
// passes no cleanup function and never changes the directory.
func (f folder) walkReleases(visit, clearIncoming func(string) error) error {
	entries, err := os.ReadDir(f.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failures []error
	for _, item := range entries {
		name := item.Name()
		if strings.HasPrefix(name, incomingPrefix) {
			if clearIncoming != nil {
				failures = append(failures, clearIncoming(f.path(name)))
			}
			continue
		}
		if id, isEntry := strings.CutSuffix(name, entrySuffix); isEntry && repocontract.IsAppRelease(id) {
			failures = append(failures, visit(id))
		}
	}
	return errors.Join(failures...)
}

// dropRelease deletes a release, its entry last, so that a stop halfway leaves
// something that the next sweep still recognises.
func (f folder) dropRelease(id string) error {
	// A filename alone is not permission to erase a directory. During
	// first placement there can be neither an entry nor a destination yet.
	if !repocontract.IsAppRelease(id) {
		return errors.New("invalid app release")
	}
	if _, err := os.Lstat(f.path(id + entrySuffix)); errors.Is(err, fs.ErrNotExist) {
		for _, suffix := range []string{"", checkedSuffix, filesSuffix, asideSuffix, sourceSuffix} {
			if _, statErr := os.Lstat(f.path(id + suffix)); !errors.Is(statErr, fs.ErrNotExist) {
				return errors.Join(errors.New("unrecognized files occupy this app release"), statErr)
			}
		}
		return nil
	} else if err != nil {
		return err
	}
	if _, err := f.release(id); err != nil {
		return err
	}
	if err := appdata.Discard(f.path(id)); err != nil {
		return err
	}
	for _, suffix := range []string{checkedSuffix, filesSuffix, asideSuffix, sourceSuffix, entrySuffix} {
		if err := removeFile(f.path(id + suffix)); err != nil {
			return err
		}
	}
	return nil
}

func (a *Apps) folderOf(app string) folder {
	return folder{app: app, dir: filepath.Join(a.appsRoot, app), key: a.key, data: a.dataOf(app)}
}

func readSmall(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxKeptBytes {
		return nil, fmt.Errorf("%s is not a small regular file", filepath.Base(path))
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxKeptBytes+1))
	if err == nil && len(data) > maxKeptBytes {
		err = fmt.Errorf("%s is too large", filepath.Base(path))
	}
	return data, err
}

func readJSON(path string, into any) error {
	data, err := readSmall(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteOwnedFileDurable(path, append(data, '\n'), filePerm)
}

func removeFile(path string) error { return appdata.RemoveFile(path) }
