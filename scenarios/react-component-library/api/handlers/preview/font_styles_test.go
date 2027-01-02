package preview

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	designfonts "github.com/vrooli/design-fonts"
)

func writeFontKit(t *testing.T, repo, id, family string) {
	t.Helper()
	path := filepath.Join(repo, "templates", "design", "demo", "adapters", "react-vite-tailwind", "tokens.css")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(":root {\n  --rcl-font-sans-id: "+id+";\n  --rcl-font-sans-family: \""+family+"\";\n}\n"), 0o644))
}

func TestRegistryFontCSSEmbedsSharedRegistryBytesOffline(t *testing.T) {
	repo := t.TempDir()
	writeFontKit(t, repo, "archivo", "Archivo")

	css, err := registryFontCSS(repo, "demo")
	require.NoError(t, err)
	require.NotContains(t, css, "https:")
	require.Regexp(t, regexp.MustCompile(`src:url\(data:font/ttf;base64,([A-Za-z0-9+/=]+)\)`), css)

	matches := regexp.MustCompile(`src:url\(data:font/ttf;base64,([A-Za-z0-9+/=]+)\)`).FindStringSubmatch(css)
	require.Len(t, matches, 2)
	actual, err := base64.StdEncoding.DecodeString(matches[1])
	require.NoError(t, err)
	registry, err := designfonts.Default()
	require.NoError(t, err)
	expected, err := registry.Resolve("archivo")
	require.NoError(t, err)
	require.Equal(t, expected.Bytes, actual)
}

func TestRegistryFontCSSFailsForUnknownIDAndRequestedFamilyMismatch(t *testing.T) {
	repo := t.TempDir()
	writeFontKit(t, repo, "not-in-registry", "Archivo")
	_, err := registryFontCSS(repo, "demo")
	require.ErrorContains(t, err, "design_fonts_unknown_id: not-in-registry")

	writeFontKit(t, repo, "archivo", "Substitute Sans")
	_, err = registryFontCSS(repo, "demo")
	require.ErrorContains(t, err, `design_fonts_family_mismatch: archivo requested="Archivo" embedded="Substitute Sans"`)
}

func TestDefaultRCLKitUsesRegistryFontInPreviewCSS(t *testing.T) {
	repo := filepath.Join("..", "..", "..", "..", "..")
	css, err := previewDesignSystemCSS(repo, defaultPreviewKit)
	require.NoError(t, err)
	require.Contains(t, css, `@font-face{font-family:"Archivo";src:url(data:font/ttf;base64,`)
	require.Contains(t, css, `--rcl-font-sans-id: archivo`)
	require.Contains(t, css, `--font-sans: "Archivo"`)
	require.NotContains(t, css, `@font-face{font-family:"Archivo";src:url(https:`)
}

func TestPreviewCSSFailsOnUnknownKitFontInsteadOfFallingBack(t *testing.T) {
	repo := t.TempDir()
	base := filepath.Join(repo, "templates", "design", "_base")
	adapter := filepath.Join(repo, "templates", "design", "demo", "adapters", "react-vite-tailwind")
	require.NoError(t, os.MkdirAll(base, 0o755))
	require.NoError(t, os.MkdirAll(adapter, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "tokens.css"), []byte(":root {}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(adapter, "tokens.css"), []byte(":root { --rcl-font-sans-id: absent; --rcl-font-sans-family: \"Archivo\"; }\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(adapter, "preview-utilities.css"), []byte(".utility{}\n"), 0o644))
	previewCSSCache = struct {
		sync.Mutex
		key      string
		modified string
		css      string
	}{}

	_, err := previewDesignSystemCSS(repo, "demo")
	require.ErrorContains(t, err, "design_fonts_unknown_id: absent")
}
