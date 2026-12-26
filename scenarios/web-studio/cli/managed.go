package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type partState struct {
	Hash  string `json:"hash"`
	Entry string `json:"entry"`
}

type snapshot struct {
	Label, Path, Entry, Media, Hash string
}

func folderID(s string) bool {
	return s != "" && filepath.Base(s) == s && !strings.HasPrefix(s, ".") && filepath.IsLocal(s)
}

// Publish numeric predecessors first so the API can infer revision parents.
var versionPrefix = regexp.MustCompile(`^[vV]?(\d+(?:\.\d+)*)`)

func versionNumbers(label string) []int {
	match := versionPrefix.FindStringSubmatch(label)
	if match == nil {
		return nil
	}
	var numbers []int
	for _, field := range strings.Split(match[1], ".") {
		n, _ := strconv.Atoi(field)
		numbers = append(numbers, n)
	}
	return numbers
}

func planFolder(dir string, c workConfig) ([]snapshot, error) {
	versions := c.Versions
	if versions == nil {
		versions = map[string]string{}
		entries, err := os.ReadDir(filepath.Join(dir, "versions"))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() && folderID(e.Name()) {
				versions[e.Name()] = filepath.Join("versions", e.Name())
			}
		}
	}
	if c.Label == "" && len(versions) > 0 {
		c.Label = "presentation"
	}
	var plan []snapshot
	seen := map[string]bool{}
	add := func(label, path, entry string) error {
		if _, err := strconv.Atoi(label); err == nil {
			label = "v" + label
		}
		if seen[label] || label != "" && (!folderID(label) || strings.TrimSpace(label) != label) {
			return fmt.Errorf("invalid or duplicate version label %q", label)
		}
		seen[label] = true
		entry, media, err := resolveEntry(path, entry)
		if err != nil {
			return err
		}
		hash, err := hashDir(path)
		if err != nil {
			return err
		}
		if _, err := readInputs(dir, label); err != nil {
			return err
		}
		plan = append(plan, snapshot{label, path, entry, media, hash})
		return nil
	}
	if err := add(c.Label, dir, c.Entry); err != nil {
		return nil, err
	}
	var labels []string
	for label := range versions {
		labels = append(labels, label)
	}
	slices.SortFunc(labels, func(a, b string) int {
		if order := slices.Compare(versionNumbers(a), versionNumbers(b)); order != 0 {
			return order
		}
		return strings.Compare(a, b)
	})
	for _, label := range labels {
		rel := versions[label]
		if label == "" || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("invalid mapping %q → %q", label, rel)
		}
		path := filepath.Join(dir, rel)
		st, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		entry := ""
		if !st.IsDir() {
			entry = filepath.Base(path)
			path = filepath.Dir(path)
		}
		if err = add(label, path, entry); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

