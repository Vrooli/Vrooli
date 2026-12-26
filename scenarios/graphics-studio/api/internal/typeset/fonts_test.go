package typeset

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	designfonts "github.com/vrooli/design-fonts"
)

func TestPosterFontFaceUsesOfflineRegistryBytes(t *testing.T) {
	fonts, err := NewFonts()
	require.NoError(t, err)

	face, err := fonts.Resolve("archivo")
	require.NoError(t, err)
	registry, err := designfonts.Default()
	require.NoError(t, err)
	resolved, err := registry.Resolve("archivo")
	require.NoError(t, err)

	require.Equal(t, "Archivo", face.Family)
	require.Contains(t, face.Roles, "display")
	require.Contains(t, face.CSS, `font-family:"Archivo"`)
	require.Contains(t, face.CSS, "data:font/ttf;base64,")
	require.NotContains(t, face.CSS, "https://")
	dataURL := strings.Split(strings.Split(face.CSS, "data:font/ttf;base64,")[1], ")")[0]
	decoded, err := base64.StdEncoding.DecodeString(dataURL)
	require.NoError(t, err)
	require.Equal(t, resolved.Bytes, decoded)
}

func TestPosterFontFaceNamesUnknownID(t *testing.T) {
	fonts, err := NewFonts()
	require.NoError(t, err)
	_, err = fonts.Resolve("missing-poster-font")
	require.ErrorContains(t, err, "design_fonts_unknown_id: missing-poster-font")
}

func TestPosterFontRendererFamilyMismatchNamesRequest(t *testing.T) {
	fonts, err := NewFonts()
	require.NoError(t, err)
	err = fonts.VerifyRenderedFamily("archivo", "Substitute Sans")
	require.ErrorContains(t, err, `design_fonts_family_mismatch: archivo requested="Archivo" embedded="Substitute Sans"`)
}
