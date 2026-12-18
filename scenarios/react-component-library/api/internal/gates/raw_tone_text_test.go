package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const toneBaseStyles = `export const css = ` + "`" + `
:root {
  --color-danger: #dc2626;
  --color-danger-foreground: color-mix(in srgb, var(--color-danger) 78%, black);
  --color-primary: #2563eb;
  --color-primary-foreground: #fff;
  --color-primary-text: color-mix(in srgb, var(--color-primary) 76%, black);
  --color-surface: #fff;
  --color-muted: #666;
}
` + "`" + `;`

// writeBaseStyles writes the BaseStyles foundation whose tokens raw-tone-text
// reads; every fixture library that runs the debt gates needs one, as the real
// library does.
func writeBaseStyles(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, "scenarios", "react-component-library", "library", "foundations", "BaseStyles")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "versions", "1.3.2"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "component.json"), []byte(`{"catalogId":"foundations.base-styles","assetKind":"foundation","latest":"1.3.2"}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "versions", "1.3.2", "BaseStyles.ts"), []byte(toneBaseStyles), 0o600))
}

// toneLibrary writes BaseStyles and one component whose latest release is 1.0.0
// and whose open draft is 1.1.0-draft.1, each with the given source.
func toneLibrary(t *testing.T, released, draft string) string {
	t.Helper()
	root := t.TempDir()
	writeBaseStyles(t, root)
	library := filepath.Join(root, "scenarios", "react-component-library", "library")
	write := func(path, content string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	write(filepath.Join(library, "components", "Chip", "component.json"), `{"catalogId":"components.chip","assetKind":"component","latest":"1.0.0","draft":"1.1.0-draft.1"}`)
	write(filepath.Join(library, "components", "Chip", "versions", "1.0.0", "Chip.tsx"), released)
	write(filepath.Join(library, "components", "Chip", "versions", "1.1.0-draft.1", "Chip.tsx"), draft)
	return root
}

const toneRawSource = "export const a = { color: 'var(--color-danger)' };\n" + // 1
	"export const b = `.x { color: var(--color-primary); }`;\n" // 2

func TestRawToneTextFindsEachUseWithItsReplacementToken(t *testing.T) {
	root := toneLibrary(t, toneRawSource, "export const ok = 1;")
	result, err := ValidateRawToneText(Scope{Root: root})
	require.NoError(t, err)
	require.Equal(t, 2, result.Inspected, "the latest release and the open draft are both measured")
	require.Len(t, result.Findings, 2, "an unrouted use on a released version blocks")
	require.Equal(t, "catalog.raw_tone_text", result.Findings[0].Code)
	require.Contains(t, result.Findings[0].Message, "line 1")
	require.Contains(t, result.Findings[0].Remediation, "var(--color-danger-foreground)")
	require.Contains(t, result.Findings[1].Message, "line 2")
	require.Contains(t, result.Findings[1].Remediation, "var(--color-primary-text)", "primary has a -text token, which wins over -foreground")
}

func TestRawToneTextIgnoresFillsDerivedValuesAndTonesWithoutATextToken(t *testing.T) {
	source := strings.Join([]string{
		"const fills = { background: 'var(--color-danger)', borderColor: 'var(--color-danger)' };",
		".a { background-color: var(--color-danger); border-color: var(--color-primary); outline-color: var(--color-primary); }",
		".b { text-decoration-color: var(--color-danger); fill: var(--color-danger); box-shadow: 0 0 0 1px var(--color-danger); }",
		".c { color: color-mix(in srgb, var(--color-danger) 70%, black); }",
		".d { color: var(--color-danger-foreground); color: var(--color-primary-text); color: var(--color-primary-foreground); }",
		".e { color: var(--color-surface); color: var(--color-muted); color: var(--color-unknown); }",
	}, "\n")
	root := toneLibrary(t, source, source)
	result, err := ValidateRawToneText(Scope{Root: root})
	require.NoError(t, err)
	require.Empty(t, result.Findings)
}

func TestRawToneTextReadsCSSAndTailwindArbitraryTextAndSkipsStoryAndTestFiles(t *testing.T) {
	root := toneLibrary(t, "export const ok = 1;", "export const ok = 1;")
	versionDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Chip", "versions", "1.1.0-draft.1")
	for name, content := range map[string]string{
		"Chip.css":       ".chip { color: var(--color-danger, red); }\n",
		"Chip.tw.tsx":    "export const c = 'text-[var(--color-primary)] text-[color:var(--color-danger)]';\n",
		"story.tsx":      "export const s = { color: 'var(--color-danger)' };\n",
		"Chip.test.tsx":  "const t = { color: 'var(--color-danger)' };\n",
		"Chip.quoted.ts": "export const q = { 'color': \"var( --color-danger )\", \"color\" :\n `var(--color-primary)` };\n",
		"Chip.dom.ts":    "el.style.color = 'var(--color-danger)'; el.style.setProperty( \"color\", \"var(--color-primary)\" ); el.style.setProperty('background-color', 'var(--color-danger)');\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(versionDir, name), []byte(content), 0o600))
	}
	result, err := ValidateRawToneText(Scope{Root: root})
	require.NoError(t, err)
	var files []string
	for _, finding := range result.Findings {
		files = append(files, filepath.Base(finding.File))
	}
	require.ElementsMatch(t, []string{"Chip.css", "Chip.tw.tsx", "Chip.tw.tsx", "Chip.quoted.ts", "Chip.quoted.ts", "Chip.dom.ts", "Chip.dom.ts"}, files)
}

func TestRawToneTextRoutedDebtCoversTheReleaseNeverTheDraft(t *testing.T) {
	root := toneLibrary(t, toneRawSource, toneRawSource)
	writeDebt(t, root, `
{"code":"catalog.raw_tone_text","asset":"components.chip","key":"Chip.tsx:1","version":"1.0.0","reason":"line 1 paints text with a fill","owner":"unassigned"},
{"code":"catalog.raw_tone_text","asset":"components.chip","key":"Chip.tsx:2","version":"1.0.0","reason":"line 2 paints text with a fill","owner":"unassigned"}`)
	result, err := ValidateRawToneText(Scope{Root: root})
	require.NoError(t, err)
	require.Len(t, result.InformationalFindings, 2, "both released uses are routed debt")
	for _, finding := range result.InformationalFindings {
		require.Contains(t, finding.File, "/1.0.0/")
		require.True(t, strings.HasPrefix(finding.Message, "routed debt: "))
	}
	require.Len(t, result.Findings, 2, "the open draft blocks: a draft never borrows the release's entries")
	for _, finding := range result.Findings {
		require.Contains(t, finding.File, "/1.1.0-draft.1/")
	}
}

func TestRawToneTextReportsAPaidUseAsStaleDebt(t *testing.T) {
	root := toneLibrary(t, "export const ok = 1;", "export const ok = 1;")
	writeDebt(t, root, `{"code":"catalog.raw_tone_text","asset":"components.chip","key":"Chip.tsx:1","version":"1.0.0","reason":"line 1 paints text with a fill","owner":"unassigned"}`)
	result, err := ValidateRawToneText(Scope{Root: root})
	require.NoError(t, err)
	require.Empty(t, result.Findings)
	require.Contains(t, findingMessages(result.InformationalFindings), `debt entry catalog.raw_tone_text "Chip.tsx:1" for components.chip@1.0.0 no longer matches`)
}

func TestRawToneTextFailsClosedWhenTheTokenVocabularyCannotBeRead(t *testing.T) {
	root := toneLibrary(t, toneRawSource, toneRawSource)
	base := filepath.Join(root, "scenarios", "react-component-library", "library", "foundations", "BaseStyles", "versions", "1.3.2", "BaseStyles.ts")
	require.NoError(t, os.WriteFile(base, []byte("export const css = '';"), 0o600))
	_, err := ValidateRawToneText(Scope{Root: root})
	require.ErrorContains(t, err, "defines no --color tokens")
	require.NoError(t, os.Remove(base))
	_, err = ValidateRawToneText(Scope{Root: root})
	require.ErrorContains(t, err, "read BaseStyles")
}

func TestPruneKeepsLiveRawToneDebtAndDropsPaidEntries(t *testing.T) {
	root := toneLibrary(t, toneRawSource, "export const ok = 1;")
	writeDebt(t, root, `
{"code":"catalog.raw_tone_text","asset":"components.chip","key":"Chip.tsx:1","version":"1.0.0","reason":"line 1 paints text with a fill","owner":"unassigned"},
{"code":"catalog.raw_tone_text","asset":"components.chip","key":"Chip.tsx:9","version":"1.0.0","reason":"line 9 paints text with a fill","owner":"unassigned"}`)
	removed, err := PruneStoryGateDebt(root)
	require.NoError(t, err)
	require.Equal(t, []string{`catalog.raw_tone_text "Chip.tsx:9" components.chip@1.0.0`}, removed)
	debt, err := loadStoryGateDebt(root)
	require.NoError(t, err)
	require.Len(t, debt.entries, 1)
}

func TestEveryDebtStagedCodeBelongsToAGateThePruneRuns(t *testing.T) {
	gates := debtGates()
	require.Contains(t, gates, "raw-tone-text")
	for _, code := range debtCodes() {
		require.Contains(t, gates, storyFindingStages[code].Gate)
	}
}

// The same paint reached another way is still the same paint: a fallback of the
// component's own custom property, either arm of a conditional, and the
// -webkit-text-fill-color spelling. Neighbouring properties, comma-separated
// style objects and readable text tokens must not match.
func TestRawToneTextReadsTheIndirectFormsOfTheSamePaint(t *testing.T) {
	for name, test := range map[string]struct {
		source string
		uses   int
	}{
		"custom property fallback":            {".x { color: var(--chip-color, var(--color-danger)); }", 1},
		"custom property fallback quoted":     {"export const s = { color: 'var(--chip-color, var(--color-danger))' };", 1},
		"conditional first arm":               {`export const s = { color: on ? "var(--color-primary)" : "var(--color-text)" };`, 1},
		"conditional second arm":              {`export const s = { color: on ? "var(--color-text)" : "var(--color-primary)" };`, 1},
		"text fill colour":                    {".x { -webkit-text-fill-color: var(--color-danger); }", 1},
		"both arms are fills":                 {`export const s = { color: on ? "var(--color-danger)" : "var(--color-primary)" };`, 2},
		"readable text fallback":              {".x { color: var(--chip-color, var(--color-danger-foreground)); }", 0},
		"background beside a custom fallback": {".x { color: var(--chip-color, var(--color-text)); background: var(--color-danger); }", 0},
		"next property in a style object":     {`export const s = { color: tone, background: "var(--color-danger)" };`, 0},
		"next declaration":                    {".x { color: inherit; border-color: var(--color-danger); }", 0},
		"fill used for a border":              {".x { border-color: var(--chip-border, var(--color-danger)); }", 0},
	} {
		t.Run(name, func(t *testing.T) {
			root := toneLibrary(t, test.source, "export const ok = 1;")
			result, err := ValidateRawToneText(Scope{Root: root})
			require.NoError(t, err)
			require.Len(t, result.Findings, test.uses, "findings: %s", findingMessages(result.Findings))
		})
	}
}

// Two tones painted on one line are two uses with two debt keys, so paying one
// never leaves the other routed under the first's entry; the first keeps the
// plain `file:line` key every existing entry uses.
func TestRawToneTextKeysEachToneOnALineSeparately(t *testing.T) {
	root := toneLibrary(t, `export const s = { color: on ? "var(--color-danger)" : "var(--color-primary)" };`, "export const ok = 1;")
	result, err := ValidateRawToneText(Scope{Root: root})
	require.NoError(t, err)
	require.Len(t, result.Findings, 2)
	writeDebt(t, root, `{"code":"catalog.raw_tone_text","asset":"components.chip","key":"Chip.tsx:1","version":"1.0.0","reason":"line 1 paints text with a fill","owner":"unassigned"}`)
	result, err = ValidateRawToneText(Scope{Root: root})
	require.NoError(t, err)
	require.Len(t, result.Findings, 1, "the entry routes the first tone only; the second still blocks")
	require.Contains(t, result.Findings[0].Message, "var(--color-primary)")
}
