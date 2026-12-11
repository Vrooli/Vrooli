package releasedesk

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// MaxPacketBytes keeps every packet inside Agent Manager's workflow binding
// bound (49,152 bytes) with room for the JSON envelope.
const MaxPacketBytes = 44 << 10

// ContextFinder returns retained, policy-visible records related to an area:
// Agent Manager sessions, Plan Manager plans and journal work-records. It
// performs no inference and starts no work; failures become omissions.
type ContextFinder interface {
	AreaContext(ctx context.Context, repoID string, area *Area, snap *Snapshot) ([]Source, []string)
}

type packetArea struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Kind   string `json:"kind"`
	Change string `json:"change"`
}

type packetRelease struct {
	BaseRef     string `json:"base_ref"`
	HeadRef     string `json:"head_ref"`
	BaseVersion string `json:"base_version,omitempty"`
	Version     string `json:"version,omitempty"`
	Commits     int    `json:"commits"`
	Areas       int    `json:"areas"`
	New         int    `json:"new_areas"`
	Changed     int    `json:"changed_areas"`
	Removed     int    `json:"removed_areas"`
}

func releaseFacts(snap *Snapshot, version string) packetRelease {
	return packetRelease{BaseRef: snap.Base.Ref, HeadRef: snap.Head.Ref, BaseVersion: snap.Base.Version, Version: version,
		Commits: snap.Totals.Commits, Areas: snap.Totals.Areas, New: snap.Totals.NewAreas, Changed: snap.Totals.ChangedAreas, Removed: snap.Totals.RemovedAreas}
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// AreaSources builds the deterministic, citable sources for an area. IDs are
// S1..Sn in a fixed order so they stay stable across reruns of the same input.
func AreaSources(area *Area, snap *Snapshot, extra []Source) []Source {
	var sources []Source
	add := func(s Source) {
		s.ID = fmt.Sprintf("S%d", len(sources)+1)
		sources = append(sources, s)
	}
	addDocumentSources(area, snap, add)
	add(Source{Kind: "facts", Reference: area.Key + "@" + short(snap.Head.Commit), Title: "Fact sheet · no AI", Detail: factLine(area), Excerpt: factExcerpt(area)})
	var titles []string
	for _, i := range area.Commits {
		c := snap.Commits[i]
		if c.Merge {
			continue
		}
		if len(titles) < 40 {
			titles = append(titles, short(c.SHA)+" "+boundText(c.Title, 140))
		}
	}
	if len(titles) > 0 {
		title := fmt.Sprintf("Commits · %d titles", area.Facts.Commits)
		if len(area.Facts.Series) > 0 {
			title = "Commits · " + area.Facts.Series[0].Title
		}
		detail := fmt.Sprintf("%d titles · %d without descriptions", area.Facts.Commits, area.Facts.WithoutDescription)
		add(Source{Kind: "commits", Reference: snap.MergeBase[:min(7, len(snap.MergeBase))] + ".." + short(snap.Head.Commit) + " -- " + area.Path, Title: title, Detail: detail, Excerpt: strings.Join(titles, "\n")})
	}
	for _, s := range extra {
		if len(sources) >= 12 {
			break
		}
		add(s)
	}
	return sources
}

func factLine(area *Area) string {
	f := area.Facts
	return fmt.Sprintf("%d files (+%d −%d lines) · %d commits · CLI %d→%d · API %d→%d · UI pages %d→%d · tests %d→%d",
		len(area.Files), f.LinesAdded, f.LinesRemoved, f.Commits, f.CLICommands.Before, f.CLICommands.After, f.APIMethods.Before, f.APIMethods.After, f.UIPages.Before, f.UIPages.After, f.Tests.Before, f.Tests.After)
}

func factExcerpt(area *Area) string {
	f := area.Facts
	var lines []string
	listed := func(label string, d CountDelta) {
		if len(d.Added) > 0 {
			lines = append(lines, label+" added: "+strings.Join(d.Added, ", "))
		}
		if len(d.Removed) > 0 {
			lines = append(lines, label+" removed: "+strings.Join(d.Removed, ", "))
		}
	}
	listed("CLI commands", f.CLICommands)
	listed("API methods", f.APIMethods)
	listed("UI pages", f.UIPages)
	if f.Tests.After != f.Tests.Before {
		lines = append(lines, fmt.Sprintf("Test files: %d → %d", f.Tests.Before, f.Tests.After))
	}
	for _, s := range f.Series {
		lines = append(lines, fmt.Sprintf("Commit series: %s (%d commits)", s.Title, s.Count))
	}
	if len(f.Readme.HeadingsAdded) > 0 {
		lines = append(lines, "README headings added: "+strings.Join(f.Readme.HeadingsAdded, "; "))
	}
	if len(f.PRD.HeadingsAdded) > 0 {
		lines = append(lines, "PRD headings added: "+strings.Join(f.PRD.HeadingsAdded, "; "))
	}
	return boundText(strings.Join(lines, "\n"), 4000)
}

// AreaTask assembles the bounded packet for one area summary.
func AreaTask(desk *Desk, snap *Snapshot, area *Area, extra []Source, omissions []string, tier string) (Task, error) {
	sources := AreaSources(area, snap, extra)
	files, omissions := areaPacketFiles(area, omissions)
	payload := map[string]any{
		"release": releaseFacts(snap, ""),
		"area":    packetArea{Key: area.Key, Label: area.Label, Kind: area.Kind, Change: area.Change},
		"sources": sources,
		"files":   files,
	}
	if len(omissions) > 0 {
		payload["omissions"] = omissions
	}
	packet, err := fitPacket(payload, func() bool {
		// Shrink the longest excerpt until the packet fits.
		longest := -1
		for i := range sources {
			if longest < 0 || len(sources[i].Excerpt) > len(sources[longest].Excerpt) {
				longest = i
			}
		}
		if longest < 0 || len(sources[longest].Excerpt) < 200 {
			if len(files) > 5 {
				files = files[:len(files)/2]
				payload["files"] = files
				return true
			}
			return false
		}
		sources[longest].Excerpt = boundText(sources[longest].Excerpt, len(sources[longest].Excerpt)*2/3)
		payload["sources"] = sources
		return true
	})
	if err != nil {
		return Task{}, err
	}
	ids := make([]string, len(sources))
	for i, s := range sources {
		ids[i] = s.ID
	}
	return Task{Kind: "area", Tier: tier, RepositoryID: desk.RepositoryID, DeskID: desk.ID, AreaKey: area.Key, Fingerprint: area.Fingerprint, Packet: packet, SourceIDs: ids, Sources: sources, Omissions: omissions}, nil
}

func fitPacket(payload map[string]any, shrink func() bool) (json.RawMessage, error) {
	for attempt := 0; attempt < 64; attempt++ {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		if len(data) <= MaxPacketBytes {
			return data, nil
		}
		if !shrink() {
			break
		}
	}
	return nil, fmt.Errorf("release packet cannot fit within %d bytes", MaxPacketBytes)
}

type themeAreaLine struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Change      string   `json:"change"`
	Highlighted bool     `json:"highlighted,omitempty"`
	Tagline     string   `json:"tagline,omitempty"`
	Claims      []string `json:"claims,omitempty"`
}

