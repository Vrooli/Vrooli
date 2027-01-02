package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/api-core/storage"
)

// The agent-facing work inbox. One folder per piece of UX work holds its source files and an optional
// `work.json`; `web-studio works sync` snapshots each changed folder as an exact version of its work.
// The folder is the one home an agent edits; this command turns that folder into managed works without
// hand-writing API calls.

var cliImageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".avif": true}

type workConfig struct {
	WorkID   string            `json:"workId,omitempty"`
	Sync     *bool             `json:"sync,omitempty"`
	Title    string            `json:"title"`
	Project  string            `json:"project"`
	Target   string            `json:"target"`
	Artifact string            `json:"artifact"`
	Scope    string            `json:"scope"`
	Entry    string            `json:"entry"`
	Label    string            `json:"label"`
	Versions map[string]string `json:"versions,omitempty"`
	Revises  string            `json:"revises,omitempty"`
	Notes    string            `json:"notes"`
}

type worksIndexEntry struct {
	Parts   map[string]partState `json:"parts,omitempty"`
	Primary string               `json:"primary,omitempty"`
	WorkID  string               `json:"workId"`
	Label   string               `json:"label"`
	Hash    string               `json:"hash"`
	Entry   string               `json:"entry,omitempty"`
}

type worksIndex struct {
	Works map[string]worksIndexEntry `json:"works"`
}

func worksHome(root string) (string, error) {
	if strings.TrimSpace(root) != "" {
		return filepath.Abs(root)
	}
	// Use the same variant-aware data directory as the API, even when
	// invoked from another scenario with an inherited SCENARIO_DATA_DIR.
	dbPath, err := storage.SQLitePath(storage.SQLiteConfig{Scenario: "web-studio", RootOverride: strings.TrimSpace(os.Getenv("VROOLI_RUNTIME_HOME")), EnvGet: func(key string) string {
		if key == "SCENARIO_DATA_DIR" {
			return ""
		}
		return os.Getenv(key)
	}})
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(dbPath), "works"), nil
}

// Lock the stable directory inode, since each index write replaces the file.
// Hold through read, API writes and checkpoint so concurrent processes cannot
// publish the same change or lose another folder's checkpoint.
func lockInbox(root string) (func(), error) {
	f, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}

func loadWorksIndex(root string) (*worksIndex, error) {
	idx := &worksIndex{Works: map[string]worksIndexEntry{}}
	raw, err := os.ReadFile(filepath.Join(root, ".index.json"))
	if os.IsNotExist(err) {
		return idx, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, idx); err != nil {
		return nil, err
	}
	for id := range idx.Works {
		if !folderID(id) {
			return nil, fmt.Errorf("invalid indexed folder %q", id)
		}
	}
	if idx.Works == nil {
		idx.Works = map[string]worksIndexEntry{}
	}
	return idx, nil
}

// reconcileWorksIndex drops every inbox mapping for a deleted work and, unless keepSource, removes the
// mapped managed folder too. Without this, a work deleted in the UI or CLI would be quietly re-created by
// the next `works sync` because its folder was still sitting in the inbox.
func reconcileWorksIndex(workID string, removeSource bool) []string {
	root, err := worksHome("")
	if err != nil {
		return nil
	}
	unlock, err := lockInbox(root)
	if err != nil {
		return nil
	}
	defer unlock()
	idx, err := loadWorksIndex(root)
	if err != nil {
		return nil
	}
	var notes []string
	changed := false
	for folder, entry := range idx.Works {
		if entry.WorkID != workID {
			continue
		}
		delete(idx.Works, folder)
		changed = true
		dir := filepath.Join(root, folder)
		if removeSource {
			if err := storage.RemoveTree(dir); err == nil {
				notes = append(notes, "removed source folder "+dir)
			}
		} else {
			notes = append(notes, "kept source folder "+dir+" (it will re-sync as a new work)")
		}
	}
	if changed {
		_ = saveWorksIndex(root, idx)
	}
	return notes
}

func saveWorksIndex(root string, idx *worksIndex) error {
	raw, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	return storage.WriteFileAtomic(filepath.Join(root, ".index.json"), raw, 0o600)
}

