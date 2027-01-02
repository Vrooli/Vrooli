package rules

import "testing"

func TestAssertionsExcludeRegExpContentsButKeepExpressions(t *testing.T) {
	for _, test := range []struct {
		name, code                              string
		assertions, anyAssertions, suppressions int
	}{
		{"text matcher", `screen.getByText(/What stays as it is:/)`, 0, 0, 0},
		{"escaped slash and class", `const re = /path\/to[/] as any/i; const n = value as number`, 1, 0, 0},
		{"division", `const n = amount / (value as number) / scale`, 1, 0, 0},
		{"division after template", "const n = `x` / (value as number) / scale", 1, 0, 0},
		{"after pattern", `get(/as any/) as any // @ts-ignore`, 1, 1, 1},
		{"malformed pattern", "test(/line\nvalue as number", 1, 0, 0},
		{"escaped newline", "test(/line\\\nvalue as number/)", 1, 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			tokens, comments := scanTypeScript(test.code)
			if countTypeAssertions(tokens) != test.assertions || countAnyAssertions(tokens) != test.anyAssertions || countBareTSSuppressions(comments) != test.suppressions {
				t.Fatalf("unexpected classification of %q: types=%d any=%d suppressions=%d", test.code, countTypeAssertions(tokens), countAnyAssertions(tokens), countBareTSSuppressions(comments))
			}
		})
	}
}
