package modelstray

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"image-tools/internal/modelenv"
)

type treeStat struct {
	bytes   int64
	files   int
	modTime time.Time
}

// measure sums regular files without following symlinks (a Hub snapshot's
// symlinks point at blobs counted once), bounded in file count.
func measure(root string) treeStat {
	var t treeStat
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		if d.Type().IsRegular() {
			// Directory mtimes move when anything is created or renamed; only
			// file writes say whether bytes are still arriving.
			if info.ModTime().After(t.modTime) {
				t.modTime = info.ModTime()
			}
			t.bytes += info.Size()
			t.files++
			if t.files >= maxWalkFiles {
				return fs.SkipAll
			}
		}
		return nil
	})
	return t
}

type catalogIndex struct {
	repos map[string][]string // lower-case org/name -> entry ids
	files map[string][]string // lower-case basename -> entry ids
	byID  map[string]Entry
}

var hubURL = regexp.MustCompile(`huggingface\.co/([^/]+/[^/]+)/`)

func buildIndex(entries []Entry) catalogIndex {
	idx := catalogIndex{repos: map[string][]string{}, files: map[string][]string{}, byID: map[string]Entry{}}
	add := func(m map[string][]string, key, id string) {
		key = strings.ToLower(key)
		for _, existing := range m[key] {
			if existing == id {
				return
			}
		}
		m[key] = append(m[key], id)
	}
	for _, e := range entries {
		label := e.Kind + ":" + e.ID
		idx.byID[label] = e
		if e.Source.HasRepo() {
			add(idx.repos, e.Source.Repo.RepoID, label)
		}
		for _, c := range e.Source.HubCompanions {
			add(idx.repos, c.RepoID, label)
		}
		urls := []string{e.Source.DownloadURL}
		assets, _ := e.Source.ResolvedAssets()
		for _, a := range assets {
			urls = append(urls, a.URL)
			if a.Filename != "" {
				add(idx.files, path.Base(a.Filename), label)
			}
		}
		for _, u := range urls {
			if m := hubURL.FindStringSubmatch(u); m != nil {
				add(idx.repos, m[1], label)
			}
			if u != "" {
				add(idx.files, path.Base(strings.SplitN(u, "?", 2)[0]), label)
			}
		}
	}
	return idx
}

func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

var expandDirs = map[string]bool{"hub": true, "models": true, "checkpoints": true}

func unitsOf(root string) []string {
	info, err := os.Lstat(root)
	if err != nil {
		return nil
	}
	if !info.IsDir() {
		return []string{root}
	}
	var out []string
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		child := filepath.Join(root, e.Name())
		if e.IsDir() && expandDirs[e.Name()] {
			grand, _ := os.ReadDir(child)
			for _, g := range grand {
				out = append(out, filepath.Join(child, g.Name()))
			}
			continue
		}
		out = append(out, child)
	}
	return out
}

var hubRepoDir = regexp.MustCompile(`^(models|datasets|spaces)--(.+)$`)

func hubRepoID(name string) (string, bool) {
	m := hubRepoDir.FindStringSubmatch(name)
	if m == nil || m[1] != "models" {
		return "", false
	}
	org, repo, ok := strings.Cut(m[2], "--")
	if !ok || org == "" || repo == "" {
		return "", false
	}
	return org + "/" + repo, true
}

func sorted(ids []string) []string { sort.Strings(ids); return ids }

// Scan inspects without changing anything.
func (s *Scanner) Scan(ctx context.Context) (Report, error) {
	entries, err := s.cfg.Entries(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("modelstray: read the catalog: %w", err)
	}
	idx := buildIndex(entries)
	root := resolved(s.cfg.Root)
	report := Report{ScannedAt: s.cfg.Now().UTC(), Root: s.cfg.Root, Findings: []Finding{}, Scanned: []ScannedPath{}}
	pins := s.cfg.Table.Pins(s.cfg.Root)

	seen := map[string]bool{}
	for _, loc := range s.cfg.Table.DefaultLocations(s.cfg.Home) {
		p := filepath.Clean(loc.Path)
		if seen[p] {
			continue
		}
		seen[p] = true
		_, statErr := os.Lstat(p)
		report.Scanned = append(report.Scanned, ScannedPath{Path: p, Exists: statErr == nil, Source: loc.Library})
		if statErr != nil || inside(root, resolved(p)) {
			continue
		}
		for _, unit := range unitsOf(p) {
			if f, ok := s.classifyDefault(unit, p, loc, pins, idx); ok {
				report.Findings = append(report.Findings, f)
			}
		}
	}

	report.Findings = append(report.Findings, s.scanManaged(ctx, root, entries, &report)...)
	sort.SliceStable(report.Findings, func(i, j int) bool {
		if report.Findings[i].Bytes != report.Findings[j].Bytes {
			return report.Findings[i].Bytes > report.Findings[j].Bytes
		}
		return report.Findings[i].Path < report.Findings[j].Path
	})
	for _, f := range report.Findings {
		switch f.Action {
		case ActionAdopt:
			report.Totals.AdoptableBytes += f.Bytes
		case ActionReclaim:
			report.Totals.ReclaimableBytes += f.Bytes
		case ActionReportOnly:
			report.Totals.ReportOnlyBytes += f.Bytes
		}
		if f.Kind == KindManagedCache {
			report.Totals.ManagedCacheByte += f.Bytes
		} else if f.Kind != KindStaging {
			report.Totals.StrayBytes += f.Bytes
		}
	}
	return report, nil
}

