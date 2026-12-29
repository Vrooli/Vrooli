// Package reconcile resolves one scenario's declared brand without deleting, merging,
// or replacing an existing mark. The command previews changes unless explicitly applied.
package reconcile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	assets "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assets"
	assetapi "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assets/assets_v1connect"
	assignments "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assignments"
	links "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assignments/assignments_v1connect"
	brands "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands"
	records "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands/brands_v1connect"
	styles "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles"
	styleapi "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles/styles_v1connect"
)

type clients struct {
	brands      records.BrandsServiceClient
	assignments links.AssignmentsServiceClient
	assets      assetapi.AssetsServiceClient
	styles      styleapi.StylesServiceClient
}
type seed struct {
	Hash                      string `json:"logo_sha256"`
	Tile, Ground, Accent, Ink string
	MarkScale                 float64 `json:"mark_scale"`
}
type manifest struct {
	Service  struct{ Name, DisplayName, Description string }
	Branding struct{ Brand string }
}

var slug = regexp.MustCompile("^[a-z0-9][a-z0-9-]*$")
var hexColor = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

func Command(core *cliapp.ScenarioApp) cliapp.Command {
	const usage = "reconcile <scenario-directory> [--apply [--from <previous-brand-id>]]"
	return cliapp.Command{Name: "reconcile", Description: "Inspect or repair one declared brand and assignment while retaining prior brands", NeedsAPI: true, Usage: usage, Run: func(args []string) error {
		if len(args) != 1 && len(args) != 2 && len(args) != 4 || len(args) > 1 && args[1] != "--apply" || len(args) == 4 && (args[2] != "--from" || args[3] == "") {
			return errors.New(usage)
		}
		from := ""
		if len(args) == 4 {
			from = args[3]
		}
		http, base := cliapp.NewConnectHTTPClient(core)
		c := clients{records.NewBrandsServiceClient(http, base), links.NewAssignmentsServiceClient(http, base), assetapi.NewAssetsServiceClient(http, base), styleapi.NewStylesServiceClient(http, base)}
		report, err := c.run(context.Background(), args[0], len(args) > 1, from)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	}}
}

type report struct {
	App      string   `json:"app"`
	Slug     string   `json:"slug"`
	Brand    string   `json:"brand_id,omitempty"`
	Previous string   `json:"previous_brand_id,omitempty"`
	Changes  []string `json:"changes"`
	Preview  bool     `json:"preview"`
}

func (c clients) run(ctx context.Context, dir string, apply bool, from string) (report, error) {
	r := report{Preview: !apply, Changes: []string{}}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return r, err
	}
	defer root.Close()
	raw, err := root.ReadFile(".vrooli/service.json")
	if err != nil {
		return r, err
	}
	var doc manifest
	if err = json.Unmarshal(raw, &doc); err != nil {
		return r, err
	}
	r.App, r.Slug = doc.Service.Name, doc.Branding.Brand
	if !slug.MatchString(r.App) || !slug.MatchString(r.Slug) || strings.TrimSpace(doc.Service.DisplayName) == "" {
		return r, errors.New("expected a declared scenario name, displayName and brand slug")
	}
	status, err := c.assignments.GetScenarioStatus(ctx, connect.NewRequest(&assignments.GetScenarioStatusRequest{ScenarioName: r.App}))
	if err != nil {
		return r, err
	}
	previous := status.Msg.Status
	if previous == nil || previous.Scenario != r.App || previous.HasBrand != (previous.BrandId != "") {
		return r, errors.New("invalid assignment status")
	}
	r.Previous = previous.BrandId
	var selected *brands.Brand
	for offset := int32(0); ; {
		page, err := c.brands.ListBrands(ctx, connect.NewRequest(&brands.ListBrandsRequest{Limit: 500, Offset: offset}))
		if err != nil {
			return r, err
		}
		for _, b := range page.Msg.Brands {
			if b.Slug != r.Slug {
				continue
			}
			if selected != nil || b.Id == "" || b.Version <= 0 {
				return r, fmt.Errorf("ambiguous or invalid brand slug %q", r.Slug)
			}
			selected = b
			r.Brand = b.Id
		}
		if len(page.Msg.Brands) < 500 {
			break
		}
		offset += 500
	}
	if from != "" && from != r.Previous {
		return r, fmt.Errorf("assignment changed, expected %q", from)
	}
	if apply && r.Previous != "" && r.Previous != r.Brand && from != r.Previous {
		return r, fmt.Errorf("review assignment %s before replacing it with --from %s", r.Previous, r.Previous)
	}
	if selected == nil || selected.MarkAssetId == "" {
		if selected != nil && selected.Name != doc.Service.DisplayName {
			return r, errors.New("the empty brand has another display name, review it before importing a mark")
		}
		spec, mark, err := loadSeed(root)
		if err != nil {
			return r, err
		}
		if selected == nil {
			r.Changes = append(r.Changes, "Create the declared brand")
		}
		r.Changes = append(r.Changes, "Import the reviewed web mark")
		if apply {
			selected, err = c.importMark(ctx, doc, spec, mark, selected)
			if err != nil {
				return r, err
			}
			r.Brand = selected.Id
		}
	}
	if selected == nil || r.Previous != r.Brand || previous.BrandVersion != selected.Version || selected.MarkAssetId == "" {
		r.Changes = append(r.Changes, "Pin the scenario to the declared brand version")
		if apply {
			result, err := c.assignments.AssignBrand(ctx, connect.NewRequest(&assignments.AssignBrandRequest{BrandId: r.Brand, ScenarioName: r.App, Elements: previous.Elements}))
			if err != nil {
				return r, err
			}
			a := result.Msg.Assignment
			if a == nil || a.ScenarioName != r.App || a.BrandId != r.Brand || a.BrandVersion != selected.Version {
				return r, errors.New("could not verify the new assignment")
			}
		}
	}
	return r, nil
}

