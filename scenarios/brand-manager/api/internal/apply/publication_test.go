package apply_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brand-manager/internal/apply"
	"brand-manager/internal/apply/mocks"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/repo-contract-go/brandlock"
)

func TestAssignmentFailureRestoresAllFiles(t *testing.T) {
	dir := t.TempDir()
	css := filepath.Join(dir, "reader/ui/src/styles/brand.css")
	require.NoError(t, os.MkdirAll(filepath.Dir(css), 0755))
	require.NoError(t, os.WriteFile(css, []byte("/* original */"), 0644))
	brands, assets, recorder, _ := newDeps(t)
	brands.Seed(fullBrand("studio", 1))
	ws := apply.NewFSWorkspace(dir)
	failure := errors.New("assignment conflict")
	recorder.RecordErr = failure
	svc := apply.NewService(brands, assets, recorder, ws, nil, nil, nil)
	_, err := svc.Apply(context.Background(), apply.Request{Scenario: "reader", BrandID: "studio"})
	require.ErrorIs(t, err, failure)
	data, err := os.ReadFile(css)
	require.NoError(t, err)
	require.Equal(t, "/* original */", string(data))
	require.NoFileExists(t, filepath.Join(dir, "reader/ui/public/manifest.json"))
	require.Empty(t, recorder.Recorded())
}

type concurrentRelease struct {
	fakeRenderer
	workspace *mocks.FakeWorkspace
}

func (r concurrentRelease) Rasterize(ctx context.Context, svg []byte, width, height int, bg string) ([]byte, error) {
	r.workspace.SeedFile("reader", brandlock.Path, []byte("new release"))
	return r.fakeRenderer.Rasterize(ctx, svg, width, height, bg)
}

func TestReleaseArrivingDuringRenderStopsWholeConnectPlan(t *testing.T) {
	brands, assets, recorder, ws := newDeps(t)
	brand := fullBrand("studio", 1)
	brand.MarkAssetID = "mark"
	brands.Seed(brand)
	assets.SeedByID("mark", apply.AssetContent{Bytes: []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 80"><path fill="#ffffff" d="M10 10H90V70H10Z"/></svg>`)})
	ws.SeedScenario("reader")
	ws.SeedFile("reader", ".vrooli/service.json", []byte(`{"branding":{"brand":"studio","targets":["web-public-v1"]}}`))
	svc := apply.NewService(brands, assets, recorder, ws, concurrentRelease{workspace: ws}, nil, nil)
	_, err := svc.Apply(context.Background(), apply.Request{Scenario: "reader", BrandID: "studio"})
	require.ErrorIs(t, err, apply.ErrChanged)
	require.Equal(t, "new release", string(ws.Written("reader", brandlock.Path)))
	require.Nil(t, ws.Written("reader", "ui/public/public/favicon-32.png"))
	require.Nil(t, ws.Written("reader", "ui/src/styles/brand.css"))
	require.Empty(t, recorder.Recorded())
}

func TestConnectSubsetKeepsOtherStylesOnRetry(t *testing.T) {
	brands, assets, recorder, ws := newDeps(t)
	brands.Seed(fullBrand("studio", 1))
	ws.SeedScenario("reader")
	const css = "ui/src/styles/brand.css"
	ws.SeedFile("reader", css, []byte(".page { margin: 0 }"))
	svc := apply.NewService(brands, assets, recorder, ws, nil, nil, nil)
	for _, element := range []string{"typography", "colors", "typography", "typography"} {
		_, err := svc.Apply(context.Background(), apply.Request{Scenario: "reader", BrandID: "studio", Elements: []string{element}})
		require.NoError(t, err)
	}
	styles := string(ws.Written("reader", css))
	require.Contains(t, styles, ".page { margin: 0 }")
	require.Contains(t, styles, "--brand-primary: #112233")
	require.Equal(t, 1, strings.Count(styles, "--brand-heading-font: Inter"))
}

func TestInvalidManifestNeverDiscardsExistingAppData(t *testing.T) {
	for _, data := range []string{"null", `{"app":`} {
		brands, assets, recorder, ws := newDeps(t)
		brands.Seed(fullBrand("studio", 1))
		ws.SeedScenario("reader")
		ws.SeedFile("reader", "ui/public/manifest.json", []byte(data))
		svc := apply.NewService(brands, assets, recorder, ws, nil, nil, nil)
		req := apply.Request{Scenario: "reader", BrandID: "studio"}
		_, err := svc.Preview(context.Background(), req)
		require.ErrorContains(t, err, "manifest.json")
		_, err = svc.Apply(context.Background(), req)
		require.ErrorContains(t, err, "manifest.json")
		require.Equal(t, data, string(ws.Written("reader", "ui/public/manifest.json")))
		require.Nil(t, ws.Written("reader", "ui/src/styles/brand.css"))
		require.Empty(t, recorder.Recorded())
	}
}