func (s *Scanner) classifyDefault(unit, locRoot string, loc modelenv.DefaultLocation, pins map[string]string, idx catalogIndex) (Finding, bool) {
	st := measure(unit)
	if st.files == 0 {
		return Finding{}, false
	}
	f := Finding{ID: findingID(unit), Path: unit, Kind: KindDefaultCache, Library: loc.Library, Bytes: st.bytes, Files: st.files, ModTime: st.modTime, Owner: OwnerUnknown, Action: ActionReportOnly}
	if loc.Other {
		f.Owner = OwnerOther
		f.Reason = "owned by another application (" + loc.Library + "); image-tools never modifies it"
		return f, true
	}
	var ids []string
	base := filepath.Base(unit)
	if repo, ok := hubRepoID(base); ok {
		// A Hub cache directory names the repository it holds, so only a
		// catalog entry that names that repository can claim it. File names
		// are never a basis: every transformers repo has a config.json.
		ids = idx.repos[strings.ToLower(repo)]
	} else {
		ids = s.matchFiles(unit, idx)
	}
	if len(ids) == 0 {
		f.Reason = "no image-tools catalog entry refers to this; it may belong to another scenario or tool, so it is reported and left alone"
		return f, true
	}
	f.Owner, f.CatalogIDs = OwnerCatalog, sorted(ids)
	managedDir := pins[loc.Var]
	if loc.Var == "" || managedDir == "" {
		f.Reason = "a catalog entry refers to this, but " + loc.Library + " has no relocatable cache variable: reported only"
		return f, true
	}
	rel, err := filepath.Rel(locRoot, unit)
	if err != nil {
		return f, true
	}
	f.Destination = filepath.Join(managedDir, rel)
	if existing := measure(f.Destination); existing.files > 0 {
		if existing.bytes >= st.bytes {
			f.Action = ActionReclaim
			f.Reason = fmt.Sprintf("the managed copy at %s has enough bytes for a possible duplicate; contents must match before reclaim", f.Destination)
		} else {
			f.Reason = "a smaller managed copy exists at the destination: resolve by hand (adopt would overwrite it)"
		}
		return f, true
	}
	f.Action = ActionAdopt
	f.Reason = "catalog entry " + strings.Join(f.CatalogIDs, ", ") + " refers to these files: move them into managed storage and record a receipt"
	return f, true
}

// genericFileNames are names shared by unrelated models (any transformers repo
// has a config.json), so they never show that a catalog entry owns a file.
var genericFileNames = map[string]bool{
	"config.json": true, "model.safetensors": true, "pytorch_model.bin": true, "model.onnx": true,
	"tokenizer.json": true, "tokenizer_config.json": true, "vocab.json": true, "merges.txt": true,
	"vocab.txt": true, "special_tokens_map.json": true, "preprocessor_config.json": true,
	"generation_config.json": true, "model.ckpt": true, "model.bin": true, "readme.md": true,
	"diffusion_pytorch_model.safetensors": true, "scheduler_config.json": true, "model_index.json": true,
}

func (s *Scanner) matchFiles(unit string, idx catalogIndex) []string {
	var ids []string
	count := 0
	_ = filepath.WalkDir(unit, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if count++; count > maxNameMatchFiles {
			return fs.SkipAll
		}
		if genericFileNames[strings.ToLower(d.Name())] {
			return nil
		}
		ids = append(ids, idx.files[strings.ToLower(d.Name())]...)
		return nil
	})
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

var managedTop = map[string]bool{"models": true, "adapters": true, "staging": true, "blobs": true, "deployment": true, "cache": true, "receipts": true}

