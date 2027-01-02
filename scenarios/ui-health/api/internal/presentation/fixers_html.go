package presentation

import (
	"strings"

	"ui-health/internal/brandsurface"
)

// This file holds the self-contained ui/index.html fixers: they derive the
// correct head tags from the scenario's own identity (via brandsurface) or from
// house defaults, inject only what is missing, and are idempotent (a re-run
// finds the tags present and proposes nothing). All gate on their rule firing so
// the advertised AutofixAvailable flag matches what they can actually do.

// injectMissingMetas builds the candidate for injecting the subset of want tags
// that are missing (or empty) in the head. Returns ok=false when nothing is
// missing or there is no index.html.
func injectMissingMetas(root, ruleID, description string, want []brandsurface.Tag, apply bool) (Candidate, bool, error) {
	if !ruleFiresIsolated(root, ruleID) {
		return Candidate{}, false, nil
	}
	content, ok := loadIndexHTML(root)
	if !ok {
		return Candidate{}, false, nil
	}
	updated := content
	h := parseHead(content, true)
	if ruleID == "standalone-capable" {
		updated = linkRe.ReplaceAllStringFunc(updated, func(tag string) string {
			a := parseAttrs(tag)
			if !strings.EqualFold(a["rel"], "manifest") || !localManifest(a["href"]) {
				return tag
			}
			const attr = ` crossorigin="use-credentials"`
			if crossOriginAttr.MatchString(tag) {
				return crossOriginAttr.ReplaceAllString(tag, attr)
			}
			return strings.TrimRight(tag, " />") + attr + " />"
		})
	}
	var lines []string
	for _, t := range want {
		if strings.TrimSpace(t.Content) == "" {
			continue // not derivable (e.g. empty description) — leave to a human
		}
		if v, present := h.metaBy(t.Kind, t.Key); present {
			if ruleID == "standalone-capable" {
				updated, _ = setMetaContent(updated, t.Kind, t.Key, t.Content)
				continue
			}
			if strings.TrimSpace(v) == "" {
				lines = append(lines, metaLine(t))
			}
			continue
		}
		lines = append(lines, metaLine(t))
	}
	if len(lines) == 0 && updated == content {
		return Candidate{}, false, nil
	}
	if len(lines) > 0 {
		updated = injectBeforeHeadClose(updated, lines)
	}
	cand := Candidate{FilePath: indexHTMLRel, Description: description, Before: content, After: updated}
	if apply {
		if err := writeIndexHTML(root, updated); err != nil {
			return Candidate{}, false, err
		}
		cand.Applied = true
	}
	return cand, true, nil
}

func fixColorScheme(root string, apply bool) (Candidate, bool, error) {
	return injectMissingMetas(root, "color-scheme-declared",
		"Declare color-scheme so the browser themes native controls for the shipped dark mode.",
		[]brandsurface.Tag{{Kind: brandsurface.KindName, Key: "color-scheme", Content: "light dark"}}, apply)
}

func fixStandaloneCapable(root string, apply bool) (Candidate, bool, error) {
	return injectMissingMetas(root, "standalone-capable",
		"Declare the web-app-capable metas so an installed PWA launches chrome-free.",
		[]brandsurface.Tag{
			{Kind: brandsurface.KindName, Key: "mobile-web-app-capable", Content: "yes"},
			{Kind: brandsurface.KindName, Key: "apple-mobile-web-app-capable", Content: "yes"},
		}, apply)
}

func fixThemeColorPresent(root string, apply bool) (Candidate, bool, error) {
	if !ruleFiresIsolated(root, "theme-color-present") {
		return Candidate{}, false, nil
	}
	content, ok := loadIndexHTML(root)
	if !ok {
		return Candidate{}, false, nil
	}
	h := parseHead(content, true)
	if len(h.metasByName("theme-color")) > 0 {
		return Candidate{}, false, nil // dark-variant gap — not self-contained
	}
	line := metaLine(brandsurface.Tag{Kind: brandsurface.KindName, Key: "theme-color", Content: defaultThemeColor(root)})
	updated := injectBeforeHeadClose(content, []string{line})
	cand := Candidate{
		FilePath:    indexHTMLRel,
		Description: "Add a theme-color so mobile browser chrome uses the brand color.",
		Before:      content,
		After:       updated,
	}
	if apply {
		if err := writeIndexHTML(root, updated); err != nil {
			return Candidate{}, false, err
		}
		cand.Applied = true
	}
	return cand, true, nil
}

// defaultThemeColor picks the most authoritative existing brand color for the
// chrome: manifest theme_color, then the light --color-primary token, then a
// neutral house default.
func defaultThemeColor(root string) string {
	c := newScanContext("", root)
	if _, obj, _, present := c.manifest(); present {
		if v, ok := obj["theme_color"].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if vars, ok := c.tokens(); ok {
		if p := strings.TrimSpace(vars["--color-primary"]); p != "" {
			return p
		}
	}
	return "#0f172a"
}

func fixSafeArea(root string, apply bool) (Candidate, bool, error) {
	if !ruleFiresIsolated(root, "ios-statusbar-safe-area") {
		return Candidate{}, false, nil
	}
	content, ok := loadIndexHTML(root)
	if !ok {
		return Candidate{}, false, nil
	}
	updated, changed := setMetaContent(content, brandsurface.KindName, statusBarStyleMeta, "default")
	if !changed {
		return Candidate{}, false, nil
	}
	cand := Candidate{FilePath: indexHTMLRel, Description: "Use the default iOS status bar and preserve existing viewport and safe-area layout.", Before: content, After: updated}
	if apply {
		if err := writeIndexHTML(root, updated); err != nil {
			return Candidate{}, false, err
		}
		cand.Applied = true
	}
	return cand, true, nil
}