// ThemesTask groups included areas into proposed sections.
func ThemesTask(desk *Desk, snap *Snapshot, summaries map[string]CachedSummary, note string) (Task, error) {
	lines, keys := includedThemeLines(desk, snap, summaries)
	if len(lines) == 0 {
		return Task{}, fmt.Errorf("no included areas to group")
	}
	current := desk.Themes.Themes
	payload := map[string]any{
		"release": releaseFacts(snap, desk.Version), "note": boundText(note, 2000), "areas": lines, "current_themes": current,
	}
	packet, err := json.Marshal(payload)
	if err != nil {
		return Task{}, err
	}
	if len(packet) > MaxPacketBytes {
		// Keep previous assignments alongside each row so a regroup does not
		// spend its evidence budget repeating every area key.
		assignments := map[string]int{}
		var groups []Theme
		for i, theme := range current {
			descriptor := theme
			descriptor.AreaKeys = nil
			groups = append(groups, descriptor)
			for _, key := range theme.AreaKeys {
				assignments[key] = i + 1
			}
		}
		payload["current_themes"] = groups
		payload["area_columns"] = "key, change (* means highlighted), prior theme (1-based, 0 unassigned), evidence"
		packet, err = fitEvidence(payload, func(limit int) {
			rows := make([][]any, 0, len(lines))
			for _, line := range lines {
				evidence := line.Tagline
				if len(line.Claims) > 0 {
					evidence = line.Claims[0]
				}
				change := line.Change
				if line.Highlighted {
					change += "*"
				}
				rows = append(rows, []any{line.Key, change, assignments[line.Key], boundText(evidence, limit)})
			}
			payload["areas"] = rows
		})
	}
	if err != nil {
		return Task{}, err
	}
	return Task{Kind: "themes", Tier: TierStrong, RepositoryID: desk.RepositoryID, DeskID: desk.ID, Packet: packet, AreaKeys: keys}, nil
}

