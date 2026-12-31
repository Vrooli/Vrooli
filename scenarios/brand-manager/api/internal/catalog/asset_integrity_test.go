package catalog

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTruncatedPNGHasNoUsableArtwork(t *testing.T) {
	root := seed(t, t.TempDir(), `<link rel="apple-touch-icon" href="brand.png"><meta property="og:image" content="/brand.png"><meta property="og:title" content="Milk"><meta property="og:description" content="Recipes">`)
	file := filepath.Join(root, "ui/public/brand.png")
	writePNG(t, file, 32, 32)
	app, err := Inspect("demo", root, Policy{})
	require.NoError(t, err)
	require.Equal(t, "own", app.Kind)
	require.Equal(t, 1, app.OG)
	// Keep the complete header. Only a decoder that reads the pixels sees the failure.
	require.NoError(t, os.Truncate(file, 33))
	app, err = Inspect("demo", root, Policy{})
	require.NoError(t, err)
	require.Equal(t, "broken", app.Kind)
	require.Empty(t, app.Icon)
	require.Zero(t, app.OG)
	require.False(t, app.Answers["link"].Fixable)
}

func TestPreviewCannotUseHeaderOnlyArtwork(t *testing.T) {
	for name, body := range map[string]string{"bad.ico": "\x00\x00\x01\x00\x01\x00invalid icon data here", "bad.webp": "RIFF0000WEBPbroken", "bad.svg": "<svg></svg>"} {
		t.Run(name, func(t *testing.T) {
			root := seed(t, t.TempDir(), `<link rel="icon" href="`+name+`">`)
			write(t, root, "ui/public/"+name, []byte(body))
			app, err := Inspect("demo", root, Policy{})
			require.NoError(t, err)
			require.Equal(t, "broken", app.Kind)
			require.Empty(t, app.Icon)
		})
	}
}

func TestLegacyTargetsRequireUsableManifestAndCompletePNG(t *testing.T) {
	root := t.TempDir()
	seedCompliantWebPublic(t, root)
	base := filepath.Join(root, "ui/public/public")
	require.NoError(t, os.Truncate(filepath.Join(base, "favicon-16.png"), 33))
	for _, body := range []string{"", "{", "{}", `{"icons":[{"src":"https://example.com/icon.png"}]}`, `{"icons":[{"src":"gone.png"}]}`} {
		write(t, base, "site.webmanifest", []byte(body))
		issues := targetProblems(t, root)
		require.Contains(t, issues, "favicon-16.png")
		require.Contains(t, issues, "site.webmanifest")
	}
}

func TestTabVisibilityByTheme(t *testing.T) {
	const light = `<link rel="icon" href="black.svg" media="(prefers-color-scheme: light)">`
	const dark = `<link rel="icon" href="white.svg" media="(prefers-color-scheme: dark)">`
	for _, tc := range []struct{ label, html, kind, reason string }{
		{"both themes", light + dark, "", "Visible"},
		{"missing dark theme", light, "w", "dark"},
		{"default SVG paint", `<link rel="icon" href="black.svg">`, "w", "dark"},
		{"unmeasurable style", `<link rel="icon" href="style.svg">`, "q", "visually"},
		{"broken alternate", `<link rel="icon" href="black.svg" data-dark-icon="gone.svg">`, "w", "dark"},
		{"delivered switch", `<link rel="icon" href="black.svg" data-dark-icon="white.svg">`, "", "Visible"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			root := seed(t, t.TempDir(), tc.html)
			write(t, root, "ui/public/black.svg", []byte(`<svg><path d="M0 0h16v16z"/></svg>`))
			write(t, root, "ui/public/white.svg", []byte(`<svg><path fill="white" d="M0 0h16v16z"/></svg>`))
			write(t, root, "ui/public/style.svg", []byte(`<svg><style>path {fill:var(--brand)}</style><path d="M0 0h16v16z"/></svg>`))
			app, err := Inspect("demo", root, Policy{})
			require.NoError(t, err)
			require.Equal(t, tc.kind, app.Answers["tab"].Kind)
			require.Contains(t, app.Answers["tab"].Text, tc.reason)
		})
	}
}