// resolveEntry mirrors the server's entry detection: an explicit entry, else index.html, else the first
// HTML, else the first image.
func resolveEntry(dir, explicit string) (entry, media string, err error) {
	entry = strings.TrimSpace(explicit)
	if entry == "" {
		if _, e := os.Stat(filepath.Join(dir, "index.html")); e == nil {
			entry = "index.html"
		} else {
			ents, e := os.ReadDir(dir)
			if e != nil {
				return "", "", e
			}
			for _, en := range ents {
				if !en.IsDir() && strings.HasSuffix(strings.ToLower(en.Name()), ".html") {
					entry = en.Name()
					break
				}
			}
			if entry == "" {
				for _, en := range ents {
					if !en.IsDir() && cliImageExts[strings.ToLower(filepath.Ext(en.Name()))] {
						entry = en.Name()
						break
					}
				}
			}
		}
	}
	if entry == "" {
		return "", "", errors.New("no HTML entry or image in " + dir)
	}
	if !filepath.IsLocal(entry) || strings.HasPrefix(filepath.Clean(entry), ".studio/") {
		return "", "", errors.New("entry must be inside the work")
	}
	if st, e := os.Stat(filepath.Join(dir, filepath.FromSlash(entry))); e != nil || !st.Mode().IsRegular() {
		return "", "", fmt.Errorf("entry %s not found under %s", entry, dir)
	}
	if cliImageExts[strings.ToLower(filepath.Ext(entry))] {
		media = "image"
	} else {
		media = "html"
	}
	return entry, media, nil
}

// hashDir is a stable content hash of a work folder's source files, ignoring the config and non-source noise.
// It is the change detector: an unchanged folder is never re-snapshotted.
func hashDir(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("unsupported source file %s", p)
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		base := filepath.Base(p)
		if base == "work.json" || base == ".index.json" || base == ".DS_Store" || base == "Thumbs.db" || strings.HasPrefix(base, "._") {
			return nil
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		rel, _ := filepath.Rel(dir, f)
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func readWorkConfig(dir string) (workConfig, error) {
	var cfg workConfig
	raw, err := os.ReadFile(filepath.Join(dir, "work.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err = json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("work.json: %w", err)
	}
	return cfg, nil
}

func worksSlug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteRune('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func worksSync(root string, only []string, dryRun, asJSON bool) error {
	if err := storage.EnsureDirectory(root, 0o700); err != nil {
		return err
	}
	if !dryRun {
		unlock, err := lockInbox(root)
		if err != nil {
			return err
		}
		defer unlock()
	}
	idx, err := loadWorksIndex(root)
	if err != nil {
		return err
	}
	ids := only
	if len(ids) == 0 {
		ents, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, en := range ents {
			if en.IsDir() && !strings.HasPrefix(en.Name(), ".") {
				ids = append(ids, en.Name())
			}
		}
	}
	sort.Strings(ids)
	var rows []map[string]any
	changed := 0
	var failures []error
	for _, id := range ids {
		row, err := syncOne(root, id, idx, dryRun)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", id, err))
			rows = append(rows, map[string]any{"work": id, "result": "error", "error": err.Error()})
			continue
		}
		if row["result"] == "synced" || row["result"] == "would-sync" {
			changed++
		}
		rows = append(rows, row)
	}
	if asJSON {
		printJSON(map[string]any{"root": root, "synced": changed, "works": rows})
		return errors.Join(failures...)
	}
	for _, row := range rows {
		fmt.Printf("%-28v %-12v %v %v\n", row["work"], row["result"], row["entry"], fmtOr(row["label"], ""))
	}
	fmt.Printf("%d synced of %d work folder(s) under %s\n", changed, len(ids), root)
	return errors.Join(failures...)
}

func fmtOr(v any, fallback string) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return fallback
}

// copyTree copies src into dst, skipping archive junk and descending a single wrapper directory, so a
// submitted zip or export lands as the work's own folder.
func copyTree(src, dst string) error {
	// Descend a single top-level wrapper directory (a zip usually unpacks into one).
	for {
		ents, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		var dirs, files []os.DirEntry
		for _, en := range ents {
			if en.Name() == "__MACOSX" || en.Name() == ".DS_Store" {
				continue
			}
			if en.IsDir() {
				dirs = append(dirs, en)
			} else {
				files = append(files, en)
			}
		}
		if len(dirs) == 1 && len(files) == 0 {
			src = filepath.Join(src, dirs[0].Name())
			continue
		}
		break
	}
	return copySnapshotTree(src, dst)
}

func copySnapshotTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("unsupported source file %s", p)
		}
		name := d.Name()
		if name == "__MACOSX" || name == ".DS_Store" || name == "Thumbs.db" || strings.HasPrefix(name, "._") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return storage.EnsureDirectory(target, 0o700)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := storage.EnsureDirectory(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		return storage.WriteFileAtomic(target, data, 0o600)
	})
}

