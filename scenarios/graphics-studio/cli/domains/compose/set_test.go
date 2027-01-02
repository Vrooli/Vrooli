package compose

import (
	"errors"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/graphics-studio/v1/compose"
	surfaces "github.com/vrooli/vrooli/packages/proto/gen/go/graphics-studio/v1/surfaces"
	"path/filepath"
	"testing"
)

func TestListingSetIsOrderedVersionBoundAndAtomic(t *testing.T) {
	first := picture{Shape: "tall", ID: "one", Version: "1.2", Image: "data:image/png;base64,AA==", Captions: map[string]string{"de": "Heute"}}
	second := first
	second.ID = "two"
	second.Captions = map[string]string{"de": "Morgen"}
	hidden := first
	hidden.Hidden = true
	d := listing{Pictures: []picture{{Shape: "tall", Image: "preview:example"}, hidden, second, first}, Look: "night"}
	targets := []*surfaces.Surface{{Id: "ios", Width: 64, Height: 128}, {Id: "play", Width: 80, Height: 120}}
	dir := filepath.Join(t.TempDir(), "set")
	var captions []string
	compose := func(r *v1.ComposeDeviceFrameRequest) ([]byte, error) {
		captions = append(captions, r.Caption)
		return r.BackdropPng, nil
	}
	require.ErrorContains(t, renderSet(d, "2.0", "de", targets, dir, compose), "another version")
	require.ErrorContains(t, renderSet(d, "1.2", "es", targets, dir, compose), "missing es")
	require.Error(t, renderSet(d, "1.2", "de", targets, dir, func(r *v1.ComposeDeviceFrameRequest) ([]byte, error) {
		if r.SurfaceId == "play" {
			return nil, errors.New("failed")
		}
		return r.BackdropPng, nil
	}))
	require.NoDirExists(t, dir)
	require.NoError(t, renderSet(d, "1.2", "de", targets, dir, compose))
	require.Equal(t, []string{"Morgen", "Heute", "Morgen", "Heute"}, captions)
	require.FileExists(t, filepath.Join(dir, "play-02.png"))
	require.ErrorContains(t, renderSet(d, "1.2", "de", targets, dir, compose), "new output")
}
