package presentation

import (
	"testing"
)

func TestCustomFontLoadedFiresWhenUnloaded(t *testing.T) {
	root := fullyBrandedScenario(t)
	writeFile(t, root, "ui/src/design-tokens.css", `:root {
  --color-background: #ffffff;
  --color-surface: #f1f5f9;
  --color-foreground: #0f172a;
  --color-primary: #1d4ed8;
  --color-primary-foreground: #ffffff;
  --color-accent: #0e7490;
  --font-sans: Inter, sans-serif;
}`)
	f := mustFire(t, root, "custom-font-loaded")
	fams, _ := f.Evidence["unloaded_families"].([]string)
	if len(fams) != 1 || fams[0] != "inter" {
		t.Fatalf("expected [inter], got %+v", f.Evidence)
	}
	if f.Severity != SeverityInfo {
		t.Fatalf("severity = %q, want info", f.Severity)
	}
	if f.AutofixAvailable {
		t.Fatal("custom-font-loaded must be detect-only")
	}
}

func TestCustomFontLoadedSilentForSystemStack(t *testing.T) {
	root := fullyBrandedScenario(t) // fixture uses a system-ui stack
	mustNotFire(t, root, "custom-font-loaded")
}

func TestCustomFontLoadedSilentWhenFontFaceLoads(t *testing.T) {
	root := fullyBrandedScenario(t)
	writeFile(t, root, "ui/src/design-tokens.css", `:root { --font-sans: Inter, sans-serif; }`)
	writeFile(t, root, "ui/src/fonts.css", `@font-face { font-family: "Inter"; src: url(/fonts/inter.woff2) format("woff2"); }`)
	mustNotFire(t, root, "custom-font-loaded")
}

func TestCustomFontLoadedSilentWhenGoogleFontsLinked(t *testing.T) {
	root := fullyBrandedScenario(t)
	writeFile(t, root, "ui/src/design-tokens.css", `:root { --font-sans: Inter, sans-serif; }`)
	html := injectBeforeHeadCloseRaw(compliantIndexHTML, `<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter" />`)
	writeFile(t, root, "ui/index.html", html)
	mustNotFire(t, root, "custom-font-loaded")
}

func TestCustomFontLoadedSilentWhenFontFileBundled(t *testing.T) {
	root := fullyBrandedScenario(t)
	writeFile(t, root, "ui/src/design-tokens.css", `:root { --font-sans: Inter, sans-serif; }`)
	writeFile(t, root, "ui/public/fonts/inter.woff2", "FONTBYTES")
	mustNotFire(t, root, "custom-font-loaded")
}

func TestReducedMotionFiresWhenMotionUnaccommodated(t *testing.T) {
	root := fullyBrandedScenario(t)
	writeFile(t, root, "ui/src/app.css", `/* brand-manager:primary */ .fade { transition: opacity 200ms ease; }`)
	f := mustFire(t, root, "reduced-motion-support")
	if f.Severity != SeverityInfo {
		t.Fatalf("severity = %q, want info", f.Severity)
	}
}

func TestReducedMotionSilentWithoutMotion(t *testing.T) {
	root := fullyBrandedScenario(t) // app.css has no transitions/animations
	mustNotFire(t, root, "reduced-motion-support")
}

func TestReducedMotionSilentWhenAccommodated(t *testing.T) {
	root := fullyBrandedScenario(t)
	writeFile(t, root, "ui/src/app.css", `.fade { transition: opacity 200ms ease; }
@media (prefers-reduced-motion: reduce) { .fade { transition: none; } }`)
	mustNotFire(t, root, "reduced-motion-support")
}

func TestReducedMotionFixerRoundTrip(t *testing.T) {
	root := fullyBrandedScenario(t)
	writeFile(t, root, "ui/src/app.css", `.fade { transition: opacity 200ms ease; }`)
	assertRoundTrip(t, root, "reduced-motion-support")
}

func TestReducedMotionFixerUnavailableWithoutTokensFile(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".vrooli/service.json", `{"service":{"name":"x","displayName":"X","description":"A real x."}}`)
	writeFile(t, root, "ui/index.html", `<!doctype html><html><head><title>X</title></head></html>`)
	writeFile(t, root, "ui/src/app.css", `.fade { transition: opacity 200ms ease; }`)
	f := mustFire(t, root, "reduced-motion-support")
	if f.AutofixAvailable {
		t.Fatal("reduced-motion fixer must not advertise when there is no design-tokens.css to append to")
	}
}
