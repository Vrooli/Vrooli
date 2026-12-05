// Package storymodule reads a story.tsx well enough to answer what its
// specimens draw: which top-level declarations an export reaches, which story
// args it reads, whether it wraps the component in page chrome, and what its
// code is independent of its name. It reads text, not types, so every answer is
// conservative where the text is ambiguous. The story gates and the draft-publish
// preflight share it, so neither can accept a specimen the other rejects.
package storymodule

import (
	"regexp"
	"slices"
	"strings"
)

// ChromeHelpers are the helper components story.tsx files use to dress a
// specimen in page chrome: a titled panel, a labelled frame, a caption row. A
// fixture is the component itself, so a specimen that renders one of these around
// the component is a scene, and scenes belong to the In Context tab. The list is
// deliberately short. A helper declared in the story.tsx counts only when its own
// body renders chrome content (a heading, paragraph, or caption), because a
// helper that merely forwards props to the component (a `Live` or `Specimen` that
// supplies a required host) is not chrome. A helper imported by name, such as the
// shared PreviewShowcase harness, counts as declared.
var ChromeHelpers = []string{"Showcase", "PreviewShowcase", "Specimen", "Rig", "Example", "Frame", "Live"}

var (
	commentRE    = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)
	identifierRE = regexp.MustCompile(`[A-Za-z_$][\w$]*`)
)

var (
	topLevelDeclarationRE = regexp.MustCompile(`(?m)^(?:export\s+)?(?:async\s+)?(?:function\*?|const|let|var)\s+([A-Za-z_$][\w$]*)`)
	jsxComponentTagRE     = regexp.MustCompile(`<([A-Z][\w$]*)[\s/>.]`)
	namedImportRE         = regexp.MustCompile(`import\s*(?:type\s*)?\{([^}]*)\}\s*from`)
	chromeContentRE       = regexp.MustCompile(`<(?:h[1-6]|p|figcaption|caption|legend|strong|small|header)[\s>]`)
)

// Module is the structure of a story.tsx the detector needs: its
// top-level declarations (each holding the source text up to the next one) and
// the names it imports.
type Module struct {
	declarations map[string]string
	imported     map[string]bool
}

// Parse reads a story.tsx source.
func Parse(source string) Module {
	matches := topLevelDeclarationRE.FindAllStringSubmatchIndex(source, -1)
	module := Module{declarations: make(map[string]string, len(matches)), imported: map[string]bool{}}
	for index, match := range matches {
		end := len(source)
		if index+1 < len(matches) {
			end = matches[index+1][0]
		}
		module.declarations[source[match[2]:match[3]]] = source[match[0]:end]
	}
	for _, match := range namedImportRE.FindAllStringSubmatch(source, -1) {
		for _, item := range strings.Split(match[1], ",") {
			if parts := strings.Fields(item); len(parts) > 0 {
				module.imported[parts[len(parts)-1]] = true
			}
		}
	}
	return module
}

// ChromeHelperAround returns the chrome helper the specimen export renders,
// directly or through other components declared in the same story.tsx, or "".
func (m Module) ChromeHelperAround(export string) string {
	visited := map[string]bool{}
	var visit func(name string) string
	visit = func(name string) string {
		if visited[name] {
			return ""
		}
		visited[name] = true
		for _, match := range jsxComponentTagRE.FindAllStringSubmatch(m.declarations[name], -1) {
			tag := match[1]
			declaration, local := m.declarations[tag]
			if slices.Contains(ChromeHelpers, tag) && (m.imported[tag] || (local && chromeContentRE.MatchString(declaration))) {
				return tag
			}
			if local {
				if helper := visit(tag); helper != "" {
					return helper
				}
			}
		}
		return ""
	}
	return visit(export)
}

// ReachableDeclarations is the source of the specimen export and of every
// declaration in the story.tsx it refers to, transitively, in discovery order.
func (m Module) ReachableDeclarations(export string) []string {
	visited := map[string]bool{}
	var parts []string
	var visit func(name string)
	visit = func(name string) {
		declaration, local := m.declarations[name]
		if visited[name] || !local {
			return
		}
		visited[name] = true
		parts = append(parts, declaration)
		for _, reference := range identifierRE.FindAllString(declaration, -1) {
			visit(reference)
		}
	}
	visit(export)
	return parts
}

// ReachableSource is ReachableDeclarations as one text: what a host element has
// to appear in.
func (m Module) ReachableSource(export string) string {
	return strings.Join(m.ReachableDeclarations(export), "\n")
}

// Declared reports whether the module declares name at the top level.
func (m Module) Declared(name string) bool {
	_, declared := m.declarations[name]
	return declared
}

// StripComments removes block and line comments, so a name or a read that only
// a comment mentions is not counted.
func StripComments(source string) string { return commentRE.ReplaceAllString(source, "") }