func TestDeclaredTargetsFollowProfileApplicability(t *testing.T) {
	root := t.TempDir()
	declare := func(id string) {
		write(t, root, ".vrooli/service.json", []byte(`{"branding":{"brand":"sample","targets":["`+id+`"]}}`))
	}
	declare("electron-v1")
	require.Empty(t, targetProblems(t, root))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "platforms/electron"), 0755))
	require.Contains(t, targetProblems(t, root), "icon-16x16.png")
	declare("web-pubilc-v1")
	require.Contains(t, targetProblems(t, root), "unknown target profile")
}

// The delivered icon sets for Aquila and Mizar include a transparent white
// SVG and smaller PNG fallbacks. Either can be picked by a browser.
func TestLegibleFallbackDoesNotHideWhiteSVG(t *testing.T) {
	const svg = `<link rel="icon" type="image/svg+xml" href="public/logo.svg">`
	const png = `<link rel="icon" type="image/png" sizes="32x32" href="public/favicon-32.png">`
	for _, html := range []string{svg + png, png + svg} {
		root := seed(t, t.TempDir(), html)
		write(t, root, "ui/public/public/logo.svg", []byte(`<svg><path fill="#ffffff" d="M0 0h16v16z"/></svg>`))
		writePNG(t, filepath.Join(root, "ui/public/public/favicon-32.png"), 32, 32)
		app, err := Inspect("demo", root, Policy{})
		require.NoError(t, err)
		tab := app.Answers["tab"]
		require.Equal(t, "w", tab.Kind)
		require.Equal(t, "ui/public/public/logo.svg", tab.FilePath)
		require.Contains(t, tab.Text, "light")
	}
}

func TestTransparentPlaceholderCannotSupplyIconOrShareImage(t *testing.T) {
	root := seed(t, t.TempDir(), `<link rel="icon" href="invisible.png"><meta property="og:image" content="invisible.png"><meta property="og:title" content="Menu"><meta property="og:description" content="Recipes">`)
	var blank bytes.Buffer
	require.NoError(t, png.Encode(&blank, image.NewNRGBA(image.Rect(0, 0, 32, 32))))
	write(t, root, "ui/public/invisible.png", blank.Bytes())
	app, err := Inspect("demo", root, Policy{})
	require.NoError(t, err)
	require.Equal(t, "broken", app.Kind)
	require.Zero(t, app.OG)
}

func TestDesktopIconContainerBounds(t *testing.T) {
	dir := t.TempDir()
	writePNG(t, filepath.Join(dir, "icon.png"), 32, 32)
	data, err := os.ReadFile(filepath.Join(dir, "icon.png"))
	require.NoError(t, err)
	ico := make([]byte, 22)
	ico[2], ico[4], ico[6], ico[7], ico[18] = 1, 1, 32, 32, 22
	binary.LittleEndian.PutUint32(ico[14:], uint32(len(data)))
	ico = append(ico, data...)
	require.Equal(t, decodedIcon, inspectICO(ico))
	require.Equal(t, invalidIcon, inspectICO(ico[:len(ico)-1]))
	mac := append([]byte("icns....icp5...."), data...)
	binary.BigEndian.PutUint32(mac[4:], uint32(len(mac)))
	binary.BigEndian.PutUint32(mac[12:], uint32(len(data)+8))
	require.Equal(t, decodedIcon, inspectICNS(mac))
	require.Equal(t, invalidIcon, inspectICNS(mac[:len(mac)-1]))
	binary.BigEndian.PutUint32(mac[12:], 0)
	require.Equal(t, invalidIcon, inspectICNS(mac))
}

func TestComplexSVGPaintRequiresVisualReview(t *testing.T) {
	for _, mark := range []string{
		`<rect fill="black" width="16" height="16"/><rect fill="white" width="16" height="16"/>`,
		`<path fill="#41878c" opacity="0" d="M0 0h16v16z"/>`,
		`<defs><linearGradient id="a"><stop stop-color="white"/></linearGradient></defs><path fill="url(#a)" d="M0 0h16v16z"/>`,
		`<path fill="none" d="M0 0h16v16z"/>`,
	} {
		root := seed(t, t.TempDir(), `<link rel="icon" href="menu.svg">`)
		write(t, root, "ui/public/menu.svg", []byte("<svg>"+mark+"</svg>"))
		app, err := Inspect("demo", root, Policy{Stop: true, Outside: []string{"demo"}})
		require.NoError(t, err)
		require.Equal(t, "q", app.Answers["tab"].Kind, mark)
		require.Contains(t, app.Answers["tab"].Text, "visually")
	}
}
