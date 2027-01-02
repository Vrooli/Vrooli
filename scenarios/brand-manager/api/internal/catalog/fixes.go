package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"os"
	"path"
	"slices"
	"sort"
	"strings"

	"brand-manager/internal/appfiles"
	"github.com/vrooli/repo-contract-go/brandlock"
)

type Candidate struct {
	RuleID      string `json:"rule"`
	FilePath    string `json:"path"`
	Description string `json:"description"`
	Before      string `json:"before"`
	After       string `json:"after"`
	Applied     bool   `json:"applied"`
}

type edit struct {
	tag
	value string
}

func (p *page) rewrite(title string, metas map[string]string) string {
	var edits []edit
	var add []string
	if title != "" {
		if p.titleTag.end > 0 {
			edits = append(edits, edit{p.titleTag, html.EscapeString(title)})
		} else {
			add = append(add, "<title>"+html.EscapeString(title)+"</title>")
		}
	}
	var keys []string
	for key := range metas {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		value := metaTag(key, metas[key])
		if t, ok := p.meta[key]; ok {
			edits = append(edits, edit{t, value})
		} else {
			add = append(add, value)
		}
	}
	if len(add) > 0 {
		edits = append(edits, edit{tag{start: p.close, end: p.close}, "  " + strings.Join(add, "\n  ") + "\n"})
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	out := string(p.raw)
	for _, e := range edits {
		out = out[:e.start] + e.value + out[e.end:]
	}
	return out
}

// Fix plans both edits against a common snapshot. Apply checks every original
// before writing. Locked files must always be delivered from a new approval.
func Fix(a *App, dir string, rules []string, apply bool) ([]Candidate, []string, error) {
	return a.Fix(dir, rules, apply, "")
}

// ErrChanged indicates that the submitted preview is stale.
var ErrChanged = errors.New("Files changed. Preview the fixes again.")

// Revision identifies the reviewed candidates before application.
func Revision(plan []Candidate) string {
	data, _ := json.Marshal(plan)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// Fix verifies an optional preview revision before committing metadata changes.
func (a *App) Fix(dir string, rules []string, apply bool, expected string) ([]Candidate, []string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	plan, err := a.planFixes(root, rules)
	if err != nil {
		return nil, nil, err
	}
	if apply && expected != "" && expected != Revision(plan) {
		return nil, nil, ErrChanged
	}
	messages := []string{}
	if len(plan) == 0 {
		messages = append(messages, "No safe metadata change available. Use Brand Manager to approve and deliver artwork.")
	}
	if !apply || len(plan) == 0 {
		return plan, messages, nil
	}
	if err := a.applyEdits(root, plan); err != nil {
		return nil, nil, err
	}
	return plan, messages, nil
}

func (a *App) planFixes(root *os.Root, rules []string) ([]Candidate, error) {
	p := a.page
	plan := []Candidate{}

	before := string(p.raw)
	for _, id := range []string{"name", "link"} {
		if len(rules) > 0 && !slices.Contains(rules, id) || !a.Answers[id].Fixable {
			continue
		}
		var after string
		if id == "name" {
			title := a.Name
			if strings.Contains(strings.ToLower(p.title), strings.ToLower(title)) {
				title = ""
			}
			after = p.rewrite(title, map[string]string{"apple-mobile-web-app-title": a.Name, "application-name": a.Name})
			var err error
			plan, err = p.appendManifestEdit(plan, a)
			if err != nil {
				return nil, err
			}
		} else {
			// Re-tokenize the proposed name edit before using offsets for a second edit.
			current := parseDocument(root, []byte(before))
			after = current.rewrite("", a.linkEdits(current))
		}
		if after != before {
			plan = append(plan, Candidate{id, "ui/index.html", map[string]string{"name": "Use the display name in the page title and phone labels", "link": "Complete link previews from the app description and existing artwork"}[id], before, after, false})
			before = after
		}
	}
	return plan, nil
}

func (a *App) linkEdits(current *page) map[string]string {
	meta := map[string]string{"og:title": a.Name, "og:description": a.Description, "og:image": a.share, "og:type": "website", "twitter:card": "summary_large_image", "twitter:title": a.Name, "twitter:description": a.Description, "twitter:image": a.share}
	for key := range meta {
		if key != "og:image" && current.content(key) != "" {
			delete(meta, key)
		}
	}

	return meta
}

func (p *page) appendManifestEdit(plan []Candidate, a *App) ([]Candidate, error) {
	if p.manifest != nil && (text(p.manifest, "name") != a.Name || text(p.manifest, "short_name") != a.Name) {
		m := maps.Clone(p.manifest)
		m["name"], m["short_name"] = a.Name, a.Name
		b, e := json.MarshalIndent(m, "", "  ")
		if e != nil {
			return nil, e
		}
		plan = append(plan, Candidate{"name", p.manifestPath, "Use the display name in the home screen manifest", string(p.manifestRaw), string(b) + "\n", false})
	}
	return plan, nil
}

func safeMetadataPath(root *os.Root, file string) bool {
	if file != "ui/index.html" && !strings.HasSuffix(file, ".webmanifest") && !strings.HasSuffix(file, ".json") {
		return false
	}
	for rel := file; rel != "."; rel = path.Dir(rel) {
		info, e := root.Lstat(rel)
		if e != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func checkOriginal(root *os.Root, c Candidate) error {
	if !safeMetadataPath(root, c.FilePath) {
		return appfiles.ErrInvalidTarget
	}
	if data, err := readInput(root, c.FilePath); err != nil || string(data) != c.Before {
		return ErrChanged
	}
	return nil
}

func (a *App) applyEdits(root *os.Root, plan []Candidate) error {
	files := map[string][]byte{}
	var names []string
	var originals []Candidate
	for _, c := range plan {
		if _, ok := files[c.FilePath]; !ok {
			names = append(names, c.FilePath)
			originals = append(originals, c)
		}
		files[c.FilePath] = []byte(c.After)
	}
	err := appfiles.Commit(root, names, files, func() error {
		if _, err := root.Lstat(brandlock.Path); !errors.Is(err, os.ErrNotExist) || !bytes.Equal(read(root, ".vrooli/service.json"), a.service) {
			return ErrChanged
		}
		for _, c := range originals {
			if err := checkOriginal(root, c); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := range plan {
		plan[i].Applied = true
	}
	return nil
}
