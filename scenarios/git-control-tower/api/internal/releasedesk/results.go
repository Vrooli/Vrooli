package releasedesk

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Results are XML elements inside the model's raw text, the same handoff the
// staged-message workflows use. Commentary outside the element is ignored.
// Every validation failure is a ResultError so the job fails retryably and the
// model's text is never applied.

type Claim struct {
	Text    string   `json:"text"`
	Sources []string `json:"sources"`
}

type AreaSummaryResult struct {
	WallTimeMillis int64    `json:"wall_time_millis,omitempty"`
	Tagline        string   `json:"tagline"`
	Claims         []Claim  `json:"claims"`
	Unknowns       []string `json:"unknowns,omitempty"`
	Sources        []Source `json:"sources"`
	Tier           string   `json:"tier"`
	// Fingerprint the summary was written for.
	Fingerprint string `json:"fingerprint"`
}

type ThemesResult struct {
	Themes []Theme `json:"themes"`
}

type DraftResult struct {
	Title    string    `json:"title"`
	Sections []Section `json:"sections"`
}

type SectionResult struct {
	Heading string  `json:"heading"`
	Blocks  []Block `json:"blocks"`
}

const (
	maxClaims       = 8
	maxClaimBytes   = 600
	maxTaglineBytes = 120
)

var whitespace = regexp.MustCompile(`\s+`)

func clean(text string) string {
	return strings.TrimSpace(whitespace.ReplaceAllString(text, " "))
}

// extractElement returns the single <name>…</name> element in text.
func extractElement(text, name string) (string, error) {
	open := "<" + name
	start := strings.Index(text, open)
	if start < 0 {
		return "", ResultError{Code: "missing_result", Message: fmt.Sprintf("the result has no <%s> element", name)}
	}
	if strings.Count(text, open) > 1 {
		return "", ResultError{Code: "invalid_result", Message: fmt.Sprintf("the result has more than one <%s> element", name)}
	}
	closeTag := "</" + name + ">"
	end := strings.LastIndex(text, closeTag)
	if end < start {
		return "", ResultError{Code: "invalid_result", Message: fmt.Sprintf("the <%s> element is not closed", name)}
	}
	return text[start : end+len(closeTag)], nil
}

func splitSources(attr string) []string {
	var out []string
	seen := map[string]bool{}
	for _, field := range strings.FieldsFunc(attr, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if !seen[field] {
			seen[field] = true
			out = append(out, field)
		}
	}
	return out
}

type xmlArea struct {
	Tagline string `xml:"tagline"`
	Claims  []struct {
		Sources string `xml:"sources,attr"`
		Text    string `xml:",chardata"`
	} `xml:"claim"`
	Unknowns []string `xml:"unknown"`
}

// ValidateAreaSummary enforces: one tagline, 1–8 claims, every claim cites at
// least one source from the task, no unknown source IDs.
func ValidateAreaSummary(task Task, text string) (AreaSummaryResult, error) {
	var parsed xmlArea
	if err := decodeReleaseResult(text, "gct_release_area", "the area summary is", &parsed); err != nil {
		return AreaSummaryResult{}, err
	}
	known, repositorySources := claimSourceSets(task)
	result := AreaSummaryResult{Tagline: clean(parsed.Tagline), Sources: task.Sources, Tier: task.Tier, Fingerprint: task.Fingerprint}
	if result.Tagline == "" || len(result.Tagline) > maxTaglineBytes || !utf8.ValidString(result.Tagline) {
		return AreaSummaryResult{}, ResultError{Code: "invalid_result", Message: fmt.Sprintf("the tagline must be 1–%d bytes", maxTaglineBytes)}
	}
	if len(parsed.Claims) == 0 || len(parsed.Claims) > maxClaims {
		return AreaSummaryResult{}, ResultError{Code: "invalid_result", Message: fmt.Sprintf("the summary must have 1–%d claims", maxClaims)}
	}
	if err := result.addClaims(parsed, known, repositorySources); err != nil {
		return AreaSummaryResult{}, err
	}
	result.Unknowns = summaryUnknowns(parsed.Unknowns)
	return result, nil
}

