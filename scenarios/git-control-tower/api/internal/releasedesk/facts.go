package releasedesk

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	maxListedNames  = 24
	maxExcerptBytes = 1600
)

type factExtractor struct {
	git   GitReader
	dir   string
	base  *treeIndex
	head  *treeIndex
	snap  *Snapshot
	blobs map[string][]byte
}

func areaPrefix(areaPath string) string {
	if areaPath == "." || areaPath == "" {
		return ""
	}
	return areaPath + "/"
}

// protoPaths lists proto schema files that describe an area's API: files in
// the area itself plus the shared schema directory named after the area.
func protoPaths(tree *treeIndex, area *Area) []string {
	var out []string
	for _, p := range tree.under(areaPrefix(area.Path)) {
		if strings.HasSuffix(p, ".proto") && !strings.Contains(p, "/gen/") && !strings.Contains(p, "/vendor/") {
			out = append(out, p)
		}
	}
	if area.Kind == "scenario" || area.Kind == "package" || area.Kind == "resource" {
		for _, p := range tree.under("packages/proto/schemas/" + area.Label + "/") {
			if strings.HasSuffix(p, ".proto") {
				out = append(out, p)
			}
		}
	}
	return out
}

func (tree *treeIndex) docPaths(area *Area) []string {
	prefix := areaPrefix(area.Path)
	return []string{prefix + "README.md", prefix + "PRD.md", prefix + tree.cliManifest}
}

func (e *factExtractor) prefetch(ctx context.Context, areas map[string]*Area) error {
	var ids []string
	for _, area := range areas {
		for _, tree := range []*treeIndex{e.base, e.head} {
			for _, p := range append(tree.docPaths(area), protoPaths(tree, area)...) {
				if id, ok := tree.blobs[p]; ok && tree.sizes[p] <= maxBlobBytes {
					ids = append(ids, id)
				}
			}
		}
	}
	blobs, err := readBlobs(ctx, e.git, e.dir, ids)
	e.blobs = blobs
	return err
}

func (e *factExtractor) blob(tree *treeIndex, p string) ([]byte, bool, bool) {
	id, exists := tree.blobs[p]
	if !exists {
		return nil, false, false
	}
	data, ok := e.blobs[id]
	return data, true, ok
}

func (e *factExtractor) facts(area *Area) {
	f := &area.Facts
	for _, file := range area.Files {
		switch file.Status {
		case "A", "C":
			f.FilesAdded++
		case "D":
			f.FilesDeleted++
		case "R":
			f.FilesRenamed++
		default:
			f.FilesModified++
		}
		f.LinesAdded += file.Added
		f.LinesRemoved += file.Removed
	}
	prefix := areaPrefix(area.Path)
	f.Readme = e.docDelta(prefix + "README.md")
	f.PRD = e.docDelta(prefix + "PRD.md")
	f.CLICommands = e.cliDelta(prefix)
	f.APIMethods = e.apiDelta(area)
	f.UIPages = namesDelta(e.base.under(prefix), e.head.under(prefix), prefix, isUIPage)
	f.Tests = namesDelta(e.base.under(prefix), e.head.under(prefix), prefix, isTestFile)
	e.commitFacts(area)
}

func (e *factExtractor) docDelta(p string) DocDelta {
	before, inBase, baseRead := e.blob(e.base, p)
	after, inHead, headRead := e.blob(e.head, p)
	d := DocDelta{Path: p}
	switch {
	case !inBase && !inHead:
		d.Change = "absent"
		return d
	case !inBase:
		d.Change = "added"
	case !inHead:
		d.Change = "removed"
	case e.base.blobs[p] == e.head.blobs[p]:
		d.Change = "unchanged"
	default:
		d.Change = "modified"
	}
	if (inBase && !baseRead) || (inHead && !headRead) {
		d.Excerpt = "Document larger than the read bound; content not summarized."
		return d
	}
	d.summarizeContent(string(before), string(after), inHead)
	return d
}

func (e *factExtractor) cliDelta(prefix string) CountDelta {
	before, _, _ := e.blob(e.base, prefix+e.base.cliManifest)
	after, _, _ := e.blob(e.head, prefix+e.head.cliManifest)
	return setDelta(cliCommands(before), cliCommands(after))
}

func (e *factExtractor) apiDelta(area *Area) CountDelta {
	collect := func(tree *treeIndex) []string {
		var methods []string
		for _, p := range protoPaths(tree, area) {
			data, _, _ := e.blob(tree, p)
			methods = append(methods, protoMethods(data)...)
		}
		return methods
	}
	return setDelta(collect(e.base), collect(e.head))
}

