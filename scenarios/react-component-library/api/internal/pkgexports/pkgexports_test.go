package pkgexports

import (
	"encoding/json"
	"testing"
)

func TestResolve(t *testing.T) {
	apiBase := json.RawMessage(`{
	  ".": {"import": "./dist/index.js", "types": "./dist/index.d.ts"},
	  "./notifications": {"import": "./dist/client/notification-preferences.js", "types": "./x.d.ts"},
	  "./notifications/react": {"import": "./dist/client/notification-preferences-react.js"},
	  "./schemas/*": "./schemas/*",
	  "./internal": null
	}`)
	for _, tc := range []struct {
		name    string
		exports json.RawMessage
		subpath string
		want    string
		ok      bool
	}{
		{"root of a table", apiBase, ".", "./dist/index.js", true},
		{"a named subpath", apiBase, "./notifications", "./dist/client/notification-preferences.js", true},
		{"the longer sibling is its own key", apiBase, "./notifications/react", "./dist/client/notification-preferences-react.js", true},
		{"wildcard", apiBase, "./schemas/token.json", "./schemas/token.json", true},
		{"unexported subpath", apiBase, "./server", "", false},
		{"explicitly closed subpath", apiBase, "./internal", "", false},
		{"string shorthand is the root", json.RawMessage(`"./index.js"`), ".", "./index.js", true},
		{"string shorthand has no subpaths", json.RawMessage(`"./index.js"`), "./x", "", false},
		{"conditional shorthand is the root", json.RawMessage(`{"browser": "./b.js", "default": "./d.js"}`), ".", "./b.js", true},
		{"browser outranks import", json.RawMessage(`{".": {"import": "./i.js", "browser": "./b.js"}}`), ".", "./b.js", true},
		{"nested conditions", json.RawMessage(`{".": {"import": {"default": "./deep.js"}}}`), ".", "./deep.js", true},
		{"no exports", nil, ".", "", false},
		{"null exports", json.RawMessage(`null`), ".", "", false},
	} {
		got, ok := Resolve(tc.exports, tc.subpath)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: Resolve(%s) = %q, %v; want %q, %v", tc.name, tc.subpath, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCleanKeepsTargetsInsideThePackage(t *testing.T) {
	if got, ok := Clean("./dist/a.js"); !ok || got != "dist/a.js" {
		t.Errorf("Clean(./dist/a.js) = %q, %v", got, ok)
	}
	for _, bad := range []string{"", "../x.js", "/abs.js", "./a/../../b.js"} {
		if _, ok := Clean(bad); ok {
			t.Errorf("Clean(%q) must refuse", bad)
		}
	}
}
