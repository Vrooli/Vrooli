package catalog

import (
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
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
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	plan, err := a.planFixes(root, rules)
	if err != nil {
		return nil, nil, err
	}
	messages := []string{}
	if len(plan) == 0 {
		messages = append(messages, "No safe metadata change available. Use Brand Manager to approve and deliver artwork.")
	}
	if !apply || len(plan) == 0 {
		return plan, messages, nil
	}
	if err := applyEdits(root, plan); err != nil {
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
			after = p.rewrite(a.Name, map[string]string{"apple-mobile-web-app-title": a.Name, "application-name": a.Name})
			var err error
			plan, err = p.appendManifestEdit(plan, a)
			if err != nil {
				return nil, err
			}
		} else {
			// Re-tokenize the proposed name edit before using offsets for a second edit.
			current := parseDocument(root, []byte(before))
			after = current.rewrite("", map[string]string{"og:title": a.Name, "og:description": a.Description, "og:image": a.share, "og:type": "website", "twitter:card": "summary_large_image", "twitter:title": a.Name, "twitter:description": a.Description, "twitter:image": a.share})
		}
		if after != before {
			plan = append(plan, Candidate{id, "ui/index.html", map[string]string{"name": "Use the display name in the page title and phone labels", "link": "Complete link previews from the app description and existing artwork"}[id], before, after, false})
			before = after
		}
	}
	return plan, nil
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

func checkOriginal(root *os.Root, c Candidate) error {
	if c.FilePath != "ui/index.html" && !strings.HasSuffix(c.FilePath, ".webmanifest") && !strings.HasSuffix(c.FilePath, ".json") {
		return fmt.Errorf("unsupported manifest file")
	}
	for rel := c.FilePath; rel != "."; rel = path.Dir(rel) {
		info, e := root.Lstat(rel)
		if e != nil || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe metadata path %s", rel)
		}
	}
	if string(read(root, c.FilePath)) != c.Before {
		return fmt.Errorf("source changed, refresh the preview")
	}
	return nil
}

func applyEdits(root *os.Root, plan []Candidate) error {
	seen := map[string]string{}
	for _, c := range plan {
		if _, ok := seen[c.FilePath]; !ok {
			if err := checkOriginal(root, c); err != nil {
				return err
			}
		}
		seen[c.FilePath] = c.After
	}
	for name, data := range seen {
		if e := root.WriteFile(name, []byte(data), 0644); e != nil {
			return e
		}
	}
	for i := range plan {
		plan[i].Applied = true
	}
	return nil
}
