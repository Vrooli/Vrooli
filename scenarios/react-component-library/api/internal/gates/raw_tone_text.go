package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// rawToneTextRE finds text painted with a shared colour token that is the
// tone's fill: a `color:` declaration (CSS, or the string value of a JSX style
// property), an imperative `.style.color = ...` or `setProperty("color", ...)`,
// or a Tailwind arbitrary `text-[var(--color-x)]`. The property is
// anchored so `background-color`, `border-color`, `outline-color` and
// `text-decoration-color` never match, `-webkit-text-fill-color` does, and
// `color-mix(...)` values are not a bare token.
var rawToneTextRE = regexp.MustCompile("(?:(?:^|[^\\w-]|text-fill-)color[\"']?\\s*:\\s*[\"'`]?\\s*|\\.color\\s*=\\s*[\"'`]?\\s*|setProperty\\(\\s*[\"']color[\"']\\s*,\\s*[\"'`]?\\s*|\\btext-\\[(?:color:)?)var\\(\\s*--color-([a-z0-9-]+)\\s*[,)]")

// rawToneValueRE finds the start of a `color:` value (a CSS declaration or a JSX
// style property) so rawToneIndirectUses can read the whole value.
var rawToneValueRE = regexp.MustCompile("(?:^|[^\\w-]|text-fill-)color[\"']?\\s*:\\s*")

var rawToneVarRE = regexp.MustCompile(`var\(\s*--color-([a-z0-9-]+)\s*[,)]`)

// rawToneValue is the expression after a `color:` up to the end of the
// declaration: a `;`, a `}`, a line end, or a comma outside any parentheses (the
// next property of a style object). Commas inside `var(...)` stay in the value.
func rawToneValue(source []byte, start int) []byte {
	depth := 0
	for end := start; end < len(source); end++ {
		switch source[end] {
		case '(':
			depth++
		case ')':
			depth--
		case ';', '}', '\n':
			return source[start:end]
		case ',':
			if depth <= 0 {
				return source[start:end]
			}
		}
	}
	return source[start:]
}

// rawToneIndirectUses finds the same paint when the token is not the first thing
// in the value, which rawToneTextRE reads: the fallback of a component's own
// custom property (`color: var(--chip-color, var(--color-danger))`, the usual
// way a stylesheet exposes an override while keeping the raw fill as its
// default) and either arm of a conditional (`color: on ? "var(--color-primary)"
// : "var(--color-text)"`). A `color-mix(...)` value is a derived colour, not a
// bare token. It returns the offset of each tone name and the tone.
func rawToneIndirectUses(source []byte) (offsets []int, tones []string) {
	for _, loc := range rawToneValueRE.FindAllIndex(source, -1) {
		value := rawToneValue(source, loc[1])
		if strings.HasPrefix(strings.TrimLeft(string(value), "\"'` "), "color-mix(") {
			continue
		}
		first := true
		for _, match := range rawToneVarRE.FindAllSubmatchIndex(value, -1) {
			if first && strings.Trim(string(value[:match[0]]), "\"'` \t") == "" {
				first = false // the token that opens the value is rawToneTextRE's
				continue
			}
			first = false
			offsets = append(offsets, loc[1]+match[2])
			tones = append(tones, string(value[match[2]:match[3]]))
		}
	}
	return offsets, tones
}

var baseStylesTokenRE = regexp.MustCompile(`(?m)^\s*--color-([a-z0-9-]+)\s*:`)

// baseStylesColorTokens is the set of `--color-*` names the latest BaseStyles
// release defines, minus the `--color-` prefix. A foundation that cannot be read
// is an error, never an empty set: with no tokens the gate would pass everything.
func baseStylesColorTokens(root string) (map[string]bool, error) {
	assetDir := filepath.Join(root, "scenarios", "react-component-library", "library", "foundations", "BaseStyles")
	manifestData, err := os.ReadFile(filepath.Join(assetDir, "component.json"))
	if err != nil {
		return nil, fmt.Errorf("raw-tone-text: read BaseStyles manifest: %w", err)
	}
	var manifest struct {
		Latest string `json:"latest"`
	}
	if err := json.Unmarshal(manifestData, &manifest); err != nil || manifest.Latest == "" {
		return nil, fmt.Errorf("raw-tone-text: BaseStyles manifest names no latest version")
	}
	source, err := os.ReadFile(filepath.Join(assetDir, "versions", manifest.Latest, "BaseStyles.ts"))
	if err != nil {
		return nil, fmt.Errorf("raw-tone-text: read BaseStyles %s: %w", manifest.Latest, err)
	}
	tokens := map[string]bool{}
	for _, match := range baseStylesTokenRE.FindAllStringSubmatch(string(source), -1) {
		tokens[match[1]] = true
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("raw-tone-text: BaseStyles %s defines no --color tokens", manifest.Latest)
	}
	return tokens, nil
}

