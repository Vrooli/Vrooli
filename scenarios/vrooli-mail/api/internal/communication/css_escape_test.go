package communication

import (
	"testing"
)

func TestInlineReferencesHandleCSSEscapesAndEntities(t *testing.T) {
	ids := map[string]bool{"logo@example.test": true}
	for name, tc := range map[string]struct {
		body  string
		valid bool
	}{
		"literal prose":                  {`<p>The literal example is cid:missing@example.test</p>`, true},
		"ordinary attribute":             {`<span title="cid:missing@example.test">example</span>`, true},
		"ordinary URL path":              {`<a href="https://example.test/cid:missing@example.test">example</a>`, true},
		"unresolved srcset":              {`<img srcset="https://example.test/a 1x, cid:missing@example.test 2x">`, false},
		"ordinary backslash":             {`<p>Path C:\work\notes</p>`, true},
		"literal reference":              {`<img src="cid:logo@example.test">`, true},
		"escaped scheme":                 {`<style>.x{background:url(\63 id:logo@example.test)}</style>`, true},
		"fully escaped scheme":           {`<style>.x{background:url(\63\69\64\3a logo@example.test)}</style>`, true},
		"escaped style attribute":        {`<span style="background:url(\63 id:logo@example.test)">x</span>`, true},
		"missing style attribute":        {`<span style="background:url(\63 id:missing@example.test)">x</span>`, false},
		"escaped and encoded identifier": {`<img src="cid&#58;logo%40example.test">`, true},
		"unresolved escaped scheme":      {`<style>.x{background:url(\63 id:missing@example.test)}</style>`, false},
		"unresolved literal":             {`<img src="cid:missing@example.test">`, false},
		"malformed reference":            {`<img src="cid:">`, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := InlineReferencesValid(tc.body, ids); got != tc.valid {
				t.Fatalf("valid=%v want=%v", got, tc.valid)
			}
		})
	}
}

func TestDecodeCSSEscapesHandlesBounds(t *testing.T) {
	for input, want := range map[string]string{`\63 id`: "cid", `\0 `: "\ufffd", `\110000 `: "\ufffd", "\\\r\nx": "x", `\z`: "z", "\\": "\ufffd"} {
		if got := decodeCSSEscapes(input); got != want {
			t.Errorf("%q => %q, want %q", input, got, want)
		}
	}
}

func TestSnapshotRejectsUnresolvedEscapedResource(t *testing.T) {
	s := exampleSnapshot()
	s.HTMLBody = `<style>.x{background:url(\63 id:missing@example.test)}</style>`
	if _, err := s.Digest(); err == nil {
		t.Fatal("unresolved CSS-escaped Content-ID accepted")
	}
	s.Attachments[0].Disposition = "inline"
	s.Attachments[0].ContentID = "missing@example.test"
	if _, err := s.Digest(); err != nil {
		t.Fatalf("valid CSS-escaped inline reference rejected: %v", err)
	}
}
