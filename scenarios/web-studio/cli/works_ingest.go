package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The agent-facing work inbox. One folder per piece of UX work holds its source files and an optional
// `work.json`; `web-studio works sync` snapshots each changed folder as an exact version of its work.
// The folder is the one home an agent edits; this command turns that folder into managed works without
// hand-writing API calls.

var cliImageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".avif": true}

type workConfig struct {
	Title    string `json:"title"`
	Project  string `json:"project"`
	Target   string `json:"target"`
	Artifact string `json:"artifact"`
	Scope    string `json:"scope"`
	Entry    string `json:"entry"`
	Label    string `json:"label"`
	Notes    string `json:"notes"`
}

type worksIndexEntry struct {
	WorkID string `json:"workId"`
	Label  string `json:"label"`
	Hash   string `json:"hash"`
	Entry  string `json:"entry,omitempty"`
}

type worksIndex struct {
	Works map[string]worksIndexEntry `json:"works"`
}

func worksHome(root string) (string, error) {
	if strings.TrimSpace(root) != "" {
		return filepath.Abs(root)
	}
	home := strings.TrimSpace(os.Getenv("VROOLI_RUNTIME_HOME"))
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(h, ".vrooli")
	}
	return filepath.Join(home, "data", "vrooli", "web-studio", "works"), nil
}

func loadWorksIndex(root string) (*worksIndex, error) {
	idx := &worksIndex{Works: map[string]worksIndexEntry{}}
	raw, err := os.ReadFile(filepath.Join(root, ".index.json"))
	if err != nil {
		return idx, nil
	}
	if json.Unmarshal(raw, idx) == nil && idx.Works == nil {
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
			if err := os.RemoveAll(dir); err == nil {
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
	return os.WriteFile(filepath.Join(root, ".index.json"), append(raw, '\n'), 0o644)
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
	if _, e := os.Stat(filepath.Join(dir, filepath.FromSlash(entry))); e != nil {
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

func readWorkConfig(dir string) workConfig {
	var cfg workConfig
	raw, err := os.ReadFile(filepath.Join(dir, "work.json"))
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	return cfg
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

// syncOne snapshots one work folder as a new exact version if its content changed since the last sync.
func syncOne(root, id string, idx *worksIndex, dryRun bool) (map[string]any, error) {
	dir := filepath.Join(root, id)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("work folder %s not found", dir)
	}
	cfg := readWorkConfig(dir)
	entry, media, err := resolveEntry(dir, cfg.Entry)
	if err != nil {
		return nil, err
	}
	hash, err := hashDir(dir)
	if err != nil {
		return nil, err
	}
	prev := idx.Works[id]
	row := map[string]any{"work": id, "entry": entry, "media": media, "hash": hash, "workId": prev.WorkID, "label": prev.Label}
	// A change in the declared entry (work.json "entry", or adding/removing index.html) is a change even
	// when the file bytes are identical — it is a new presentation of the same source.
	if prev.WorkID != "" && prev.Hash == hash && prev.Entry == entry {
		row["result"] = "unchanged"
		return row, nil
	}
	if dryRun {
		row["result"] = "would-sync"
		return row, nil
	}
	title := strings.TrimSpace(cfg.Title)
	if title == "" {
		title = strings.ReplaceAll(id, "-", " ")
	}
	body := map[string]any{
		"path": dir, "entry": entry, "work": prev.WorkID, "label": cfg.Label, "notes": cfg.Notes,
		"title": title, "project": cfg.Project, "target": cfg.Target, "artifact": cfg.Artifact, "scope": cfg.Scope,
		"author": "works sync",
	}
	var out struct {
		Work    map[string]any `json:"work"`
		Version map[string]any `json:"version"`
	}
	if err := doReq(http.MethodPost, "/api/v1/works/open", body, &out); err != nil {
		return nil, err
	}
	workID, _ := out.Work["id"].(string)
	label, _ := out.Version["label"].(string)
	idx.Works[id] = worksIndexEntry{WorkID: workID, Label: label, Hash: hash, Entry: entry}
	row["result"] = "synced"
	row["workId"] = workID
	row["label"] = label
	row["sourceHash"] = out.Version["sourceHash"]
	return row, nil
}

func worksSync(root string, only []string, dryRun, asJSON bool) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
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
	for _, id := range ids {
		row, err := syncOne(root, id, idx, dryRun)
		if err != nil {
			rows = append(rows, map[string]any{"work": id, "result": "error", "error": err.Error()})
			continue
		}
		if row["result"] == "synced" || row["result"] == "would-sync" {
			changed++
		}
		rows = append(rows, row)
	}
	if !dryRun && changed > 0 {
		if err := saveWorksIndex(root, idx); err != nil {
			return err
		}
	}
	if asJSON {
		printJSON(map[string]any{"root": root, "synced": changed, "works": rows})
		return nil
	}
	for _, row := range rows {
		fmt.Printf("%-28v %-12v %v %v\n", row["work"], row["result"], row["entry"], fmtOr(row["label"], ""))
	}
	fmt.Printf("%d synced of %d work folder(s) under %s\n", changed, len(ids), root)
	return nil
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
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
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
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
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
	dst := filepath.Join(root, id)
	if ents, err := os.ReadDir(dst); err == nil && len(ents) > 0 {
		if !force {
			return fmt.Errorf("work %s already has files; pass --force to merge the submitted folder over it", id)
		}
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	if err := copyTree(abs, dst); err != nil {
		return err
	}
	cfg := readWorkConfig(dst)
	if strings.TrimSpace(title) != "" {
		cfg.Title = title
	}
	if strings.TrimSpace(project) != "" {
		cfg.Project = project
	}
	if strings.TrimSpace(cfg.Title) != "" || strings.TrimSpace(cfg.Project) != "" {
		raw, _ := json.MarshalIndent(cfg, "", "  ")
		_ = os.WriteFile(filepath.Join(dst, "work.json"), append(raw, '\n'), 0o644)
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
	if row["result"] == "synced" {
		_ = saveWorksIndex(root, idx)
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
		return worksSync(home, nil, *dryRun, *asJSON)
	}
	fmt.Printf("watching %s every %ds (ctrl-c to stop)\n", home, *interval)
	for {
		if err := worksSync(home, nil, *dryRun, *asJSON); err != nil {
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
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	return worksSubmit(home, fs.Arg(0), *work, *title, *project, *force)
}