func worksSubmit(root, src, id, title, project string, force bool) error {
	abs, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("submit expects a folder; point it at the directory holding the work")
	}
	if strings.TrimSpace(id) == "" {
		id = worksSlug(filepath.Base(abs))
	}
	if id == "" {
		return errors.New("could not derive a work id; pass --work")
	}
	if !folderID(id) {
		return errors.New("expected a single folder name")
	}
	unlock, err := lockInbox(root)
	if err != nil {
		return err
	}
	defer unlock()
	dst := filepath.Join(root, id)
	if rel, e := filepath.Rel(abs, dst); e == nil && filepath.IsLocal(rel) {
		return errors.New("cannot submit into source folder")
	}
	if ents, err := os.ReadDir(dst); err == nil && len(ents) > 0 {
		if !force {
			return fmt.Errorf("work %s already has files; pass --force to merge the submitted folder over it", id)
		}
	}
	if err := storage.EnsureDirectory(dst, 0o700); err != nil {
		return err
	}
	if err := copyTree(abs, dst); err != nil {
		return err
	}
	if title != "" || project != "" {
		path := filepath.Join(dst, "work.json")
		cfg := map[string]any{}
		raw, err := os.ReadFile(path)
		if err == nil {
			if err = json.Unmarshal(raw, &cfg); err != nil || cfg == nil {
				return errors.New("expected an object in work.json")
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if title != "" {
			cfg["title"] = title
		}
		if project != "" {
			cfg["project"] = project
		}
		raw, err = json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		if err = storage.WriteFileAtomic(path, append(raw, '\n'), 0o600); err != nil {
			return err
		}
	}
	fmt.Printf("submitted %s -> %s\n", abs, dst)
	idx, err := loadWorksIndex(root)
	if err != nil {
		return err
	}
	row, err := syncOne(root, id, idx, false)
	if err != nil {
		return err
	}
	fmt.Printf("work %s: %v (%v)\n", id, row["result"], row["entry"])
	return nil
}

func cmdWorksSync(args []string) error {
	fs := newFS("works sync")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	root := fs.String("root", "", "Works folder (default: <runtime-home>/data/vrooli/web-studio/works)")
	dryRun := fs.Bool("dry-run", false, "Report changes without snapshotting")
	asJSON := fs.Bool("json", false, "JSON output")
	watch := fs.Bool("watch", false, "Poll and re-sync until interrupted")
	interval := fs.Int("interval", 5, "Seconds between polls with --watch")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	home, err := worksHome(*root)
	if err != nil {
		return err
	}
	if !*watch {
		return worksSync(home, fs.Args(), *dryRun, *asJSON)
	}
	fmt.Printf("watching %s every %ds (ctrl-c to stop)\n", home, *interval)
	for {
		if err := worksSync(home, fs.Args(), *dryRun, *asJSON); err != nil {
			fmt.Fprintln(os.Stderr, "sync:", err)
		}
		time.Sleep(time.Duration(*interval) * time.Second)
	}
}

func cmdWorksSubmit(args []string) error {
	fs := newFS("works submit")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	root := fs.String("root", "", "Works folder (default: <runtime-home>/data/vrooli/web-studio/works)")
	work := fs.String("work", "", "Work id to submit into (default: slug of the folder name)")
	title := fs.String("title", "", "Work title (written to work.json)")
	project := fs.String("project", "", "Project id or name (written to work.json)")
	force := fs.Bool("force", false, "Merge into an existing work folder")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("source folder is required")
	}
	home, err := worksHome(*root)
	if err != nil {
		return err
	}
	if err := storage.EnsureDirectory(home, 0o700); err != nil {
		return err
	}
	return worksSubmit(home, fs.Arg(0), *work, *title, *project, *force)
}
