package presentation

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestLP_PRES_004_007_DisplayIsImmutableConfiguredContent(t *testing.T) {
	document := richDocument()
	document.Pages[2].Display.Blocks["hero"] = BlockDisplay{Note: "Your configured welcome", HeadingBreaks: []int{10}}
	root, err := Resolve(document, ResolveRequest{Route: "/"})
	if err != nil {
		t.Fatal(err)
	}
	detail, err := Resolve(document, ResolveRequest{Route: "/apps/aquila"})
	if err != nil {
		t.Fatal(err)
	}
	if root.Diagnostics.BlockDigest != detail.Diagnostics.BlockDigest || !reflect.DeepEqual(root.Page.Display, detail.Page.Display) {
		t.Fatal("root/detail display parity was lost")
	}
	root.Page.Display.Blocks["hero"] = BlockDisplay{Note: "Changed by a response consumer"}
	root.Page.Display.FixtureDisplay["workspace-demo"] = FixtureDisplay{Mark: "play"}
	again, err := Resolve(document, ResolveRequest{Route: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if again.Page.Display.Blocks["hero"].Note != "Your configured welcome" || again.Page.Display.FixtureDisplay["workspace-demo"].Mark != "letter-a" {
		t.Fatal("resolved display shares mutable backing state")
	}
	document.Pages[2].Display.Shell.BrandName = "Different configured brand"
	changed, err := Resolve(document, ResolveRequest{Route: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if changed.Diagnostics.BlockDigest == detail.Diagnostics.BlockDigest {
		t.Fatal("content digest omitted configured display copy")
	}
}

func TestLP_PRES_005_006_HeroCapacityIsIndependentOfSpotlightCap(t *testing.T) {
	appA := testApp("web-console", "aquila", "aquila-page", VisibilityPublic, PublicationPublished, true)
	appB := testApp("graphics-studio", "graphics-studio", "backdrop-page", VisibilityPublic, PublicationPublished, true)
	document := testDocument(appA, appB)
	hero := Block{ID: "bundle-hero", Kind: BlockBundleHero, Version: 1, Variant: "editorial", Content: BundleHeroContent{Title: "A configured suite", Description: "Two useful products", AccessibilityLabel: "Explore the suite", HeroItems: []HeroItem{
		{AppKey: appB.Key, VisualRef: "hero-art", ExhibitKind: "artwork", DetailLabel: "Design"},
		{AppKey: appA.Key, VisualRef: "hero-art", ExhibitKind: "screenshot", DetailLabel: "Work"},
	}, Actions: []Action{{Kind: ActionAnchor, Label: "Explore", AccessibleLabel: "Explore apps", Target: "#bundle-spotlights"}}}}
	document.Pages[0].Blocks = append([]Block{hero}, document.Pages[0].Blocks...)
	for _, cap := range []int{0, 1, 2, 10} {
		document.Bundle.MaxAppSlides = cap
		result, err := Resolve(document, ResolveRequest{Route: "/"})
		if err != nil {
			t.Fatal(err)
		}
		items := result.Page.Blocks[0].Content.(BundleHeroContent).HeroItems
		if len(items) != 2 || items[0].AppKey != appB.Key || items[1].AppKey != appA.Key {
			t.Fatalf("k=%d altered configured hero grouping/order: %#v", cap, items)
		}
		slides := result.Page.Blocks[1].Content.(AppSpotlightsContent).AppKeys
		want := cap
		if want > 2 {
			want = 2
		}
		if len(slides) != want || len(result.SelectedAppKeys) != want {
			t.Fatalf("k=%d produced %d app slides", cap, len(slides))
		}
		if len(result.Spotlights) != 2 || len(result.Page.Display.Apps) != 2 {
			t.Fatal("hero lost its typed profile or configured display resource")
		}
	}
}

func TestLP_PRES_007_012_DisplayProjectionDoesNotExposePrivateProfiles(t *testing.T) {
	document := richDocument()
	private := testApp("private-app", "private-app", "private-page", VisibilityPrivate, PublicationDraft, false)
	document.Apps = append(document.Apps, private)
	document.Bundle.AppOrder = append(document.Bundle.AppOrder, private.Key)
	document.Pages = append(document.Pages, testShellPage(private.PageID, "en", "Preserved private page", testAppBlocks(private)...))
	fixture := document.Fixtures[0]
	fixture.ID = "private-exhibit"
	document.Fixtures = append(document.Fixtures, fixture)
	display := &document.Pages[2].Display
	display.Apps[private.Key] = AppDisplay{FixtureRef: fixture.ID, Mark: "play", Tone: "sage", DetailLabel: "SECRET PRIVATE COPY"}
	display.FixtureDisplay[fixture.ID] = FixtureDisplay{Mark: "play", Avatar: "Hidden", Time: "Now", TabsLabel: "Secret tabs", TerminalLabel: "Secret terminal", MessagesLabel: "Secret messages"}
	display.Shell.HeaderAction = &Action{Kind: ActionDownload, Label: "PRIVATE DOWNLOAD", AccessibleLabel: "Private download", AppKey: private.Key}
	public, err := Resolve(document, ResolveRequest{Route: "/"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(public)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{private.Key, fixture.ID, "SECRET PRIVATE COPY", "PRIVATE DOWNLOAD", "Secret tabs"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("public display leaked %q", secret)
		}
	}
	preview, err := Resolve(document, ResolveRequest{Route: "/", PreviewRevision: "draft-1", PreviewAuthorized: true})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Mode != ModeSingleApp || preview.Diagnostics.BlockDigest != public.Diagnostics.BlockDigest {
		t.Fatal("draft root preview changed public membership/content")
	}
	privatePreview, err := Resolve(document, ResolveRequest{Route: "/apps/private-app", PreviewRevision: "draft-1", PreviewAuthorized: true})
	if err != nil || privatePreview.AppKey != private.Key || !privatePreview.Diagnostics.NoStore {
		t.Fatalf("explicit private app preview failed: %v", err)
	}
}

func TestLP_PRES_004_014_DisplayValidationRejectsUnrenderableConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Document)
		code   string
	}{
		{"missing shell copy", func(d *Document) { d.Pages[2].Display.Shell.SkipLabel = "" }, "must not be empty"},
		{"unknown mark", func(d *Document) { d.Pages[2].Display.Shell.BrandMark = "custom-jsx" }, "registered product mark"},
		{"absolute brand logo", func(d *Document) { d.Pages[2].Display.Shell.BrandLogo = "https://evil.example/logo.png" }, "same-origin asset path"},
		{"traversal footer logo", func(d *Document) { d.Pages[2].Display.Shell.FooterBrandLogo = "/public/../secret.png" }, "same-origin asset path"},
		{"unsafe header action", func(d *Document) {
			d.Pages[2].Display.Shell.HeaderAction = &Action{Kind: ActionOpen, Label: "Open", AccessibleLabel: "Open", Target: "javascript:alert(1)"}
		}, "safe"},
		{"unknown block", func(d *Document) { d.Pages[2].Display.Blocks["missing"] = BlockDisplay{Note: "Orphan"} }, "reference a block"},
		{"missing fixture display", func(d *Document) { delete(d.Pages[2].Display.FixtureDisplay, "workspace-demo") }, "requires configured display"},
		{"unsupported renderer variant", func(d *Document) { d.Pages[2].Blocks[0].Variant = "split" }, "does not draw this variant"},
		{"unsupported theme", func(d *Document) { d.Pages[2].Theme.Variant = "dark" }, "signal, studio, or night"},
		{"invalid heading offsets", func(d *Document) { d.Pages[2].Display.Blocks["hero"] = BlockDisplay{HeadingBreaks: []int{10, 2}} }, "strictly increasing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			document := richDocument()
			tt.change(&document)
			err := Validate(document)
			if err == nil || !strings.Contains(err.Error(), tt.code) {
				t.Fatalf("invalid display accepted or wrong error: %v", err)
			}
		})
	}
}

func TestLP_PRES_014_ConfiguredBrandLogosProjectUnchanged(t *testing.T) {
	app := testApp("web-console", "aquila", "aquila-page", VisibilityPublic, PublicationPublished, true)
	other := testApp("graphics-studio", "graphics-studio", "backdrop-page", VisibilityPublic, PublicationPublished, true)
	document := testDocument(app, other)
	bundleShell := &document.Pages[0].Display.Shell
	bundleShell.BrandLogo = "/public/logo.webp"
	bundleShell.BrandLogoAlt = "Vrooli"
	bundleShell.FooterBrandLogo = "/public/logo.webp"
	appShell := &document.Pages[2].Display.Shell
	appShell.BrandLogo = "/public/apps/aquila.png"
	appShell.BrandLogoAlt = "Aquila"
	appDisplay := document.Pages[0].Display.Apps[app.Key]
	appDisplay.Logo = "/public/apps/aquila.png"
	appDisplay.LogoAlt = "Aquila"
	document.Pages[0].Display.Apps[app.Key] = appDisplay
	if err := Validate(document); err != nil {
		t.Fatal(err)
	}
	root, err := Resolve(document, ResolveRequest{Route: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if root.Page.Display.Shell.BrandLogo != "/public/logo.webp" || root.Page.Display.Shell.BrandLogoAlt != "Vrooli" || root.Page.Display.Shell.FooterBrandLogo != "/public/logo.webp" {
		t.Fatalf("resolved bundle shell lost configured logos: %#v", root.Page.Display.Shell)
	}
	if got := root.Page.Display.Apps[app.Key]; got.Logo != "/public/apps/aquila.png" || got.LogoAlt != "Aquila" {
		t.Fatalf("resolved app lost configured logo: %#v", got)
	}
	detail, err := Resolve(document, ResolveRequest{Route: "/apps/aquila"})
	if err != nil {
		t.Fatal(err)
	}
	if detail.Page.Display.Shell.BrandLogo != "/public/apps/aquila.png" || detail.Page.Display.Shell.BrandLogoAlt != "Aquila" {
		t.Fatalf("resolved detail shell lost configured logo: %#v", detail.Page.Display.Shell)
	}
}

func TestLP_PRES_014_ReferencedAssetsRequireDisplayLabels(t *testing.T) {
	document := richDocument()
	delete(document.Pages[2].Display.AssetLabels, "hero-art")
	if !hasIssueCode(Validate(document), "missing_asset_display_label") {
		t.Fatal("Validate accepted a referenced asset without a display label")
	}
}