var (
	markdownNoise = regexp.MustCompile("[*_`>#]+|\\[([^\\]]*)\\]\\([^)]*\\)")
	rpcLine       = regexp.MustCompile(`^\s*rpc\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	serviceLine   = regexp.MustCompile(`^\s*service\s+([A-Za-z_][A-Za-z0-9_]*)`)
)

// tagline is the first prose line of a Markdown document, without markup.
func tagline(doc string) string {
	inFence := false
	for _, line := range strings.Split(doc, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence || trimmed == "" || hasAnyPrefix(trimmed, "#", "<", "|", "---", "> **") {
			continue
		}
		clean := strings.TrimSpace(markdownNoise.ReplaceAllString(trimmed, "$1"))
		clean = strings.TrimLeft(clean, "-+ ")
		if len(clean) < 12 {
			continue
		}
		return boundText(clean, 220)
	}
	return ""
}

func headings(doc string) []string {
	var out []string
	inFence := false
	for _, line := range strings.Split(doc, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if !inFence && strings.HasPrefix(trimmed, "#") {
			h := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			if h != "" {
				out = append(out, h)
			}
		}
	}
	return out
}

// lineDelta returns lines added and removed as multisets, preserving order.
func lineDelta(before, after string) (added, removed []string) {
	count := map[string]int{}
	for _, line := range strings.Split(before, "\n") {
		count[line]++
	}
	for _, line := range strings.Split(after, "\n") {
		if count[line] > 0 {
			count[line]--
			continue
		}
		if strings.TrimSpace(line) != "" {
			added = append(added, line)
		}
	}
	afterCount := map[string]int{}
	for _, line := range strings.Split(after, "\n") {
		afterCount[line]++
	}
	for _, line := range strings.Split(before, "\n") {
		if afterCount[line] > 0 {
			afterCount[line]--
			continue
		}
		if strings.TrimSpace(line) != "" {
			removed = append(removed, line)
		}
	}
	return added, removed
}

type cliManifest struct {
	Commands []struct {
		Name string `json:"name"`
	} `json:"commands"`
	Groups []struct {
		Name     string `json:"name"`
		Commands []struct {
			Name string `json:"name"`
		} `json:"commands"`
	} `json:"groups"`
}

func cliCommands(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	var m cliManifest
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	var out []string
	for _, c := range m.Commands {
		if c.Name != "" {
			out = append(out, c.Name)
		}
	}
	for _, g := range m.Groups {
		for _, c := range g.Commands {
			if c.Name != "" {
				out = append(out, strings.TrimSpace(g.Name+" "+c.Name))
			}
		}
	}
	return out
}

func protoMethods(data []byte) []string {
	var out []string
	service := ""
	for _, line := range strings.Split(string(data), "\n") {
		if m := serviceLine.FindStringSubmatch(line); m != nil {
			service = m[1]
			continue
		}
		if m := rpcLine.FindStringSubmatch(line); m != nil {
			name := m[1]
			if service != "" {
				name = service + "." + name
			}
			out = append(out, name)
		}
	}
	return out
}

func isUIPage(rel string) bool {
	if !strings.HasPrefix(rel, "ui/") || isTestFile(rel) {
		return false
	}
	ext := path.Ext(rel)
	if !slices.Contains([]string{".tsx", ".jsx", ".vue", ".svelte"}, ext) {
		return false
	}
	for _, dir := range []string{"/pages/", "/routes/", "/views/", "/screens/"} {
		if strings.Contains(rel, dir) {
			return true
		}
	}
	base := strings.TrimSuffix(path.Base(rel), ext)
	return strings.HasSuffix(base, "Page") || strings.HasSuffix(base, "View") || strings.HasSuffix(base, "Screen")
}

func isTestFile(rel string) bool {
	base := path.Base(rel)
	switch {
	case strings.HasSuffix(base, "_test.go"), strings.HasSuffix(base, ".bats"):
		return true
	case strings.Contains(base, ".test.") || strings.Contains(base, ".spec."):
		return true
	case strings.HasSuffix(base, ".py") && (strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py")):
		return true
	}
	return false
}

func namesDelta(before, after []string, prefix string, keep func(string) bool) CountDelta {
	filter := func(paths []string) []string {
		var out []string
		for _, p := range paths {
			rel := strings.TrimPrefix(p, prefix)
			if strings.Contains(rel, "node_modules/") || strings.Contains(rel, "/dist/") {
				continue
			}
			if keep(rel) {
				out = append(out, rel)
			}
		}
		return out
	}
	return setDelta(filter(before), filter(after))
}

func setDelta(before, after []string) CountDelta {
	b, a := uniqueSorted(before), uniqueSorted(after)
	return CountDelta{Before: len(b), After: len(a), Added: limitNames(difference(a, b)), Removed: limitNames(difference(b, a))}
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func difference(a, b []string) []string {
	in := map[string]bool{}
	for _, v := range b {
		in[v] = true
	}
	var out []string
	for _, v := range a {
		if !in[v] {
			out = append(out, v)
		}
	}
	return out
}

func limitNames(values []string) []string {
	if len(values) > maxListedNames {
		return append(values[:maxListedNames:maxListedNames], fmt.Sprintf("… %d more", len(values)-maxListedNames))
	}
	return values
}

func boundText(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && (text[cut]&0xC0) == 0x80 {
		cut--
	}
	return strings.TrimSpace(text[:cut]) + "…"
}

func (d *DocDelta) summarizeContent(beforeText, afterText string, inHead bool) {
	if inHead {
		d.Tagline = tagline(afterText)
	} else {
		d.Tagline = tagline(beforeText)
	}
	beforeHeads, afterHeads := headings(beforeText), headings(afterText)
	d.HeadingsAdded = limitNames(difference(afterHeads, beforeHeads))
	d.HeadingsRemoved = limitNames(difference(beforeHeads, afterHeads))
	added, removed := lineDelta(beforeText, afterText)
	d.LinesAdded, d.LinesRemoved = len(added), len(removed)
	switch d.Change {
	case "added":
		d.Excerpt = boundText(afterText, maxExcerptBytes)
	case "removed":
		d.Excerpt = boundText(beforeText, maxExcerptBytes/2)
	case "modified":
		d.Excerpt = boundText(strings.Join(added, "\n"), maxExcerptBytes)
	}
}