// toneTextToken is the token that is the readable text colour of a tone, when
// the shared base defines one: `--color-<tone>-text` first (primary), else
// `--color-<tone>-foreground` (status tones).
func toneTextToken(tokens map[string]bool, tone string) string {
	for _, suffix := range []string{"-text", "-foreground"} {
		if tokens[tone+suffix] {
			return "--color-" + tone + suffix
		}
	}
	return ""
}

// rawToneUses names each raw tone token a source file paints text with,
// where the base offers a readable text token for it. Each use is its own finding
// keyed by file and line, so routed debt names exactly the uses a release carries.
func rawToneUses(root, assetID, versionDir, path string, source []byte, tokens map[string]bool) []rawToneUse {
	var uses []rawToneUse
	seen := map[string]bool{}
	lineTones := map[string]bool{}
	type toneUse struct {
		offset int
		tone   string
	}
	var found []toneUse
	for _, loc := range rawToneTextRE.FindAllSubmatchIndex(source, -1) {
		found = append(found, toneUse{loc[2], string(source[loc[2]:loc[3]])})
	}
	offsets, tones := rawToneIndirectUses(source)
	for index, offset := range offsets {
		found = append(found, toneUse{offset, tones[index]})
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].offset < found[j].offset })
	for _, use := range found {
		offset, tone := use.offset, use.tone
		replacement := toneTextToken(tokens, tone)
		if replacement == "" {
			continue
		}
		line := 1 + strings.Count(string(source[:offset]), "\n")
		file := filepath.Base(path)
		key := fmt.Sprintf("%s:%d", file, line)
		if seen[key+"|"+tone] {
			continue
		}
		seen[key+"|"+tone] = true
		// A second tone painted on the same line is its own use: it needs its own
		// debt entry, or paying one would leave the other routed under the first's.
		if claimed := lineTones[key]; claimed {
			key += ":" + tone
		}
		lineTones[fmt.Sprintf("%s:%d", file, line)] = true
		uses = append(uses, rawToneUse{
			Key: key,
			Finding: Finding{
				Code: "catalog.raw_tone_text", AssetID: assetID, File: repoRel(root, path),
				Message:     fmt.Sprintf("%s: line %d paints text with var(--color-%s), the tone's fill, which is not guaranteed readable on the surface it sits on", filepath.Base(versionDir), line, tone),
				Remediation: fmt.Sprintf("Use var(%s) for text; keep var(--color-%s) for fills, borders and icons. The fixture contrast check is the measured truth.", replacement, tone),
				DocsRef:     "docs/concepts/STORY-CONTRACT.md#staging-and-routed-debt",
			},
		})
	}
	return uses
}

type rawToneUse struct {
	Key     string
	Finding Finding
}

// authoredSourceFiles lists the shipped source of a version directory: its
// .ts, .tsx and .css files, without the story and test files that never reach a
// consumer.
func authoredSourceFiles(versionDir string) []string {
	var files []string
	for _, extension := range []string{"*.tsx", "*.ts", "*.css"} {
		found, _ := filepath.Glob(filepath.Join(versionDir, extension))
		for _, path := range found {
			name := filepath.Base(path)
			if strings.HasPrefix(name, "story.") || strings.Contains(name, ".test.") || strings.Contains(name, ".stories.") {
				continue
			}
			files = append(files, path)
		}
	}
	return files
}

// ValidateRawToneText flags source that paints text with a tone's fill token
// (`--color-danger`) where the base ships that tone's readable text token
// (`--color-danger-foreground`). The fixture contrast check measures the
// consequence one story at a time; this names the cheap cause earlier. It is
// debt-staged: it blocks an open draft, and a released version unless
// story-gate-debt.json routes the use.
func ValidateRawToneText(scope Scope) (Result, error) {
	tokens, err := baseStylesColorTokens(scope.Root)
	if err != nil {
		return Result{}, err
	}
	targets, err := authoredStoryVersions(scope)
	if err != nil {
		return Result{}, err
	}
	debt, err := scope.storyDebt()
	if err != nil {
		return Result{}, err
	}
	result := Result{}
	stage := findingStager{result: &result, debt: debt}
	measured := map[string]bool{}
	for _, target := range targets {
		measured[target.AssetID] = true
		result.Inspected++
		for _, path := range authoredSourceFiles(target.VersionDir) {
			source, err := os.ReadFile(path)
			if err != nil {
				return Result{}, err
			}
			for _, use := range rawToneUses(scope.Root, target.AssetID, target.VersionDir, path, source, tokens) {
				// place reads the version from a path inside the version directory.
				stage.place(path, use.Finding, use.Key)
			}
		}
	}
	result.InformationalFindings = append(result.InformationalFindings, debt.staleFindings("raw-tone-text", func(asset string) bool { return measured[asset] })...)
	return nonEmpty(result, "raw-tone-text"), nil
}