func (s *Scanner) scanManaged(ctx context.Context, root string, entries []Entry, report *Report) []Finding {
	var out []Finding
	report.Scanned = append(report.Scanned, ScannedPath{Path: s.cfg.Root, Exists: true, Source: "managed model root"})
	tracked := map[string]bool{}
	for _, e := range entries {
		if !e.Installed || e.Path == "" {
			continue
		}
		if !inside(root, resolved(e.Path)) {
			st := measure(e.Path)
			out = append(out, Finding{ID: findingID(e.Path), Path: e.Path, Kind: KindExternalReference, Owner: OwnerCatalog, CatalogIDs: []string{e.Kind + ":" + e.ID}, Bytes: st.bytes, Files: st.files, ModTime: st.modTime, Action: ActionReportOnly,
				Reason: "this entry's receipt points outside the managed root (a local-path entry): the bytes are referenced, not owned or moved; copy them into a managed install if they should be retained with the rest"})
			continue
		}
		tracked[filepath.Clean(resolved(e.Path))] = true
	}
	catalogByDir := map[string]Entry{}
	for _, e := range entries {
		catalogByDir[e.Kind+"/"+e.ID] = e
	}
	for _, sub := range []struct{ dir, kind string }{{"models", "model"}, {"adapters", "adapter"}} {
		dir := filepath.Join(s.cfg.Root, sub.dir)
		report.Scanned = append(report.Scanned, ScannedPath{Path: dir, Exists: dirExists(dir), Source: "managed " + sub.kind + " directory"})
		children, _ := os.ReadDir(dir)
		for _, c := range children {
			p := filepath.Join(dir, c.Name())
			if tracked[filepath.Clean(resolved(p))] {
				continue
			}
			st := measure(p)
			f := Finding{ID: findingID(p), Path: p, Kind: KindManagedUntracked, Library: "image-tools " + sub.kind + " storage", Owner: OwnerUnknown, Bytes: st.bytes, Files: st.files, ModTime: st.modTime, Action: ActionReportOnly}
			if entry, ok := catalogByDir[sub.kind+"/"+c.Name()]; ok && c.IsDir() && s.cfg.Adopt != nil {
				f.Owner, f.CatalogIDs, f.Action = OwnerCatalog, []string{entry.Kind + ":" + entry.ID}, ActionAdopt
				f.Reason = "files for catalog " + sub.kind + " " + entry.ID + " sit at its managed location with no install receipt: verify against the catalog and record one"
			} else if age := s.cfg.Now().Sub(st.modTime); st.files > 0 && age >= s.cfg.UntrackedGrace {
				f.Action = ActionReclaim
				f.Reason = fmt.Sprintf("no catalog entry or receipt owns this and nothing has written to it for %s: it can be reclaimed", age.Round(time.Hour))
			} else {
				f.Reason = "no receipt owns this, but it is recent or empty: it may be an install or leftover in progress, so it is reported only"
			}
			out = append(out, f)
		}
	}
	top, _ := os.ReadDir(s.cfg.Root)
	for _, c := range top {
		p := filepath.Join(s.cfg.Root, c.Name())
		switch {
		case c.Name() == "cache" && c.IsDir():
			caches, _ := os.ReadDir(p)
			for _, cc := range caches {
				cp := filepath.Join(p, cc.Name())
				st := measure(cp)
				if st.files == 0 {
					continue
				}
				out = append(out, Finding{ID: findingID(cp), Path: cp, Kind: KindManagedCache, Library: "pinned library cache", Owner: OwnerManaged, Bytes: st.bytes, Files: st.files, ModTime: st.modTime, Action: ActionNone,
					Reason: "library cache under the managed root; counted here because it has no install receipt by design"})
			}
		case c.Name() == "staging" && c.IsDir():
			st := measure(p)
			if st.files > 0 {
				out = append(out, Finding{ID: findingID(p), Path: p, Kind: KindStaging, Library: "acquisition staging", Owner: OwnerManaged, Bytes: st.bytes, Files: st.files, ModTime: st.modTime, Action: ActionNone,
					Reason: "in-flight or abandoned acquisition staging; `image-tools models storage` owns reclaiming abandoned staging"})
			}
		case managedTop[c.Name()]:
		default:
			st := measure(p)
			out = append(out, Finding{ID: findingID(p), Path: p, Kind: KindManagedUntracked, Library: "managed root", Owner: OwnerUnknown, Bytes: st.bytes, Files: st.files, ModTime: st.modTime, Action: ActionReportOnly,
				Reason: "an entry in the managed root that image-tools does not create: reported only"})
		}
	}
	return out
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