type draftClaim struct {
	Ref  string `json:"ref"`
	Text string `json:"text"`
}

type draftArea struct {
	Key         string       `json:"key"`
	Label       string       `json:"label"`
	Change      string       `json:"change"`
	Highlighted bool         `json:"highlighted,omitempty"`
	Tagline     string       `json:"tagline,omitempty"`
	Claims      []draftClaim `json:"claims,omitempty"`
}

type draftTheme struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Tagline string      `json:"tagline,omitempty"`
	Areas   []draftArea `json:"areas"`
}

func draftThemes(desk *Desk, snap *Snapshot, summaries map[string]CachedSummary, only string) ([]draftTheme, []string) {
	var themes []draftTheme
	var keys []string
	for _, theme := range desk.Themes.Themes {
		if only != "" && theme.ID != only {
			continue
		}
		dt := draftTheme{ID: theme.ID, Name: theme.Name, Tagline: theme.Tagline}
		for _, key := range theme.AreaKeys {
			area, ok := snap.AreaByKey(key)
			mark := desk.mark(key)
			if !ok || mark.Excluded {
				continue
			}
			da := draftArea{Key: key, Label: area.Label, Change: area.Change, Highlighted: mark.Highlighted, Tagline: area.Facts.Readme.Tagline}
			if mark.ManualSummary != "" {
				da.Tagline = firstSentence(mark.ManualSummary)
				da.Claims = []draftClaim{{Ref: key + "#1", Text: mark.ManualSummary}}
			} else if summary, ok := summaries[key]; ok {
				da.Tagline = summary.Result.Tagline
				for i, c := range summary.Result.Claims {
					da.Claims = append(da.Claims, draftClaim{Ref: fmt.Sprintf("%s#%d", key, i+1), Text: c.Text})
				}
			}
			dt.Areas = append(dt.Areas, da)
			keys = append(keys, key)
		}
		themes = append(themes, dt)
	}
	return themes, keys
}

// fitEvidence finds the largest common evidence allowance within the actual
// serialized budget, including escaping and multibyte text. Every area stays
// in the packet at every trial.
func fitEvidence(payload map[string]any, build func(int)) (json.RawMessage, error) {
	var best json.RawMessage
	for low, high := 24, maxClaimBytes; low <= high; {
		limit := low + (high-low)/2
		build(limit)
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		if len(data) <= MaxPacketBytes {
			best = data
			low = limit + 1
		} else {
			high = limit - 1
		}
	}
	if best == nil {
		return nil, fmt.Errorf("release evidence for all included areas exceeds %d bytes", MaxPacketBytes)
	}
	return best, nil
}

func writingTask(desk *Desk, snap *Snapshot, summaries map[string]CachedSummary, style Style, version, note string, section *Section) (Task, error) {
	only := ""
	task := Task{Kind: "draft", Tier: TierStrong, RepositoryID: desk.RepositoryID, DeskID: desk.ID}
	payload := map[string]any{"release": releaseFacts(snap, version), "style": style, "note": boundText(note, 2000)}
	if section != nil {
		task.Kind, task.SectionID = "section", section.ID
		if section.Kind == "theme" {
			only = section.ThemeID
		}
		payload["section"] = map[string]string{"id": section.ID, "kind": section.Kind, "heading": section.Heading, "current_text": section.Markdown}
	}
	themes, keys := draftThemes(desk, snap, summaries, only)
	if len(themes) == 0 {
		return Task{}, fmt.Errorf("propose or add themes before writing the draft")
	}
	task.AreaKeys = keys
	payload["themes"] = themes
	packet, err := json.Marshal(payload)
	if err != nil {
		return Task{}, err
	}
	compact := len(packet) > MaxPacketBytes
	if compact {
		packet, err = compactWritingPacket(payload, style, themes)
		if err != nil {
			return Task{}, err
		}
	}
	task.Basis = map[string]string{}
	for _, key := range keys {
		if a, ok := snap.AreaByKey(key); ok {
			task.Basis[key] = evidenceBasis(a.Fingerprint, desk.mark(key).ManualSummary)
		}
	}
	task.SourceIDs = writingSources(themes, compact)
	task.Packet = packet
	return task, nil
}

// DraftTask writes the whole release text from themes and area summaries.
func DraftTask(desk *Desk, snap *Snapshot, summaries map[string]CachedSummary, style Style, version, note string) (Task, error) {
	return writingTask(desk, snap, summaries, style, version, note, nil)
}

// SectionTask writes a proposed replacement for operator comparison.
func SectionTask(desk *Desk, snap *Snapshot, summaries map[string]CachedSummary, style Style, section *Section, version, note string) (Task, error) {
	return writingTask(desk, snap, summaries, style, version, note, section)
}

