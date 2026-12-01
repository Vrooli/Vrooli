package storymodule

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

var (
	specimenAliasRE = regexp.MustCompile(`^\s*(?:export\s+)?const\s+[A-Za-z_$][\w$]*\s*(?::[^=]+)?=\s*([A-Za-z_$][\w$]*)\s*;?\s*$`)
	specimenSpaceRE = regexp.MustCompile(`\s+`)
	jsxParenOpenRE  = regexp.MustCompile(`\(\s*<`)
	jsxParenCloseRE = regexp.MustCompile(`>\s*\)`)
)

// BodyIdentity identifies a story.tsx specimen by what its code does
// rather than what its export is called: aliases are followed, the specimen's
// own name, comments, whitespace, and parentheses around JSX are erased, and the components it renders
// that the file declares are included. Two exports with the same identity render
// the same thing.
func (m Module) BodyIdentity(export string) string {
	for depth := 0; depth < 8; depth++ {
		declaration, local := m.declarations[export]
		if !local {
			return ""
		}
		alias := specimenAliasRE.FindStringSubmatch(declaration)
		if alias == nil {
			break
		}
		if _, known := m.declarations[alias[1]]; !known {
			break
		}
		export = alias[1]
	}
	var body strings.Builder
	self := regexp.MustCompile(`\b` + regexp.QuoteMeta(export) + `\b`)
	for index, declaration := range m.ReachableDeclarations(export) {
		text := StripComments(declaration)
		text = strings.TrimPrefix(strings.TrimSpace(text), "export ")
		if index == 0 {
			text = self.ReplaceAllLiteralString(text, "@self")
		}
		text = specimenSpaceRE.ReplaceAllString(strings.TrimSpace(text), " ")
		text = strings.TrimSuffix(jsxParenCloseRE.ReplaceAllString(jsxParenOpenRE.ReplaceAllString(text, "<"), ">"), ";")
		body.WriteString(text)
		body.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(body.String()))
	return "body:" + hex.EncodeToString(sum[:8])
}