func countWord(n int, noun string) string {
	words := []string{"No", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight"}
	if n < len(words) {
		return words[n] + " " + noun
	}
	return fmt.Sprintf("%d %s", n, noun)
}

type xmlThemes struct {
	Themes []struct {
		Name    string   `xml:"name,attr"`
		Tagline string   `xml:"tagline,attr"`
		Areas   []string `xml:"area"`
	} `xml:"theme"`
}

// ValidateThemes enforces a sensible section count, known area keys and no
// area in two themes. The count range narrows for small releases.
func ValidateThemes(task Task, text string) (ThemesResult, error) {
	var parsed xmlThemes
	if err := decodeReleaseResult(text, "gct_release_themes", "the themes are", &parsed); err != nil {
		return ThemesResult{}, err
	}
	minThemes, maxThemes := themeBounds(len(task.AreaKeys))
	if len(parsed.Themes) < minThemes || len(parsed.Themes) > maxThemes {
		return ThemesResult{}, ResultError{Code: "invalid_result", Message: fmt.Sprintf("expected %d–%d themes, got %d", minThemes, maxThemes, len(parsed.Themes))}
	}
	known := map[string]bool{}
	for _, key := range task.AreaKeys {
		known[key] = true
	}
	used := map[string]bool{}
	var result ThemesResult
	for i, t := range parsed.Themes {
		name := clean(t.Name)
		if !validThemeName(name) {
			return ThemesResult{}, ResultError{Code: "invalid_result", Message: "every theme needs a name of at most 80 bytes"}
		}
		theme := Theme{ID: fmt.Sprintf("t%d", i+1), Name: name, Tagline: boundText(clean(t.Tagline), 120)}
		for _, key := range t.Areas {
			key = strings.TrimSpace(key)
			if !known[key] {
				return ThemesResult{}, ResultError{Code: "unknown_area", Message: fmt.Sprintf("theme %q lists %q, which is not an included area", name, key)}
			}
			if used[key] {
				continue
			}
			used[key] = true
			theme.AreaKeys = append(theme.AreaKeys, key)
		}
		result.Themes = append(result.Themes, theme)
	}
	return result, nil
}

func themeBounds(areas int) (int, int) {
	switch {
	case areas >= 24:
		return 8, 12
	case areas >= 8:
		return 3, 12
	case areas >= 1:
		return 1, areas
	default:
		return 0, 0
	}
}

type xmlBlock struct {
	XMLName xml.Name
	Label   string `xml:"label,attr"`
	Sources string `xml:"sources,attr"`
	Text    string `xml:",chardata"`
}

type xmlSection struct {
	Theme   string     `xml:"theme,attr"`
	Heading string     `xml:"heading,attr"`
	Blocks  []xmlBlock `xml:",any"`
}

type xmlDraft struct {
	Title          string       `xml:"title"`
	Overview       xmlBlock     `xml:"overview"`
	Sections       []xmlSection `xml:"section"`
	GettingStarted xmlBlock     `xml:"getting_started"`
	RoadAhead      xmlBlock     `xml:"road_ahead"`
}

// Earlier persisted tasks have no SourceIDs. Recover their citation inventory
// from the evidence that the model actually received.
func draftCitations(task Task) map[string]bool {
	allowed := map[string]bool{}
	if len(task.SourceIDs) != 0 {
		for _, id := range task.SourceIDs {
			allowed[id] = true
		}
		return allowed
	}
	for _, key := range task.AreaKeys {
		allowed[key] = true
	}
	var packet struct {
		Themes []draftTheme `json:"themes"`
	}
	if json.Unmarshal(task.Packet, &packet) == nil {
		for _, theme := range packet.Themes {
			for _, area := range theme.Areas {
				for _, claim := range area.Claims {
					allowed[claim.Ref] = true
				}
			}
		}
	}
	return allowed
}

func convertBlocks(prefix string, raw []xmlBlock, areas map[string]bool) ([]Block, error) {
	var out []Block
	for i, b := range raw {
		kind := b.XMLName.Local
		if kind == "p" {
			kind = "paragraph"
		}
		if kind != "paragraph" && kind != "bullet" {
			continue
		}
		block := Block{ID: fmt.Sprintf("%s-b%d", prefix, i+1), Kind: kind, Label: clean(strings.TrimSuffix(clean(b.Label), ":")), Text: clean(b.Text)}
		if block.Text == "" {
			continue
		}
		if len(block.Text) > 1200 {
			return nil, ResultError{Code: "invalid_result", Message: "a draft block exceeds 1,200 bytes"}
		}
		for _, id := range splitSources(b.Sources) {
			if !areas[id] {
				return nil, ResultError{Code: "unknown_source", Message: fmt.Sprintf("the draft cites %q, which is missing from its evidence packet", id)}
			}
			block.Sources = append(block.Sources, id)
		}
		if len(block.Sources) == 0 {
			return nil, ResultError{Code: "uncited_claim", Message: "a generated draft block has no evidence citation"}
		}
		out = append(out, block)
	}
	return out, nil
}

// ValidateDraft builds sections from the model text. Theme sections must
// reference known themes; blocks may only cite included areas.
func ValidateDraft(task Task, text string) (DraftResult, error) {
	var parsed xmlDraft
	if err := decodeReleaseResult(text, "gct_release_draft", "the draft is", &parsed); err != nil {
		return DraftResult{}, err
	}
	var packet struct {
		Themes []struct {
			ID string `json:"id"`
		} `json:"themes"`
	}
	_ = json.Unmarshal(task.Packet, &packet)
	themes := map[string]bool{}
	for _, t := range packet.Themes {
		themes[t.ID] = true
	}
	areas := draftCitations(task)
	result := DraftResult{Title: boundText(clean(parsed.Title), 140)}
	if result.Title == "" {
		return DraftResult{}, ResultError{Code: "invalid_result", Message: "the draft has no title"}
	}
	overview, err := convertBlocks("overview", []xmlBlock{withName(parsed.Overview, "p")}, areas)
	if err != nil {
		return DraftResult{}, err
	}
	if len(overview) == 0 {
		return DraftResult{}, ResultError{Code: "invalid_result", Message: "the draft has no overview"}
	}
	result.Sections = append(result.Sections, Section{ID: "overview", Kind: "overview", Heading: "Overview", Blocks: overview})
	if err := result.addThemeSections(parsed, themes, areas); err != nil {
		return DraftResult{}, err
	}
	for _, extra := range []struct {
		id, heading string
		block       xmlBlock
	}{{"getting-started", "Getting started", parsed.GettingStarted}, {"road-ahead", "Road ahead", parsed.RoadAhead}} {
		blocks, err := convertBlocks(extra.id, []xmlBlock{withName(extra.block, "p")}, areas)
		if err != nil {
			return DraftResult{}, err
		}
		if len(blocks) > 0 {
			kind := strings.ReplaceAll(extra.id, "-", "_")
			result.Sections = append(result.Sections, Section{ID: extra.id, Kind: kind, Heading: extra.heading, Blocks: blocks})
		}
	}
	return result, nil
}

func withName(b xmlBlock, name string) xmlBlock {
	b.XMLName = xml.Name{Local: name}
	return b
}

type xmlSectionOnly struct {
	Heading string     `xml:"heading,attr"`
	Blocks  []xmlBlock `xml:",any"`
}

// ValidateSection parses a single regenerated section.
func ValidateSection(task Task, text string) (SectionResult, error) {
	var parsed xmlSectionOnly
	if err := decodeReleaseResult(text, "gct_release_section", "the section is", &parsed); err != nil {
		return SectionResult{}, err
	}
	areas := draftCitations(task)
	blocks, err := convertBlocks(task.SectionID+"-r", parsed.Blocks, areas)
	if err != nil {
		return SectionResult{}, err
	}
	heading := boundText(clean(parsed.Heading), 140)
	if heading == "" || len(blocks) == 0 {
		return SectionResult{}, ResultError{Code: "invalid_result", Message: "the regenerated section needs a heading and content"}
	}
	return SectionResult{Heading: heading, Blocks: blocks}, nil
}

// ValidateResult dispatches on task kind and returns the stored JSON.
func ValidateResult(task Task, execution Execution) (string, error) {
	text := execution.Text
	var value any
	var err error
	switch task.Kind {
	case "area":
		var summary AreaSummaryResult
		summary, err = ValidateAreaSummary(task, text)
		summary.WallTimeMillis = execution.WallTimeMillis
		value = summary
	case "themes":
		value, err = ValidateThemes(task, text)
	case "draft":
		value, err = ValidateDraft(task, text)
	case "section":
		value, err = ValidateSection(task, text)
	default:
		return "", fmt.Errorf("unknown release task kind %q", task.Kind)
	}
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(value)
	return string(data), err
}

func validThemeName(name string) bool { return name != "" && len(name) <= 80 }

func decodeReleaseResult(text, elementName, description string, result any) error {
	element, err := extractElement(text, elementName)
	if err != nil {
		return err
	}
	if err := xml.Unmarshal([]byte(element), result); err != nil {
		return ResultError{Code: "invalid_result", Message: description + " not well-formed XML: " + err.Error()}
	}
	return nil
}

func (result *DraftResult) addThemeSections(parsed xmlDraft, themes, areas map[string]bool) error {
	seen := map[string]bool{}
	for _, s := range parsed.Sections {
		if !themes[s.Theme] || seen[s.Theme] {
			return ResultError{Code: "invalid_result", Message: fmt.Sprintf("section theme %q is unknown or repeated", s.Theme)}
		}
		seen[s.Theme] = true
		blocks, err := convertBlocks("theme-"+s.Theme, s.Blocks, areas)
		if err != nil {
			return err
		}
		heading := boundText(clean(s.Heading), 140)
		if heading == "" || len(blocks) == 0 {
			return ResultError{Code: "invalid_result", Message: fmt.Sprintf("section %q needs a heading and content", s.Theme)}
		}
		result.Sections = append(result.Sections, Section{ID: "theme-" + s.Theme, Kind: "theme", ThemeID: s.Theme, Heading: heading, Blocks: blocks})
	}
	if len(seen) != len(themes) {
		return ResultError{Code: "invalid_result", Message: fmt.Sprintf("the draft covers %d of %d themes", len(seen), len(themes))}
	}

	return nil
}

func claimSourceSets(task Task) (map[string]bool, map[string]bool) {
	known := map[string]bool{}
	for _, id := range task.SourceIDs {
		known[id] = true
	}
	repositorySources := map[string]bool{}
	for _, source := range task.Sources {
		switch source.Kind {
		case "doc", "facts", "commits", "file", "commit":
			repositorySources[source.ID] = true
		}
	}

	return known, repositorySources
}

func (result *AreaSummaryResult) addClaims(parsed xmlArea, known, repositorySources map[string]bool) error {
	uncited := 0
	for _, c := range parsed.Claims {
		claim := Claim{Text: clean(c.Text), Sources: splitSources(c.Sources)}
		if claim.Text == "" || len(claim.Text) > maxClaimBytes {
			return ResultError{Code: "invalid_result", Message: fmt.Sprintf("each claim must be 1–%d bytes", maxClaimBytes)}
		}
		if len(claim.Sources) == 0 {
			uncited++
			continue
		}
		if err := validateClaimSources(claim.Sources, known, repositorySources, len(result.Sources) > 0); err != nil {
			return err
		}
		result.Claims = append(result.Claims, claim)
	}
	if uncited > 0 {
		noun := "claim"
		if uncited > 1 {
			noun = "claims"
		}
		return ResultError{Code: "uncited_claims", Message: fmt.Sprintf("%s had no source, so the result was not used", countWord(uncited, noun))}
	}

	return nil
}

func validateClaimSources(ids []string, known, repositorySources map[string]bool, requireRepository bool) error {
	hasRepositorySource := false
	for _, id := range ids {
		hasRepositorySource = hasRepositorySource || repositorySources[id]
		if !known[id] {
			return ResultError{Code: "unknown_source", Message: fmt.Sprintf("a claim cites %q, which is not one of this area's sources", id)}
		}
	}
	if requireRepository && !hasRepositorySource {
		return ResultError{Code: "uncited_claims", Message: "each release claim needs pinned repository evidence; session, plan and journal records can provide supporting context"}
	}

	return nil
}

func summaryUnknowns(values []string) []string {
	var unknowns []string
	for _, u := range values {
		if u = clean(u); u != "" && len(unknowns) < 6 {
			unknowns = append(unknowns, boundText(u, 300))
		}
	}

	return unknowns
}