func addDocumentSources(area *Area, snap *Snapshot, add func(Source)) {
	for _, doc := range []DocDelta{area.Facts.Readme, area.Facts.PRD} {
		if doc.Change == "absent" || doc.Change == "" {
			continue
		}
		detail := map[string]string{"added": "Added", "removed": "Removed", "unchanged": "Unchanged", "modified": "Modified"}[doc.Change]
		if doc.Change == "modified" {
			detail += fmt.Sprintf(" · +%d −%d lines", doc.LinesAdded, doc.LinesRemoved)
		}
		if len(doc.HeadingsAdded) > 0 {
			detail += fmt.Sprintf(" · %d new headings", len(doc.HeadingsAdded))
		}
		excerpt := doc.Excerpt
		if excerpt == "" && doc.Tagline != "" {
			excerpt = doc.Tagline
		}
		revision := snap.Head.Commit
		if doc.Change == "removed" {
			revision = snap.MergeBase
		}
		add(Source{Kind: "doc", Reference: doc.Path + "@" + short(revision), Title: doc.Path, Detail: detail, Excerpt: excerpt})
	}
}

func areaPacketFiles(area *Area, omissions []string) ([]string, []string) {
	var files []string
	sorted := append([]FileChange(nil), area.Files...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Added+sorted[i].Removed > sorted[j].Added+sorted[j].Removed })
	for _, f := range sorted {
		if len(files) >= 40 {
			omissions = append(omissions, fmt.Sprintf("%d more changed files are not listed", len(sorted)-40))
			break
		}
		files = append(files, fmt.Sprintf("%s %s (+%d −%d)", f.Status, f.Path, f.Added, f.Removed))
	}

	return files, omissions
}

func includedThemeLines(desk *Desk, snap *Snapshot, summaries map[string]CachedSummary) ([]themeAreaLine, []string) {
	var lines []themeAreaLine
	var keys []string
	for i := range snap.Areas {
		area := &snap.Areas[i]
		mark := desk.mark(area.Key)
		if mark.Excluded {
			continue
		}
		line := themeAreaLine{Key: area.Key, Label: area.Label, Change: area.Change, Highlighted: mark.Highlighted}
		if mark.ManualSummary != "" {
			line.Claims = []string{boundText(mark.ManualSummary, 200)}
		} else if summary, ok := summaries[area.Key]; ok {
			line.Tagline = summary.Result.Tagline
			for _, c := range summary.Result.Claims {
				if len(line.Claims) < 2 {
					line.Claims = append(line.Claims, boundText(c.Text, 200))
				}
			}
		} else {
			line.Tagline = area.Facts.Readme.Tagline
		}
		lines = append(lines, line)
		keys = append(keys, area.Key)
	}

	return lines, keys
}

func compactWritingPacket(payload map[string]any, style Style, themes []draftTheme) (json.RawMessage, error) {
	payload["area_columns"] = "key, change (* means highlighted), first claim text (cite key#1) or null, optional area tagline (cite key)"
	style.Examples = append([]StyleExample(nil), style.Examples...)
	for i := range style.Examples {
		style.Examples[i].Excerpt = boundText(style.Examples[i].Excerpt, 600)
	}
	payload["style"] = style
	return fitEvidence(payload, func(limit int) {
		groups := make([]map[string]any, 0, len(themes))
		for _, theme := range themes {
			var rows [][]any
			for index, area := range theme.Areas {
				// Give each section a substantive lead claim and preserve more
				// of the evidence the operator specifically highlighted.
				allowance := limit
				if index == 0 || area.Highlighted {
					allowance = min(maxClaimBytes, 24+(limit-24)*8)
				}
				change := area.Change
				if area.Highlighted {
					change += "*"
				}
				row := []any{area.Key, change, nil}
				if len(area.Claims) > 0 {
					row[2] = boundText(area.Claims[0].Text, allowance)
				} else if area.Tagline != "" {
					row = append(row, boundText(area.Tagline, allowance))
				}
				rows = append(rows, row)
			}
			groups = append(groups, map[string]any{"id": theme.ID, "name": theme.Name, "tagline": theme.Tagline, "areas": rows})
		}
		payload["themes"] = groups
	})
}

func writingSources(themes []draftTheme, compact bool) []string {
	var ids []string
	for _, theme := range themes {
		for _, area := range theme.Areas {
			ids = append(ids, area.Key)
			for _, claim := range area.Claims {
				ids = append(ids, claim.Ref)
				if compact {
					break
				}
			}
		}
	}

	return ids
}
