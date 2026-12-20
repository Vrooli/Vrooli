package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/storage"
)

type resumeWork struct {
	ID, Title, Target, ScopeKey, PrimaryLabel string
	Archived                                  bool
	Versions                                  []struct{ ID, Label, Entry, Notes string }
}

func cmdResume(args []string) error {
	fs := newFS("works resume")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 || !folderID(fs.Arg(0)) {
		return fmt.Errorf("usage: web-studio works resume <work-id>")
	}
	var w resumeWork
	if err := doReq(http.MethodGet, "/api/v1/works/"+url.PathEscape(fs.Arg(0)), nil, &w); err != nil {
		return err
	}
	root, err := worksHome("")
	if err != nil {
		return err
	}
	if err = storage.EnsureDirectory(root, 0o700); err != nil {
		return err
	}
	folder, label, err := resumeFolder(root, w)
	if err != nil {
		return err
	}
	path := filepath.Join(root, folder)
	if *asJSON {
		printJSON(map[string]string{"workId": w.ID, "work": folder, "label": label, "path": path})
	} else {
		fmt.Println(path)
	}
	return nil
}

// Resume the working copy of the presentation. The snapshot history stays in
// Studio. Repeated calls must never overwrite edits or publish another version.
func resumeFolder(root string, w resumeWork) (string, string, error) {
	if !folderID(w.ID) || w.Archived || len(w.Versions) == 0 {
		return "", "", fmt.Errorf("expected an active work with a presentation")
	}
	unlock, err := lockInbox(root)
	if err != nil {
		return "", "", err
	}
	defer unlock()
	idx, err := loadWorksIndex(root)
	if err != nil {
		return "", "", err
	}
	v := w.Versions[0]
	for _, candidate := range w.Versions {
		if candidate.Label == w.PrimaryLabel {
			v = candidate
			break
		}
	}
	if v.ID != versionID(w.ID, v.Label) || !folderID(v.ID) || !folderID(v.Label) || !filepath.IsLocal(v.Entry) {
		return "", "", fmt.Errorf("invalid snapshot entry for %s", w.ID)
	}
	for folder, entry := range idx.Works {
		if entry.WorkID == w.ID && entry.Label == v.Label && folderID(folder) {
			dir := filepath.Join(root, folder)
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				cfg, err := readWorkConfig(dir)
				if err != nil {
					return "", "", err
				}
				if cfg.Sync == nil || *cfg.Sync {
					return folder, v.Label, nil
				}
			}
		}
	}
	dest := filepath.Join(root, w.ID)
	if _, exists := idx.Works[w.ID]; exists {
		return "", "", fmt.Errorf("folder %s is already indexed for another snapshot; inspect work.json before resuming", w.ID)
	}
	if _, err = os.Lstat(dest); !os.IsNotExist(err) {
		return "", "", fmt.Errorf("will not overwrite existing folder %s", dest)
	}
	source := filepath.Join(filepath.Dir(root), "versions", v.ID)
	if _, err = os.Stat(filepath.Join(source, v.Entry)); err != nil {
		return "", "", fmt.Errorf("resume on the machine hosting this snapshot: %w", err)
	}
	stage, err := storage.CreateTempDir(root, ".resume-*")
	if err != nil {
		return "", "", err
	}
	defer func() { _ = storage.RemoveTree(stage) }()
	if err = copySnapshotTree(source, stage); err != nil {
		return "", "", err
	}
	// Never auto-discover a legacy asset folder as new versions on first sync.
	cfg := map[string]any{"workId": w.ID, "title": w.Title, "target": w.Target, "scope": w.ScopeKey, "label": v.Label, "entry": v.Entry, "notes": v.Notes, "versions": map[string]string{}}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", "", err
	}
	if err = storage.WriteFileAtomic(filepath.Join(stage, "work.json"), raw, 0o600); err != nil {
		return "", "", err
	}
	hash, err := hashDir(stage)
	if err != nil {
		return "", "", err
	}
	if err = storage.RenameFile(stage, dest); err != nil {
		return "", "", err
	}
	idx.Works[w.ID] = worksIndexEntry{WorkID: w.ID, Label: v.Label, Entry: v.Entry, Hash: hash, Primary: v.Label}
	if err = saveWorksIndex(root, idx); err != nil {
		if rollback := storage.RenameFile(dest, stage); rollback != nil {
			return "", "", fmt.Errorf("save failed (%w); unindexed folder at %s: %v", err, dest, rollback)
		}
		return "", "", err
	}
	return w.ID, v.Label, nil
}
