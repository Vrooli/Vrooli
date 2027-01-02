package catalog

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Pillow 9.5 generated the testdata files independently of Image Tools. Each is
// a solid 32 px teal (#41878c) swatch saved with its default ICO / ICNS writer.
// The DIB variant used sizes=[(16,16)] and bitmap_format="bmp".
func swatch(t *testing.T, file string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", file))
	require.NoError(t, err)
	return raw
}

func corruptLastFrame(t *testing.T, raw []byte) []byte {
	t.Helper()
	// Leave all lengths, the directory and each PNG header intact.
	bad := bytes.Clone(raw)
	i := bytes.LastIndex(bad, []byte("IDAT"))
	require.Positive(t, i)
	bad[i+4] ^= 0xff
	return bad
}

func TestContainerPayloadsRequireReadableImages(t *testing.T) {
	for _, name := range []string{"swatch.ico", "swatch.icns"} {
		t.Run(name, func(t *testing.T) {
			raw := swatch(t, name)
			read := inspectICO
			if name == "swatch.icns" {
				read = inspectICNS
			}
			require.Equal(t, decodedIcon, read(raw))
			require.Equal(t, invalidIcon, read(corruptLastFrame(t, raw)))
		})
	}
}

func TestIconWithCorruptLastFrameIsNeverClear(t *testing.T) {
	root := seed(t, t.TempDir(), `<link rel="icon" href="menu.ico">`)
	raw := swatch(t, "swatch.ico")
	write(t, root, "ui/public/menu.ico", raw)
	app, err := Inspect("demo", root, Policy{})
	require.NoError(t, err)
	require.Empty(t, app.Answers["icon"].Kind)
	require.Equal(t, "q", app.Answers["tab"].Kind)
	write(t, root, "ui/public/menu.ico", corruptLastFrame(t, raw))
	app, err = Inspect("demo", root, Policy{})
	require.NoError(t, err)
	require.Equal(t, "w", app.Answers["icon"].Kind)
	require.Equal(t, "q", app.Answers["tab"].Kind)
	require.Empty(t, app.Tab)
}

func TestBitmapBoundsAccountForRawPixels(t *testing.T) {
	raw := swatch(t, "swatch-bitmap.ico")
	require.Equal(t, decodedIcon, inspectICO(raw))
	truncated := raw[:len(raw)-4]
	binary.LittleEndian.PutUint32(truncated[14:], uint32(len(truncated)-22))
	require.Equal(t, invalidIcon, inspectICO(truncated))
}

func TestDesktopIconReviewIsNotABlockingFailure(t *testing.T) {
	root := seed(t, t.TempDir(), `<link rel="icon" href="menu.svg">`)
	write(t, root, "ui/public/menu.svg", []byte(`<svg><path fill="#41878c" d="M0 0h12v12z"/></svg>`))
	write(t, root, ".vrooli/service.json", []byte(`{"branding":{"brand":"demo","targets":["electron-v1"]}}`))
	dir := filepath.Join(root, "platforms/electron/assets")
	require.NoError(t, os.MkdirAll(dir, 0755))
	for _, edge := range []int{16, 32, 48, 128, 256, 512, 1024} {
		writePNG(t, filepath.Join(dir, fmt.Sprintf("icon-%dx%d.png", edge, edge)), edge, edge)
	}
	writePNG(t, filepath.Join(dir, "icon.png"), 512, 512)
	write(t, dir, "icon.ico", swatch(t, "swatch.ico"))
	policy := Policy{Stop: true, Outside: []string{"demo"}}
	check := func(data []byte, wantKind string) {
		write(t, dir, "icon.icns", data)
		app, err := Inspect("demo", root, policy)
		require.NoError(t, err)
		require.Equal(t, wantKind, app.Answers["icon"].Kind, app.Answers["icon"].Text)
	}
	raw := swatch(t, "swatch.icns")
	check(raw, "")
	// Classic ICN# stores a 32x32 monochrome bitmap and mask.
	legacy := append([]byte("icns\x00\x00\x01\x10ICN#\x00\x00\x01\x08"), bytes.Repeat([]byte{255}, 256)...)
	check(legacy, "q")
	check(corruptLastFrame(t, raw), "b")
}

func TestCorruptIconBesideReadableFallbackNeverClearsTab(t *testing.T) {
	root := seed(t, t.TempDir(), `<link rel="icon" href="menu.ico"><link rel="icon" href="fallback.png">`)
	write(t, root, "ui/public/menu.ico", corruptLastFrame(t, swatch(t, "swatch.ico")))
	writePNG(t, filepath.Join(root, "ui/public/fallback.png"), 32, 32)
	app, err := Inspect("demo", root, Policy{})
	require.NoError(t, err)
	require.Equal(t, "w", app.Answers["icon"].Kind)
	require.Equal(t, "q", app.Answers["tab"].Kind)
}

func TestUnsupportedBitmapRequestsReviewInsteadOfBlocking(t *testing.T) {
	root := seed(t, t.TempDir(), `<link rel="icon" href="menu.ico">`)
	raw := swatch(t, "swatch-bitmap.ico")
	// Classic mask-based DIB with no alpha, opaque AND mask.
	for i := 22 + 40 + 3; i < len(raw); i += 4 {
		raw[i] = 0
	}
	raw = append(raw, make([]byte, 16*4)...)
	binary.LittleEndian.PutUint32(raw[14:], uint32(len(raw)-22))
	write(t, root, "ui/public/menu.ico", raw)
	app, err := Inspect("demo", root, Policy{Stop: true, Outside: []string{"demo"}})
	require.NoError(t, err)
	require.Equal(t, "q", app.Answers["icon"].Kind)
	require.Contains(t, app.Answers["icon"].Text, "menu.ico")
	require.Equal(t, "q", app.Answers["tab"].Kind)
}