func syncOne(root, id string, idx *worksIndex, dry bool) (map[string]any, error) {
	if !folderID(id) {
		return nil, fmt.Errorf("invalid work folder %q", id)
	}
	dir := filepath.Join(root, id)
	cfg, err := readWorkConfig(dir)
	if err != nil {
		return nil, err
	}
	if cfg.Sync != nil && !*cfg.Sync {
		return map[string]any{"work": id, "result": "disabled"}, nil
	}
	plan, err := planFolder(dir, cfg)
	if err != nil {
		return nil, err
	}
	for _, part := range plan {
		trace, readErr := readInputs(dir, part.Label)
		if readErr != nil {
			return nil, readErr
		}
		if id, ok := trace["requestId"].(string); ok && id != "" {
			parent := ""
			if cfg.Revises != "" {
				parent = versionID(cfg.WorkID, cfg.Revises)
			}
			if trace["requestWorkId"] != cfg.WorkID || trace["derivedFrom"] != parent || cfg.Label != part.Label {
				return nil, fmt.Errorf("work.json conflicts with composed request %s", id)
			}
		}
	}
	prev := idx.Works[id]
	if cfg.WorkID != "" {
		if prev.WorkID != "" && prev.WorkID != cfg.WorkID {
			return nil, fmt.Errorf("workId conflicts with indexed work %s", prev.WorkID)
		}
		prev.WorkID = cfg.WorkID
		if !dry {
			if err = doReq("GET", "/api/v1/works/"+url.PathEscape(cfg.WorkID), nil, nil); err != nil {
				return nil, err
			}
		}
	}
	if prev.Parts == nil {
		prev.Parts = map[string]partState{}
	}
	main := plan[0]
	row := map[string]any{"work": id, "entry": main.Entry, "media": main.Media, "hash": main.Hash, "versions": plan, "result": "unchanged"}
	save := func() error { idx.Works[id] = prev; return saveWorksIndex(root, idx) }
	// Legacy indexes tracked bytes but no entry. Recover the actual published
	// entry once so an explicit entry-only change is still detected.
	if prev.Entry == "" && prev.WorkID != "" && prev.Label != "" && prev.Hash == main.Hash {
		var published struct{ Version struct{ Entry string } }
		route := "/api/v1/versions/" + url.PathEscape(versionID(prev.WorkID, prev.Label))
		if err = doReq("GET", route, nil, &published); err != nil {
			return nil, fmt.Errorf("recover indexed entry: %w", err)
		}
		if published.Version.Entry == "" {
			return nil, fmt.Errorf("missing published entry for %s", prev.Label)
		}
		prev.Entry = published.Version.Entry
		if !dry {
			if err = save(); err != nil {
				return nil, err
			}
		}
	}
	for i, p := range plan {
		old, known := prev.Parts[p.Label]
		if i == 0 && (p.Label == "" || prev.Label == p.Label) {
			known = prev.WorkID != ""
			old = partState{prev.Hash, prev.Entry}
		}
		state := partState{p.Hash, p.Entry}
		publish := !known || old != state
		if publish {
			if dry {
				row["result"] = "would-sync"
				continue
			}
			if known && p.Label != "" {
				err = doReq("PUT", "/api/v1/works/"+url.PathEscape(prev.WorkID)+"/versions/"+url.PathEscape(p.Label), map[string]any{"path": p.Path, "entry": p.Entry, "media": p.Media, "notes": cfg.Notes}, nil)
			} else {
				title := strings.TrimSpace(cfg.Title)
				if title == "" {
					title = strings.ReplaceAll(id, "-", " ")
				}
				body := map[string]any{"path": p.Path, "entry": p.Entry, "work": prev.WorkID, "label": p.Label, "notes": cfg.Notes, "title": title, "project": cfg.Project, "target": cfg.Target, "artifact": cfg.Artifact, "scope": cfg.Scope, "author": "works sync"}
				trace, readErr := readInputs(dir, p.Label)
				if readErr != nil {
					return nil, readErr
				}
				parent := revisionParent(trace, prev.WorkID, p.Label)
				if i == 0 && cfg.Revises != "" {
					parent = cfg.Revises
				}
				if parent != "" {
					body["revises"] = parent
				}
				var out struct {
					Work    struct{ ID string }
					Version struct{ Label, SourceHash string }
				}
				err = doReq("POST", "/api/v1/works/open", body, &out)
				if err == nil {
					if out.Work.ID == "" || out.Version.Label == "" {
						return nil, fmt.Errorf("missing work or label in response")
					}
					prev.WorkID = out.Work.ID
					p.Label = out.Version.Label
					if i == 0 {
						row["sourceHash"] = out.Version.SourceHash
					}
				}
			}
			if err != nil {
				return nil, fmt.Errorf("version %q: %w", p.Label, err)
			}
			row["result"] = "synced"
		}
		if !dry && (publish || (i == 0 && p.Label != prev.Label)) {
			if i == 0 {
				if prev.Label != "" && prev.Label != p.Label {
					prev.Parts[prev.Label] = partState{prev.Hash, prev.Entry}
				}
				delete(prev.Parts, p.Label)
				prev.Hash, prev.Entry, prev.Label = p.Hash, p.Entry, p.Label
			} else {
				prev.Parts[p.Label] = state
			}
			if err = save(); err != nil {
				return nil, err
			}
		}
		if p.Label == "" {
			p.Label = prev.Label
		}
		changed, err := syncInputs(dir, prev.WorkID, p.Label, dry)
		if err != nil {
			return nil, err
		}
		if changed {
			row["result"] = "synced"
			if dry {
				row["result"] = "would-sync"
			}
		}
	}
	if main.Label != "" && prev.Primary != main.Label && dry {
		row["result"] = "would-sync"
	}
	if main.Label != "" && prev.Primary != prev.Label && !dry {
		row["result"] = "synced"
		if err = doReq("PATCH", "/api/v1/works/"+url.PathEscape(prev.WorkID), map[string]string{"primaryLabel": prev.Label}, nil); err != nil {
			return nil, err
		}
		prev.Primary = prev.Label
		if err = save(); err != nil {
			return nil, err
		}
	}
	row["workId"] = prev.WorkID
	row["label"] = prev.Label
	if dry && main.Label != "" {
		row["label"] = main.Label
	}
	return row, nil
}
