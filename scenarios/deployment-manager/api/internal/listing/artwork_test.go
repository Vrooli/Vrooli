package listing

import (
	"github.com/stretchr/testify/require"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestAppliedIconIsReadThroughAndNeverSavedInTheListing(t *testing.T) {
	root := t.TempDir()
	require.Empty(t, ReadArtwork(root))
	dir := filepath.Join(root, "ui/public/public")
	require.NoError(t, os.MkdirAll(dir, 0700))
	write := func(c color.Color) {
		icon := image.NewRGBA(image.Rect(0, 0, 512, 512))
		draw.Draw(icon, icon.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		file, err := os.Create(filepath.Join(dir, "icon-512.png"))
		require.NoError(t, err)
		require.NoError(t, png.Encode(file, icon))
		require.NoError(t, file.Close())
	}
	write(color.RGBA{R: 45, G: 33, B: 90, A: 255})
	one := ReadArtwork(root)
	require.NotEmpty(t, one.Icon)
	require.Regexp(t, "^#[0-9A-F]{6}$", one.Colors[0])
	write(color.RGBA{R: 8, G: 40, B: 25, A: 255})
	two := ReadArtwork(root)
	require.NotEqual(t, one.Icon, two.Icon)
	require.NotEqual(t, one.Colors, two.Colors)
}

func TestPosterSwatchesRetainDarkTilesAndUseOpaqueLettering(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 512, 512))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{25, 55, 42, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(104, 104, 204, 204), image.NewUniform(color.RGBA{247, 244, 238, 255}), image.Point{}, draw.Src)
	require.Equal(t, []string{"#19372A", "#F7F4EE", "#FFDA60"}, iconArtwork(img, nil).Colors)
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{240, 120, 60, 255}), image.Point{}, draw.Src)
	require.Equal(t, "#502814", iconArtwork(img, nil).Colors[0])
}

func TestDesktopSourcePrecedesWebEvenWhenRejected(t *testing.T) {
	root := t.TempDir()
	write := func(path string, flat bool) {
		path = filepath.Join(root, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		f, err := os.Create(path)
		require.NoError(t, err)
		img := image.NewRGBA(image.Rect(0, 0, 512, 512))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{Y: 120}), image.Point{}, draw.Src)
		if !flat {
			draw.Draw(img, image.Rect(10, 10, 80, 80), image.White, image.Point{}, draw.Src)
		}
		require.NoError(t, png.Encode(f, img))
		require.NoError(t, f.Close())
	}
	write("ui/public/public/icon-512.png", false)
	require.Equal(t, "web", ReadArtwork(root).Desktop)
	const path = "platforms/electron/assets/icon.png"
	write(path, true)
	got := ReadArtwork(root)
	require.NotEmpty(t, got.Icon)
	require.Empty(t, got.DesktopIcon)
	require.Equal(t, "invalid", got.Desktop)
	write(path, false)
	got = ReadArtwork(root)
	require.Equal(t, "dedicated", got.Desktop)
	require.NotEmpty(t, got.DesktopIcon)
}
