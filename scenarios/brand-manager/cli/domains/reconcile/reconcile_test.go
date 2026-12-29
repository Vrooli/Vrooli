// Package reconcile resolves one scenario's declared brand without deleting, merging,
// or replacing an existing mark. The command previews changes unless explicitly applied.
package reconcile

import (
	"bytes"
	"context"

	"errors"

	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	assets "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assets"
	assetapi "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assets/assets_v1connect"
	assignments "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assignments"
	links "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assignments/assignments_v1connect"
	brands "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands"
	records "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands/brands_v1connect"
	styles "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles"
	styleapi "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles/styles_v1connect"
)

type fixture struct {
	records.BrandsServiceClient
	assetapi.AssetsServiceClient
	styleapi.StylesServiceClient
	links.AssignmentsServiceClient
	brands []*brands.Brand
	style  *styles.ContainerStyle
	status assignments.ScenarioStatus
	writes int
	mark   []byte
	fail   bool
}

func (f *fixture) run(t *testing.T, dir string, apply bool, from string) (report, error) {
	return (clients{f, f, f, f}).run(t.Context(), dir, apply, from)
}
func (f *fixture) GetScenarioStatus(_ context.Context, r *connect.Request[assignments.GetScenarioStatusRequest]) (*connect.Response[assignments.GetScenarioStatusResponse], error) {
	f.status.Scenario = r.Msg.ScenarioName
	return connect.NewResponse(&assignments.GetScenarioStatusResponse{Status: &f.status}), nil
}
func (f *fixture) ListBrands(context.Context, *connect.Request[brands.ListBrandsRequest]) (*connect.Response[brands.ListBrandsResponse], error) {
	return connect.NewResponse(&brands.ListBrandsResponse{Brands: f.brands}), nil
}
func (f *fixture) ListContainerStyles(context.Context, *connect.Request[styles.ListContainerStylesRequest]) (*connect.Response[styles.ListContainerStylesResponse], error) {
	var all []*styles.ContainerStyle
	if f.style != nil {
		all = append(all, f.style)
	}
	return connect.NewResponse(&styles.ListContainerStylesResponse{Styles: all}), nil
}
func (f *fixture) CreateContainerStyle(_ context.Context, r *connect.Request[styles.CreateContainerStyleRequest]) (*connect.Response[styles.CreateContainerStyleResponse], error) {
	f.writes++
	f.style = &styles.ContainerStyle{Id: "tile", Name: r.Msg.Name, BackgroundTop: r.Msg.BackgroundTop, BackgroundBottom: r.Msg.BackgroundBottom, MarkScale: r.Msg.MarkScale}
	return connect.NewResponse(&styles.CreateContainerStyleResponse{Style: f.style}), nil
}
func (f *fixture) CreateBrand(_ context.Context, r *connect.Request[brands.CreateBrandRequest]) (*connect.Response[brands.CreateBrandResponse], error) {
	f.writes++
	b := &brands.Brand{Id: "new", Slug: r.Msg.Slug, Name: r.Msg.Name, ContainerStyleId: r.Msg.ContainerStyleId, Version: 1}
	f.brands = append(f.brands, b)
	return connect.NewResponse(&brands.CreateBrandResponse{Brand: b}), nil
}
func (f *fixture) UploadAsset(_ context.Context, r *connect.Request[assets.UploadAssetRequest]) (*connect.Response[assets.UploadAssetResponse], error) {
	if f.fail {
		return nil, errors.New("upload failed")
	}
	f.writes++
	f.mark = r.Msg.Content
	return connect.NewResponse(&assets.UploadAssetResponse{Asset: &assets.Asset{Id: "mark", BrandId: r.Msg.BrandId}}), nil
}
func (f *fixture) UpdateBrand(_ context.Context, r *connect.Request[brands.UpdateBrandRequest]) (*connect.Response[brands.UpdateBrandResponse], error) {
	f.writes++
	b := f.brands[0]
	if r.Msg.ExpectedVersion != b.Version {
		return nil, errors.New("stale version")
	}
	returnValue := &brands.Brand{Id: b.Id, Slug: b.Slug, Name: b.Name, MarkAssetId: r.Msg.MarkAssetId, Version: b.Version + 1}
	f.brands[0] = returnValue
	return connect.NewResponse(&brands.UpdateBrandResponse{Brand: returnValue}), nil
}
func (f *fixture) AssignBrand(_ context.Context, r *connect.Request[assignments.AssignBrandRequest]) (*connect.Response[assignments.AssignBrandResponse], error) {
	f.writes++
	for _, b := range f.brands {
		if b.Id == r.Msg.BrandId {
			f.status = assignments.ScenarioStatus{HasBrand: true, BrandId: b.Id, BrandVersion: b.Version, Scenario: r.Msg.ScenarioName, Elements: r.Msg.Elements}
			return connect.NewResponse(&assignments.AssignBrandResponse{Assignment: &assignments.Assignment{ScenarioName: r.Msg.ScenarioName, BrandId: b.Id, BrandVersion: b.Version}}), nil
		}
	}
	return nil, errors.New("unknown brand")
}
func scenario(name string) string { return filepath.Join("..", "..", "..", "..", name) }
func TestNoochRecoveryAndRetry(t *testing.T) {
	f := &fixture{}
	dir := scenario("nutrition-planner")
	preview, err := f.run(t, dir, false, "")
	require.NoError(t, err)
	require.True(t, preview.Preview)
	require.Zero(t, f.writes)
	f.fail = true
	_, err = f.run(t, dir, true, "")
	require.ErrorContains(t, err, "upload failed")
	require.Len(t, f.brands, 1)
	require.False(t, f.status.HasBrand)
	f.fail = false
	result, err := f.run(t, dir, true, "")
	require.NoError(t, err)
	require.Equal(t, "new", result.Brand)
	require.Len(t, f.brands, 1)
	require.Equal(t, "Nooch", f.brands[0].Name)
	require.Equal(t, "nutrition-planner", f.brands[0].Slug)
	require.Equal(t, "#19372a", f.style.BackgroundTop)
	require.True(t, bytes.Contains(f.mark, []byte("<path")))
	require.False(t, bytes.Contains(f.mark, []byte("<rect")))
	require.Equal(t, int32(2), f.status.BrandVersion)
	writes := f.writes
	again, err := f.run(t, dir, true, "")
	require.NoError(t, err)
	require.Empty(t, again.Changes)
	require.Equal(t, writes, f.writes)
}
func TestAquilaKeepsOldBrandAndRequiresExplicitPriorAssignment(t *testing.T) {
	f := &fixture{brands: []*brands.Brand{{Id: "one", Version: 1, Slug: "web-console", Name: "Web Console"}, {Id: "two", Version: 8, Slug: "aquila", Name: "Aquila", MarkAssetId: "eagle"}}}
	f.status = assignments.ScenarioStatus{HasBrand: true, BrandId: "one", BrandVersion: 1, Elements: []string{"icons"}}
	dir := scenario("web-console")
	for _, from := range []string{"", "other"} {
		_, err := f.run(t, dir, true, from)
		require.Error(t, err)
		require.Zero(t, f.writes)
	}
	_, err := f.run(t, dir, true, "one")
	require.NoError(t, err)
	require.Equal(t, "two", f.status.BrandId)
	require.Equal(t, []string{"icons"}, f.status.Elements)
	require.Len(t, f.brands, 2)
	require.Equal(t, 1, f.writes)
	f.brands = append(f.brands, &brands.Brand{Id: "other", Slug: "aquila", Version: 1})
	_, err = f.run(t, dir, true, "")
	require.ErrorContains(t, err, "ambiguous")
	require.Equal(t, 1, f.writes)
}
func TestChangedLogoCannotBeImported(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".vrooli/service.json", ".vrooli/brand-seed.json", "ui/public/public/logo.svg"} {
		data, err := os.ReadFile(filepath.Join(scenario("nutrition-planner"), name))
		require.NoError(t, err)
		if filepath.Ext(name) == ".svg" {
			data = append(data, '!')
		}
		dest := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0700))
		require.NoError(t, os.WriteFile(dest, data, 0600))
	}
	f := &fixture{}
	_, err := f.run(t, dir, true, "")
	require.ErrorContains(t, err, "approved seed changed")
	require.Zero(t, f.writes)
}
