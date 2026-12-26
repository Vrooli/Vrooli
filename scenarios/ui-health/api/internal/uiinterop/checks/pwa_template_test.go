package checks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ui-health/internal/uiinterop"
)

func TestReactViteTemplatePassesPWANativeReadinessRules(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", "..", "templates", "scenarios", "react-vite"))
	ctx := uiinterop.CheckContext{ScenarioRoot: root, TechStack: []string{"React"}, ScenarioName: "react-vite-template"}
	for _, tc := range []struct {
		name  string
		check uiinterop.CheckFunc
	}{
		{"manifest install fields", checkPWAManifestInstallFields},
		{"launch scope", checkPWALaunchScope},
		{"service worker offline shell", checkPWAServiceWorkerOffline},
		{"optional platform fields", checkPWAOptionalPlatformFields},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := tc.check(ctx)
			if result.Skipped {
				t.Fatalf("rule skipped: %s", result.SkipReason)
			}
			if !result.Passed {
				t.Fatalf("rule failed: %s (%v)", result.Message, result.Violations)
			}
		})
	}
}

func TestPWAOptionalPlatformFieldsValidateDeclaredCapabilities(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "ui/public/shortcut.png", "png")
	writeTestFile(t, root, "ui/public/site.webmanifest", `{
		"scope": ".",
		"shortcuts": [{
			"name": "Open",
			"url": ".",
			"icons": [{ "src": "shortcut.png", "sizes": "96x96", "type": "image/png" }]
		}],
		"share_target": {
			"action": ".",
			"method": "POST",
			"enctype": "multipart/form-data",
			"params": { "title": "title", "text": "text" }
		},
		"protocol_handlers": [{ "protocol": "web+demo", "url": "./open?value=%s" }],
		"file_handlers": [{ "action": ".", "accept": { "text/plain": [".txt"] } }],
		"related_applications": [{ "platform": "webapp", "url": "." }],
		"display_override": ["standalone"],
		"launch_handler": { "client_mode": "navigate-existing" }
	}`)

	result := checkPWAOptionalPlatformFields(uiinterop.CheckContext{ScenarioRoot: root, TechStack: []string{"React"}})
	if result.Skipped {
		t.Fatalf("rule skipped: %s", result.SkipReason)
	}
	if !result.Passed {
		t.Fatalf("rule failed: %s (%v)", result.Message, result.Violations)
	}
}

func TestPWAOptionalPlatformFieldsRejectMalformedDeclaredCapabilities(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "ui/public/site.webmanifest", `{
		"scope": "/app/",
		"shortcuts": [{ "name": "", "url": "http://localhost:5173/open" }],
		"share_target": { "action": "http://localhost:5173/share", "method": "PATCH", "enctype": "application/json", "params": {} },
		"protocol_handlers": [{ "protocol": "mailto", "url": "./open" }],
		"file_handlers": [{ "action": "http://localhost:5173/file", "accept": {} }],
		"related_applications": [{ "url": "http://localhost:5173/app" }],
		"display_override": ["teleport"],
		"launch_handler": { "client_mode": "clone-existing" }
	}`)

	result := checkPWAOptionalPlatformFields(uiinterop.CheckContext{ScenarioRoot: root, TechStack: []string{"React"}})
	if result.Skipped {
		t.Fatalf("rule skipped: %s", result.SkipReason)
	}
	if result.Passed {
		t.Fatalf("expected malformed optional platform fields to fail")
	}
	for _, want := range []string{"shortcut", "share_target", "protocol handler", "file handler", "related application", "display_override", "launch_handler"} {
		if !pwaViolationsContain(result.Violations, want) {
			t.Fatalf("expected violation containing %q, got %#v", want, result.Violations)
		}
	}
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(abs), err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func pwaViolationsContain(violations []uiinterop.Violation, needle string) bool {
	for _, violation := range violations {
		haystack := strings.ToLower(violation.Title + " " + violation.Description + " " + violation.Recommendation)
		if strings.Contains(haystack, strings.ToLower(needle)) {
			return true
		}
	}
	return false
}

func TestReactViteTemplateUsesProxySafePWAURLs(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", "..", "templates", "scenarios", "react-vite"))
	for _, tc := range []struct {
		rel       string
		forbidden []string
		required  []string
	}{
		{
			rel: "ui/index.html",
			// Head links are relative under public/: /public/ from the host root
			// (the Access bypass prefix) and under the prefix behind a proxy.
			forbidden: []string{`href="/site.webmanifest"`, `href="/public/site.webmanifest"`, `href="/public/apple-touch-icon.png"`, `href="/public/logo.svg"`},
			required:  []string{`href="public/site.webmanifest"`, `href="public/apple-touch-icon.png"`, `href="public/logo.svg"`, "viewport-fit=cover"},
		},
		{
			rel:       "ui/src/main.tsx",
			forbidden: []string{`register("/sw.js")`},
			required:  []string{`register("sw.js")`},
		},
		{
			rel:       "ui/public/sw.js",
			forbidden: []string{`"/"`, `"/site.webmanifest"`, `"/public/site.webmanifest"`},
			required:  []string{`"./"`, `"./public/site.webmanifest"`},
		},
	} {
		t.Run(tc.rel, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(tc.rel)))
			if err != nil {
				t.Fatalf("read %s: %v", tc.rel, err)
			}
			content := string(data)
			for _, forbidden := range tc.forbidden {
				if strings.Contains(content, forbidden) {
					t.Fatalf("%s contains proxy-unsafe %q", tc.rel, forbidden)
				}
			}
			for _, required := range tc.required {
				if !strings.Contains(content, required) {
					t.Fatalf("%s missing %q", tc.rel, required)
				}
			}
		})
	}
}

// A manifest served under /public/ must reach the app root: "../" does, while
// "." scopes the installed app to the asset folder.
func TestPWALaunchScopeRequiresAppRootFromPublicManifest(t *testing.T) {
	for _, tc := range []struct {
		scope  string
		passes bool
	}{{"../", true}, {".", false}, {"/", true}} {
		root := t.TempDir()
		writeTestFile(t, root, "ui/index.html", `<link rel="manifest" href="public/site.webmanifest">`)
		writeTestFile(t, root, "ui/public/public/site.webmanifest", `{"start_url":"`+tc.scope+`","scope":"`+tc.scope+`"}`)
		result := checkPWALaunchScope(uiinterop.CheckContext{ScenarioRoot: root, TechStack: []string{"React"}})
		if result.Skipped {
			t.Fatalf("scope %q: manifest linked from index.html was not found: %s", tc.scope, result.SkipReason)
		}
		if result.Passed != tc.passes {
			t.Fatalf("scope %q: passed=%v, want %v (%v)", tc.scope, result.Passed, tc.passes, result.Violations)
		}
	}
}

func TestPhoneLaunchRejectsBrowserControls(t *testing.T) {
	for _, fields := range []string{`"display":"minimal-ui"`, `"display":"browser"`, `"display":"standalone","display_override":["minimal-ui","standalone"]`, `"display":"fullscreen","display_override":["browser"]`} {
		root := t.TempDir()
		writeTestFile(t, root, "ui/public/site.webmanifest", "{"+fields+"}")
		result := checkPWAManifestInstallFields(uiinterop.CheckContext{ScenarioRoot: root})
		found := false
		for _, v := range result.Violations {
			if v.Title == "Install display is not standalone" || v.Title == "Browser controls in display_override" {
				found = true
			}
		}
		if !found {
			t.Errorf("no browser controls finding for %s: %v", fields, result.Violations)
		}
	}
}