// The local seed identifies a reviewed source by digest. Strip its existing
// background before applying the same container to differently shaped targets.
func loadSeed(root *os.Root) (seed, []byte, error) {
	var s seed
	raw, err := root.ReadFile(".vrooli/brand-seed.json")
	if err != nil {
		return s, nil, fmt.Errorf("missing mark needs a reviewed .vrooli/brand-seed.json: %w", err)
	}
	if err = json.Unmarshal(raw, &s); err != nil {
		return s, nil, err
	}
	logo, err := root.ReadFile("ui/public/public/logo.svg")
	if err != nil {
		return s, nil, err
	}
	if s.Hash != fmt.Sprintf("%x", sha256.Sum256(logo)) || s.Tile == "" || bytes.Count(logo, []byte(s.Tile)) != 1 || !hexColor.MatchString(s.Ground) || !hexColor.MatchString(s.Ink) || !hexColor.MatchString(s.Accent) || s.MarkScale <= 0 || s.MarkScale > 1 {
		return s, nil, errors.New("the logo or its approved seed changed, review the source mark")
	}
	return s, bytes.Replace(logo, []byte(s.Tile), nil, 1), nil
}

func (c clients) importMark(ctx context.Context, doc manifest, s seed, mark []byte, b *brands.Brand) (*brands.Brand, error) {
	styleID := b.GetContainerStyleId()
	if styleID == "" {
		name := doc.Branding.Brand + "-web"
		all, err := c.styles.ListContainerStyles(ctx, connect.NewRequest(&styles.ListContainerStylesRequest{}))
		if err != nil {
			return nil, err
		}
		for _, style := range all.Msg.Styles {
			if style.Name == name {
				if style.BackgroundTop != s.Ground || style.BackgroundBottom != s.Ground || style.MarkScale != s.MarkScale {
					return nil, errors.New("the named style has different settings")
				}
				styleID = style.Id
			}
		}
		if styleID == "" {
			made, err := c.styles.CreateContainerStyle(ctx, connect.NewRequest(&styles.CreateContainerStyleRequest{Name: name, Shape: "rounded_square", CornerRatio: .21875, BackgroundKind: "solid", BackgroundTop: s.Ground, BackgroundBottom: s.Ground, AccentColor: s.Accent, MarkScale: s.MarkScale, MaskableScale: .4, SmallMarkThresholdPx: 32}))
			if err != nil {
				return nil, err
			}
			styleID = made.Msg.Style.GetId()
			if styleID == "" {
				return nil, errors.New("missing container style ID")
			}
		}
	}
	if b == nil {
		created, err := c.brands.CreateBrand(ctx, connect.NewRequest(&brands.CreateBrandRequest{Slug: doc.Branding.Brand, Name: doc.Service.DisplayName, Description: doc.Service.Description, Identity: &brands.Identity{DisplayName: doc.Service.DisplayName}, Colors: &brands.Colors{Primary: s.Ground, Background: s.Ink, Accent: s.Accent, Text: s.Ground}, ContainerStyleId: styleID}))
		if err != nil {
			return nil, err
		}
		b = created.Msg.Brand
		if b.GetId() == "" || b.GetVersion() <= 0 || b.GetSlug() != doc.Branding.Brand {
			return nil, errors.New("missing created brand")
		}
	}
	upload, err := c.assets.UploadAsset(ctx, connect.NewRequest(&assets.UploadAssetRequest{BrandId: b.Id, Filename: fmt.Sprintf("mark-%x.svg", sha256.Sum256(mark)), MimeType: "image/svg+xml", Content: mark}))
	if err != nil {
		return nil, err
	}
	asset := upload.Msg.Asset
	if asset.GetId() == "" || asset.GetBrandId() != b.Id {
		return nil, errors.New("could not verify the mark owner")
	}
	updated, err := c.brands.UpdateBrand(ctx, connect.NewRequest(&brands.UpdateBrandRequest{Id: b.Id, ExpectedVersion: b.Version, MarkAssetId: asset.Id, ContainerStyleId: styleID}))
	if err != nil {
		return nil, err
	}
	next := updated.Msg.Brand
	if next.GetId() != b.Id || next.GetVersion() <= b.Version || next.GetMarkAssetId() != asset.Id {
		return nil, errors.New("could not verify the saved mark")
	}
	return next, nil
}
