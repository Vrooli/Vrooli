package components

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	authoringconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componentauthoring/componentauthoring_v1connect"
	componentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components"
	componentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components/components_v1connect"

	"github.com/vrooli/cli-core/cliapp"
	cliapptest "github.com/vrooli/cli-core/cliapptest"

	clitest "github.com/vrooli/cli-core/cliapptest"
)

func TestPatchVersion(t *testing.T) {
	require.Equal(t, "1.2.4", patchVersion("1.2.3"))
	require.Equal(t, "1.2.3-draft", patchVersion("1.2.3-draft"))
}

func TestMigrationDependencyRankUsesSourceLayer(t *testing.T) {
	for _, test := range []struct {
		path string
		rank int
	}{
		{path: "foundations/Tokens/versions/1.0.0/Tokens.tsx", rank: 1},
		{path: "hooks/useLocale/versions/1.0.0/useLocale.ts", rank: 2},
		{path: "services/ToastManager/versions/1.0.0/ToastManager.tsx", rank: 3},
		{path: "primitives/Icon/versions/1.0.0/Icon.tsx", rank: 4},
		{path: "components/Button/versions/1.0.0/Button.tsx", rank: 5},
	} {
		t.Run(test.path, func(t *testing.T) {
			component := &componentsv1.Component{SourcePath: test.path}
			require.Equal(t, test.rank, migrationDependencyRank(component))
		})
	}
}

// componentsService is a hand-written ComponentsServiceHandler used as a fake
// API behind the Connect mux. Mirrors the notes-domain test stub shape.
type componentsService struct {
	retireReq         *componentsv1.RetireComponentRequest
	retireResp        *componentsv1.RetireComponentResponse
	mu                sync.Mutex
	listResp          *componentsv1.ListComponentsResponse
	getResp           *componentsv1.GetComponentResponse
	indexResp         *componentsv1.IndexComponentsResponse
	contentGetResp    *componentsv1.GetComponentContentResponse
	contentSetResp    *componentsv1.UpdateComponentContentResponse
	contentDeleteResp *componentsv1.DeleteComponentContentResponse
	storyGenerateResp *componentsv1.GenerateComponentStoriesResponse
	initResp          *componentsv1.InitializeComponentResponse
	ingestResp        *componentsv1.IngestComponentResponse
	versionResp       *componentsv1.CreateComponentVersionResponse
	beginResp         *componentsv1.BeginComponentVersionResponse
	checkResp         *componentsv1.CheckComponentVersionResponse
	checkErr          error
	checkReqs         []*componentsv1.CheckComponentVersionRequest
	publishResp       *componentsv1.PublishComponentVersionResponse
	manifestResp      *componentsv1.UpdateComponentManifestResponse
	storiesResp       *componentsv1.ListComponentStoriesResponse
	styleFitResp      *componentsv1.ValidateStyleFitResponse
	listErr           error
	getErr            error
	indexErr          error
	contentGetErr     error
	contentSetErr     error
	initErr           error
	ingestErr         error
	versionErr        error
	manifestErr       error
	storiesErr        error
	styleFitErr       error
	listReqs          []*componentsv1.ListComponentsRequest
	getReqs           []string
	contentSetReqs    []*componentsv1.UpdateComponentContentRequest
	contentDeleteReqs []*componentsv1.DeleteComponentContentRequest
	storyGenerateReqs []*componentsv1.GenerateComponentStoriesRequest
	initReqs          []*componentsv1.InitializeComponentRequest
	ingestReqs        []*componentsv1.IngestComponentRequest
	versionReqs       []*componentsv1.CreateComponentVersionRequest
	manifestReqs      []*componentsv1.UpdateComponentManifestRequest
	storiesReqs       []*componentsv1.ListComponentStoriesRequest
	styleFitReqs      []*componentsv1.ValidateStyleFitRequest
}

func (s *componentsService) IngestComponent(_ context.Context, req *connect.Request[componentsv1.IngestComponentRequest]) (*connect.Response[componentsv1.IngestComponentResponse], error) {
	s.mu.Lock()
	s.ingestReqs = append(s.ingestReqs, req.Msg)
	s.mu.Unlock()
	if s.ingestErr != nil {
		return nil, s.ingestErr
	}
	if s.ingestResp == nil {
		s.ingestResp = &componentsv1.IngestComponentResponse{Component: sampleComponent()}
	}
	return connect.NewResponse(s.ingestResp), nil
}

func (s *componentsService) ListComponents(_ context.Context, req *connect.Request[componentsv1.ListComponentsRequest]) (*connect.Response[componentsv1.ListComponentsResponse], error) {
	s.mu.Lock()
	s.listReqs = append(s.listReqs, req.Msg)
	s.mu.Unlock()
	if s.listErr != nil {
		return nil, s.listErr
	}
	if s.listResp == nil {
		s.listResp = &componentsv1.ListComponentsResponse{}
	}
	return connect.NewResponse(s.listResp), nil
}

func (s *componentsService) GetComponent(_ context.Context, req *connect.Request[componentsv1.GetComponentRequest]) (*connect.Response[componentsv1.GetComponentResponse], error) {
	s.mu.Lock()
	s.getReqs = append(s.getReqs, req.Msg.Id)
	s.mu.Unlock()
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.getResp == nil {
		s.getResp = &componentsv1.GetComponentResponse{}
	}
	return connect.NewResponse(s.getResp), nil
}

func (s *componentsService) GetComponentByLibraryId(_ context.Context, _ *connect.Request[componentsv1.GetComponentByLibraryIdRequest]) (*connect.Response[componentsv1.GetComponentByLibraryIdResponse], error) {
	return connect.NewResponse(&componentsv1.GetComponentByLibraryIdResponse{}), nil
}

func (s *componentsService) IndexComponents(_ context.Context, _ *connect.Request[componentsv1.IndexComponentsRequest]) (*connect.Response[componentsv1.IndexComponentsResponse], error) {
	if s.indexErr != nil {
		return nil, s.indexErr
	}
	if s.indexResp == nil {
		s.indexResp = &componentsv1.IndexComponentsResponse{}
	}
	return connect.NewResponse(s.indexResp), nil
}

func (s *componentsService) GetComponentContent(_ context.Context, _ *connect.Request[componentsv1.GetComponentContentRequest]) (*connect.Response[componentsv1.GetComponentContentResponse], error) {
	if s.contentGetErr != nil {
		return nil, s.contentGetErr
	}
	if s.contentGetResp == nil {
		s.contentGetResp = &componentsv1.GetComponentContentResponse{}
	}
	return connect.NewResponse(s.contentGetResp), nil
}

func (s *componentsService) DeleteComponentContent(_ context.Context, req *connect.Request[componentsv1.DeleteComponentContentRequest]) (*connect.Response[componentsv1.DeleteComponentContentResponse], error) {
	s.contentDeleteReqs = append(s.contentDeleteReqs, req.Msg)
	if s.contentDeleteResp == nil {
		s.contentDeleteResp = &componentsv1.DeleteComponentContentResponse{}
	}
	return connect.NewResponse(s.contentDeleteResp), nil
}

func (s *componentsService) GenerateComponentStories(_ context.Context, req *connect.Request[componentsv1.GenerateComponentStoriesRequest]) (*connect.Response[componentsv1.GenerateComponentStoriesResponse], error) {
	s.storyGenerateReqs = append(s.storyGenerateReqs, req.Msg)
	if s.storyGenerateResp == nil {
		s.storyGenerateResp = &componentsv1.GenerateComponentStoriesResponse{ComponentId: req.Msg.ComponentId, Version: "1.0.1-draft.1", StoryCount: 4, SourcePath: "components/Button/versions/1.0.1-draft.1/story.json"}
	}
	return connect.NewResponse(s.storyGenerateResp), nil
}

func (s *componentsService) UpdateComponentContent(_ context.Context, req *connect.Request[componentsv1.UpdateComponentContentRequest]) (*connect.Response[componentsv1.UpdateComponentContentResponse], error) {
	s.mu.Lock()
	s.contentSetReqs = append(s.contentSetReqs, req.Msg)
	s.mu.Unlock()
	if s.contentSetErr != nil {
		return nil, s.contentSetErr
	}
	if s.contentSetResp == nil {
		s.contentSetResp = &componentsv1.UpdateComponentContentResponse{}
	}
	return connect.NewResponse(s.contentSetResp), nil
}

func (s *componentsService) InitializeComponent(_ context.Context, req *connect.Request[componentsv1.InitializeComponentRequest]) (*connect.Response[componentsv1.InitializeComponentResponse], error) {
	s.mu.Lock()
	s.initReqs = append(s.initReqs, req.Msg)
	s.mu.Unlock()
	if s.initErr != nil {
		return nil, s.initErr
	}
	if s.initResp == nil {
		s.initResp = &componentsv1.InitializeComponentResponse{Component: sampleComponent()}
	}
	return connect.NewResponse(s.initResp), nil
}

func (s *componentsService) CreateComponentVersion(_ context.Context, req *connect.Request[componentsv1.CreateComponentVersionRequest]) (*connect.Response[componentsv1.CreateComponentVersionResponse], error) {
	s.mu.Lock()
	s.versionReqs = append(s.versionReqs, req.Msg)
	s.mu.Unlock()
	if s.versionErr != nil {
		return nil, s.versionErr
	}
	if s.versionResp == nil {
		s.versionResp = &componentsv1.CreateComponentVersionResponse{Version: &componentsv1.ComponentVersion{Version: req.Msg.Version}}
	}
	return connect.NewResponse(s.versionResp), nil
}

func (s *componentsService) BeginComponentVersion(_ context.Context, req *connect.Request[componentsv1.BeginComponentVersionRequest]) (*connect.Response[componentsv1.BeginComponentVersionResponse], error) {
	if s.beginResp == nil {
		s.beginResp = &componentsv1.BeginComponentVersionResponse{Component: sampleComponent(), Version: &componentsv1.ComponentVersion{Version: "1.1.0-draft.1"}}
	}
	return connect.NewResponse(s.beginResp), nil
}

func (s *componentsService) CheckComponentVersion(_ context.Context, req *connect.Request[componentsv1.CheckComponentVersionRequest]) (*connect.Response[componentsv1.CheckComponentVersionResponse], error) {
	s.mu.Lock()
	s.checkReqs = append(s.checkReqs, req.Msg)
	s.mu.Unlock()
	if s.checkErr != nil {
		return nil, s.checkErr
	}
	if s.checkResp == nil {
		s.checkResp = &componentsv1.CheckComponentVersionResponse{Component: sampleComponent(), Version: req.Msg.Version, Passed: true}
	}
	return connect.NewResponse(s.checkResp), nil
}

func (s *componentsService) PublishComponentVersion(_ context.Context, req *connect.Request[componentsv1.PublishComponentVersionRequest]) (*connect.Response[componentsv1.PublishComponentVersionResponse], error) {
	if s.publishResp == nil {
		s.publishResp = &componentsv1.PublishComponentVersionResponse{Component: sampleComponent(), Version: &componentsv1.ComponentVersion{Version: "1.1.0"}}
	}
	return connect.NewResponse(s.publishResp), nil
}

func (s *componentsService) UpdateComponentManifest(_ context.Context, req *connect.Request[componentsv1.UpdateComponentManifestRequest]) (*connect.Response[componentsv1.UpdateComponentManifestResponse], error) {
	s.mu.Lock()
	s.manifestReqs = append(s.manifestReqs, req.Msg)
	s.mu.Unlock()
	if s.manifestErr != nil {
		return nil, s.manifestErr
	}
	if s.manifestResp == nil {
		s.manifestResp = &componentsv1.UpdateComponentManifestResponse{Component: sampleComponent()}
	}
	return connect.NewResponse(s.manifestResp), nil
}

func (s *componentsService) ListComponentVersions(_ context.Context, _ *connect.Request[componentsv1.ListComponentVersionsRequest]) (*connect.Response[componentsv1.ListComponentVersionsResponse], error) {
	return connect.NewResponse(&componentsv1.ListComponentVersionsResponse{}), nil
}

func (s *componentsService) GetComponentVersionContent(_ context.Context, _ *connect.Request[componentsv1.GetComponentVersionContentRequest]) (*connect.Response[componentsv1.GetComponentVersionContentResponse], error) {
	return connect.NewResponse(&componentsv1.GetComponentVersionContentResponse{}), nil
}

func (s *componentsService) ResolveLibraryImport(_ context.Context, _ *connect.Request[componentsv1.ResolveLibraryImportRequest]) (*connect.Response[componentsv1.ResolveLibraryImportResponse], error) {
	return connect.NewResponse(&componentsv1.ResolveLibraryImportResponse{}), nil
}

func (s *componentsService) ListComponentStories(_ context.Context, req *connect.Request[componentsv1.ListComponentStoriesRequest]) (*connect.Response[componentsv1.ListComponentStoriesResponse], error) {
	s.mu.Lock()
	s.storiesReqs = append(s.storiesReqs, req.Msg)
	s.mu.Unlock()
	if s.storiesErr != nil {
		return nil, s.storiesErr
	}
	if s.storiesResp == nil {
		s.storiesResp = &componentsv1.ListComponentStoriesResponse{}
	}
	return connect.NewResponse(s.storiesResp), nil
}

func (s *componentsService) ListDesignStyles(_ context.Context, _ *connect.Request[componentsv1.ListDesignStylesRequest]) (*connect.Response[componentsv1.ListDesignStylesResponse], error) {
	return connect.NewResponse(&componentsv1.ListDesignStylesResponse{
		Styles: []*componentsv1.DesignStyle{
			{Id: "vrooli-default", Name: "Vrooli Operational Console", Supports: []string{"templates/scenarios/react-vite"}},
		},
	}), nil
}

func (s *componentsService) ListPreviewFrames(_ context.Context, _ *connect.Request[componentsv1.ListPreviewFramesRequest]) (*connect.Response[componentsv1.ListPreviewFramesResponse], error) {
	return connect.NewResponse(&componentsv1.ListPreviewFramesResponse{}), nil
}

func (s *componentsService) PersistPreviewFrame(_ context.Context, _ *connect.Request[componentsv1.PersistPreviewFrameRequest]) (*connect.Response[componentsv1.PersistPreviewFrameResponse], error) {
	return connect.NewResponse(&componentsv1.PersistPreviewFrameResponse{}), nil
}

func (s *componentsService) ValidateStyleFit(_ context.Context, req *connect.Request[componentsv1.ValidateStyleFitRequest]) (*connect.Response[componentsv1.ValidateStyleFitResponse], error) {
	s.mu.Lock()
	s.styleFitReqs = append(s.styleFitReqs, req.Msg)
	s.mu.Unlock()
	if s.styleFitErr != nil {
		return nil, s.styleFitErr
	}
	if s.styleFitResp == nil {
		s.styleFitResp = &componentsv1.ValidateStyleFitResponse{
			Kind:          componentsv1.StyleFitVerdictKind_STYLE_FIT_VERDICT_KIND_OK,
			ComponentId:   req.Msg.ComponentId,
			Version:       req.Msg.Version,
			Scenario:      req.Msg.Scenario,
			ScenarioStyle: "vrooli-default",
			Affinity:      componentsv1.DesignAffinity_DESIGN_AFFINITY_NATIVE,
			Detail:        "component is native to the scenario design style",
		}
	}
	return connect.NewResponse(s.styleFitResp), nil
}

func connectAPI(t *testing.T, svc *componentsService) http.Handler {
	t.Helper()
	path, handler := componentsconnect.NewComponentsServiceHandler(svc)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	authoringPath, authoringHandler := authoringconnect.NewComponentAuthoringServiceHandler(svc)
	mux.Handle(authoringPath, authoringHandler)
	return mux
}

func sampleComponent() *componentsv1.Component {
	ts := timestamppb.New(time.Date(2026, 5, 12, 10, 0, 0, 0, time.UTC))
	return &componentsv1.Component{
		Id:          "abc",
		LibraryId:   "lib:Button",
		DisplayName: "Button",
		Description: "CTA",
		Slot:        "ui-primitive",
		SourcePath:  "components/Button.tsx",
		Version:     "1.0.0",
		Tags:        []string{"form"},
		DesignStyles: []*componentsv1.ComponentDesignAffinity{
			{StyleId: "vrooli-default", Affinity: componentsv1.DesignAffinity_DESIGN_AFFINITY_NATIVE},
			{StyleId: "vrooli-conversion-landing", Affinity: componentsv1.DesignAffinity_DESIGN_AFFINITY_DISCOURAGED},
		},
		IndexedAt: ts,
		UpdatedAt: ts,
	}
}

func indexReport(t *testing.T, resp *componentsv1.IndexComponentsResponse, flags map[string]string) string {
	t.Helper()
	svc := &componentsService{indexResp: resp}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "no-reconcile"}, {Name: "verbose"}}}, cliapptest.TestRunContextOptions{Flags: flags})
	require.NoError(t, h.index(ctx))
	return out.String()
}

func TestComponentsIndex_DefaultReportIsCountsAndProblems(t *testing.T) {
	body := indexReport(t, &componentsv1.IndexComponentsResponse{
		Scanned: 3, Indexed: 2, Skipped: 1, Deleted: 0,
		LibraryIds: []string{"lib:Button", "lib:Card"},
		Warnings:   []string{"lib:Card story uses a legacy field"},
		Errors:     []string{"lib:Broken component.json is invalid"},
	}, nil)
	require.Contains(t, body, "Scanned 3 file(s); indexed 2, skipped 1, deleted 0.")
	require.Contains(t, body, "1 error(s) reported.")
	require.Contains(t, body, "1 warning(s) reported")
	require.Contains(t, body, "lib:Broken component.json is invalid", "problems are always listed")
	require.NotContains(t, body, "lib:Button", "per-asset detail belongs to --verbose")
	require.NotContains(t, body, "legacy field")
	require.Contains(t, body, "components index --verbose")
	require.Contains(t, body, "components get <libraryId>")
	require.NotContains(t, body, "get-by-library-id")
}

func TestComponentsIndex_VerboseListsEveryLibraryIDAndWarning(t *testing.T) {
	body := indexReport(t, &componentsv1.IndexComponentsResponse{
		Scanned: 2, Indexed: 2,
		LibraryIds: []string{"lib:Button", "lib:Card"},
		Warnings:   []string{"lib:Card story uses a legacy field"},
	}, map[string]string{"verbose": "true"})
	require.Contains(t, body, "lib:Button")
	require.Contains(t, body, "lib:Card")
	require.Contains(t, body, "legacy field")
}

func TestComponentsIngest_ForwardsOriginAndRendersFindings(t *testing.T) {
	svc := &componentsService{ingestResp: &componentsv1.IngestComponentResponse{
		Component: sampleComponent(), ManifestPath: "components/drawer-shell/component.json",
		SourcePath:   "components/drawer-shell/versions/0.1.0-draft.1/drawer-shell.tsx",
		DraftVersion: "0.1.0-draft.1", ChecklistPath: "docs/guides/de-scenario-ification-checklist.md",
		Findings: []*componentsv1.IngestFinding{{Code: "token-violation", Message: "Use tokens."}},
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "scenario"}, {Name: "source-file"}, {Name: "slug"}},
		Flags:       []cliapp.Flag{{Name: "display-name"}, {Name: "description"}, {Name: "tags"}, {Name: "slot"}, {Name: "version"}, {Name: "companion-files"}, {Name: "experience-contract"}, {Name: "accept-behavior-loss"}},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"scenario": "web-console", "source-file": "ui/src/components/DrawerShell.tsx", "slug": "drawer-shell"},
		Flags:       map[string]string{"display-name": "Drawer Shell", "tags": "overlay,layout", "slot": "ui-pattern", "companion-files": "ui/src/components/useFocusTrap.ts", "experience-contract": "experience/components/drawer-shell.json"},
	})

	msg, err := h.ingestCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoMutation(ctx, msg, h.ingestReport(ctx, msg)))
	require.Len(t, svc.ingestReqs, 1)
	require.Equal(t, "web-console", svc.ingestReqs[0].Scenario)
	require.Equal(t, []string{"overlay", "layout"}, svc.ingestReqs[0].Tags)
	require.Equal(t, []string{"ui/src/components/useFocusTrap.ts"}, svc.ingestReqs[0].SourceFiles)
	require.Equal(t, "experience/components/drawer-shell.json", svc.ingestReqs[0].ExperienceContractPath)
	require.Contains(t, out.String(), "draft 0.1.0-draft.1")
	require.Contains(t, out.String(), "token-violation")
	require.False(t, svc.ingestReqs[0].AcceptBehaviorLoss)
}

func TestComponentsIngest_BlockedHarvestNamesLossAndPointsAtOverride(t *testing.T) {
	svc := &componentsService{ingestErr: connect.NewError(connect.CodeFailedPrecondition,
		errors.New("harvest of web-console:ui/src/components/DrawerShell.tsx drops 1 origin behavior signal(s): harvest removed event-listener signal addEventListener"))}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, _ := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "scenario"}, {Name: "source-file"}, {Name: "slug"}},
		Flags:       []cliapp.Flag{{Name: "display-name"}, {Name: "description"}, {Name: "tags"}, {Name: "slot"}, {Name: "version"}, {Name: "companion-files"}, {Name: "experience-contract"}, {Name: "accept-behavior-loss"}},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"scenario": "web-console", "source-file": "ui/src/components/DrawerShell.tsx", "slug": "drawer-shell"},
	})

	_, err := h.ingestCall(ctx)
	require.Error(t, err)
	require.Contains(t, err.Error(), "addEventListener")
	require.Contains(t, err.Error(), "--accept-behavior-loss")
}

func TestComponentsIngest_AcceptBehaviorLossForwardsOverride(t *testing.T) {
	svc := &componentsService{ingestResp: &componentsv1.IngestComponentResponse{
		Component: sampleComponent(), ManifestPath: "components/drawer-shell/component.json",
		SourcePath:   "components/drawer-shell/versions/0.1.0-draft.1/drawer-shell.tsx",
		DraftVersion: "0.1.0-draft.1", ChecklistPath: "docs/guides/de-scenario-ification-checklist.md",
		ParityReport: &componentsv1.IngestParityReport{Acknowledged: true, Findings: []*componentsv1.IngestFinding{{Code: "behavior-lost", Message: "harvest removed event-listener signal addEventListener"}}},
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "scenario"}, {Name: "source-file"}, {Name: "slug"}},
		Flags:       []cliapp.Flag{{Name: "display-name"}, {Name: "description"}, {Name: "tags"}, {Name: "slot"}, {Name: "version"}, {Name: "companion-files"}, {Name: "experience-contract"}, {Name: "accept-behavior-loss"}},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"scenario": "web-console", "source-file": "ui/src/components/DrawerShell.tsx", "slug": "drawer-shell"},
		Flags:       map[string]string{"accept-behavior-loss": "true"},
	})

	msg, err := h.ingestCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoMutation(ctx, msg, h.ingestReport(ctx, msg)))
	require.Len(t, svc.ingestReqs, 1)
	require.True(t, svc.ingestReqs[0].AcceptBehaviorLoss)
	require.Contains(t, out.String(), "Accepted 1 behavior-loss finding(s)")
}

func TestComponentsList_ForwardsFiltersAndRenders(t *testing.T) {
	svc := &componentsService{listResp: &componentsv1.ListComponentsResponse{
		Components: []*componentsv1.Component{sampleComponent()},
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Flags: []cliapp.Flag{{Name: "match"}, {Name: "tag"}, {Name: "tags"}, {Name: "category"}, {Name: "style"}, {Name: "affinity"}, {Name: "asset-kind"}, {Name: "limit"}},
	}, cliapptest.TestRunContextOptions{
		Flags: map[string]string{"match": "btn", "tag": "form", "style": "vrooli-default", "affinity": "native", "asset-kind": "hook", "limit": "50"},
	})

	msg, err := h.listCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoList(ctx, msg, h.listReport(ctx, msg)))
	require.Len(t, svc.listReqs, 1)
	require.Equal(t, "btn", svc.listReqs[0].Match)
	require.Equal(t, "form", svc.listReqs[0].Tag)
	require.Equal(t, int32(50), svc.listReqs[0].Limit)
	require.Empty(t, svc.listReqs[0].Tags)
	require.Empty(t, svc.listReqs[0].Category)
	require.Equal(t, "vrooli-default", svc.listReqs[0].StyleId)
	require.Equal(t, "native", svc.listReqs[0].Affinity)
	require.Equal(t, componentsv1.AssetKind_ASSET_KIND_HOOK, svc.listReqs[0].AssetKind)
	require.Contains(t, out.String(), "Found 1 component(s).")
	require.Contains(t, out.String(), "lib:Button")
	require.Contains(t, out.String(), "v1.0.0")
	require.Contains(t, out.String(), "vrooli-conversion-landing:discouraged")
}

func TestComponentsStyles_RendersCanonicalStyles(t *testing.T) {
	svc := &componentsService{}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{}, cliapptest.TestRunContextOptions{})

	require.NoError(t, h.styles(ctx))
	body := out.String()
	require.Contains(t, body, "Found 1 design style(s).")
	require.Contains(t, body, "vrooli-default")
	require.Contains(t, body, "templates/scenarios/react-vite")
}

func TestComponentsStyleFit_ForwardsInputsAndRendersVerdict(t *testing.T) {
	svc := &componentsService{}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "component-id", Required: true}, {Name: "scenario", Required: true}},
		Flags:       []cliapp.Flag{{Name: "version"}},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"component-id": "cmp-1", "scenario": "target-app"},
		Flags:       map[string]string{"version": "1.0.0"},
	})

	require.NoError(t, h.validateStyleFit(ctx))
	require.Len(t, svc.styleFitReqs, 1)
	require.Equal(t, "cmp-1", svc.styleFitReqs[0].ComponentId)
	require.Equal(t, "target-app", svc.styleFitReqs[0].Scenario)
	require.Equal(t, "1.0.0", svc.styleFitReqs[0].Version)
	body := out.String()
	require.Contains(t, body, "Style fit is ok for scenario target-app.")
	require.Contains(t, body, "style=vrooli-default")
	require.Contains(t, body, "component is native")
}

func TestComponentsStories_ForwardsInputsAndRenders(t *testing.T) {
	svc := &componentsService{storiesResp: &componentsv1.ListComponentStoriesResponse{Stories: []*componentsv1.ComponentStory{{LibraryId: "lib:Button", Version: "1.0.0", Kind: "component", SchemaVersion: 1, SourcePath: "components/Button/versions/1.0.0/story.json"}}}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "component-id", Required: true}}, Flags: []cliapp.Flag{{Name: "version"}, {Name: "limit"}}}, cliapptest.TestRunContextOptions{Positionals: map[string]string{"component-id": "cmp-1"}, Flags: map[string]string{"version": "1.0.0", "limit": "10"}})
	require.NoError(t, h.stories(ctx))
	require.Len(t, svc.storiesReqs, 1)
	require.Equal(t, "cmp-1", svc.storiesReqs[0].ComponentId)
	require.Equal(t, "1.0.0", svc.storiesReqs[0].Version)
	require.Equal(t, int32(10), svc.storiesReqs[0].Limit)
	require.Contains(t, out.String(), "Found 1 story contract(s).")
	require.Contains(t, out.String(), "story.json")
}

func TestComponentsList_ForwardsMultiTagAndCategory(t *testing.T) {
	svc := &componentsService{listResp: &componentsv1.ListComponentsResponse{
		Components: []*componentsv1.Component{sampleComponent()},
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, _ := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Flags: []cliapp.Flag{{Name: "match"}, {Name: "tag"}, {Name: "tags"}, {Name: "category"}, {Name: "style"}, {Name: "affinity"}, {Name: "asset-kind"}, {Name: "limit"}},
	}, cliapptest.TestRunContextOptions{
		Flags: map[string]string{"tags": " form , , layout ", "category": "controls"},
	})

	msg, err := h.listCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoList(ctx, msg, h.listReport(ctx, msg)))
	require.Len(t, svc.listReqs, 1)
	require.Equal(t, []string{"form", "layout"}, svc.listReqs[0].Tags,
		"comma-separated --tags is parsed and trimmed; blanks dropped")
	require.Equal(t, "controls", svc.listReqs[0].Category)
}

func TestComponentsList_RejectsBadLimit(t *testing.T) {
	core := clitest.NewTestApp(t, connectAPI(t, &componentsService{}))
	h := newHandlers(core)
	ctx, _ := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Flags: []cliapp.Flag{{Name: "match"}, {Name: "tag"}, {Name: "tags"}, {Name: "category"}, {Name: "style"}, {Name: "affinity"}, {Name: "asset-kind"}, {Name: "limit"}},
	}, cliapptest.TestRunContextOptions{
		Flags: map[string]string{"limit": "abc"},
	})
	_, err := h.listCall(ctx)
	require.Error(t, err)
	require.Contains(t, err.Error(), "--limit must be an integer")
}

// TestComponentsList_JSONIsProtoWireShape pins the contract that --json output
// is the proto-typed ListComponentsResponse wire shape.
func TestComponentsList_JSONIsProtoWireShape(t *testing.T) {
	svc := &componentsService{listResp: &componentsv1.ListComponentsResponse{
		Components: []*componentsv1.Component{sampleComponent()},
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Flags: []cliapp.Flag{{Name: "match"}, {Name: "tag"}, {Name: "tags"}, {Name: "category"}, {Name: "style"}, {Name: "affinity"}, {Name: "asset-kind"}, {Name: "limit"}},
	}, cliapptest.TestRunContextOptions{JSON: true})

	msg, err := h.listCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoList(ctx, msg, h.listReport(ctx, msg)))

	body := out.String()
	require.NotContains(t, body, "summary",
		"--json output must be proto wire shape, not the human ListReport wrapper")
	require.NotContains(t, body, "retrieval_hints")

	var got componentsv1.ListComponentsResponse
	require.NoError(t, protojson.Unmarshal(out.Bytes(), &got))
	require.Len(t, got.Components, 1)
	require.Equal(t, "lib:Button", got.Components[0].LibraryId)
}

func TestComponentsGet_AcceptsStableLibraryID(t *testing.T) {
	svc := &componentsService{getResp: &componentsv1.GetComponentResponse{Component: sampleComponent()}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true}},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"id": "lib:Button"},
	})
	msg, err := h.getCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoList(ctx, msg, h.getReport(ctx, msg)))
	require.Equal(t, []string{"lib:Button"}, svc.getReqs)
	require.Contains(t, out.String(), "Fetched component lib:Button.")
}

func TestComponentsContentGet_PrintsBody(t *testing.T) {
	svc := &componentsService{contentGetResp: &componentsv1.GetComponentContentResponse{
		Content:    "// hello",
		SourcePath: "Button.tsx",
		Sha256:     "abc123",
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true}},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"id": "abc"},
	})

	require.NoError(t, h.contentGet(ctx))
	body := out.String()
	require.Contains(t, body, "// hello")
	require.Contains(t, body, "sha256=abc123")
}

func TestComponentsContentSet_FromFile(t *testing.T) {
	svc := &componentsService{contentSetResp: &componentsv1.UpdateComponentContentResponse{
		Sha256:     "deadbeef",
		SourcePath: "Button.tsx",
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)

	tmpFile := t.TempDir() + "/new.tsx"
	require.NoError(t, writeFile(tmpFile, "// rewritten\n"))

	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true}, {Name: "file", Required: true}},
		Flags:       []cliapp.Flag{{Name: "path"}, {Name: "expected-sha256"}},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"id": "abc", "file": tmpFile},
		Flags:       map[string]string{"path": "story.json", "expected-sha256": "stale"},
	})
	msg, err := h.contentSetCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoMutation(ctx, msg, h.contentSetReport(ctx, msg)))
	require.Len(t, svc.contentSetReqs, 1)
	require.Equal(t, "abc", svc.contentSetReqs[0].Id)
	require.Equal(t, "story.json", svc.contentSetReqs[0].Path)
	require.Equal(t, "// rewritten\n", svc.contentSetReqs[0].Content)
	require.Equal(t, "stale", svc.contentSetReqs[0].ExpectedSha256)
	require.Contains(t, out.String(), "sha256=deadbeef")
}

func TestComponentsContentDelete_ForwardsPathAndGuard(t *testing.T) {
	svc := &componentsService{contentDeleteResp: &componentsv1.DeleteComponentContentResponse{Sha256: "cafe", SourcePath: "components/Panel/versions/1.0.1-draft.1/selectors.json"}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	schema := cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true}},
		Flags:       []cliapp.Flag{{Name: "path"}, {Name: "expected-sha256"}},
	}

	ctx, out := cliapptest.NewCapturedRunContext(core, schema, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"id": "abc"},
		Flags:       map[string]string{"path": "selectors.json", "expected-sha256": "cafe"},
	})
	msg, err := h.contentDeleteCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoMutation(ctx, msg, h.contentDeleteReport(ctx, msg)))
	require.Len(t, svc.contentDeleteReqs, 1)
	require.Equal(t, "abc", svc.contentDeleteReqs[0].Id)
	require.Equal(t, "selectors.json", svc.contentDeleteReqs[0].Path)
	require.Equal(t, "cafe", svc.contentDeleteReqs[0].ExpectedSha256)
	require.Contains(t, out.String(), "Deleted components/Panel/versions/1.0.1-draft.1/selectors.json")

	// Deleting needs a named file: no request is sent without --path.
	noPath, _ := cliapptest.NewCapturedRunContext(core, schema, cliapptest.TestRunContextOptions{Positionals: map[string]string{"id": "abc"}})
	_, err = h.contentDeleteCall(noPath)
	require.ErrorContains(t, err, "--path is required")
	require.Len(t, svc.contentDeleteReqs, 1)
}

func TestComponentsStoryGenerateTargetsComponentAndReportsDraft(t *testing.T) {
	svc := &componentsService{storyGenerateResp: &componentsv1.GenerateComponentStoriesResponse{
		ComponentId: "lib:Button", Version: "2.3.0-draft.1", StoryCount: 5,
		SourcePath: "components/Button/versions/2.3.0-draft.1/story.json",
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "component-id", Required: true}},
	}, cliapptest.TestRunContextOptions{Positionals: map[string]string{"component-id": "lib:Button"}})
	msg, err := h.storyGenerateCall(ctx)
	require.NoError(t, err)
	require.NoError(t, cliapp.RenderProtoMutation(ctx, msg, h.storyGenerateReport(ctx, msg)))
	require.Equal(t, "lib:Button", svc.storyGenerateReqs[0].ComponentId)
	require.Contains(t, out.String(), "Generated 5 stories for lib:Button@2.3.0-draft.1.")
	require.Contains(t, out.String(), "components/Button/versions/2.3.0-draft.1/story.json")
}

func TestComponentsInit_ForwardsAuthoringFields(t *testing.T) {
	svc := &componentsService{initResp: &componentsv1.InitializeComponentResponse{
		Component:    sampleComponent(),
		ManifestPath: "components/Header/component.json",
		SourcePath:   "components/Header/versions/0.1.0/Header.tsx",
	}}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "slug", Required: true}},
		Flags: []cliapp.Flag{
			{Name: "library-id"},
			{Name: "display-name"},
			{Name: "description"},
			{Name: "tags"},
			{Name: "version"},
			{Name: "file-name"},
			{Name: "source-file"},
		},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"slug": "Header"},
		Flags: map[string]string{
			"library-id":   "react-component-library:Header",
			"display-name": "Header",
			"description":  "Scenario header",
			"tags":         "layout, navigation",
			"version":      "0.1.0",
			"file-name":    "Header.tsx",
		},
	})

	require.NoError(t, h.init(ctx))
	require.Len(t, svc.initReqs, 1)
	require.Equal(t, "Header", svc.initReqs[0].Slug)
	require.Equal(t, []string{"layout", "navigation"}, svc.initReqs[0].Tags)
	require.Contains(t, out.String(), "components/Header/component.json")
}

func TestComponentsVersionCreate_ForwardsIntent(t *testing.T) {
	svc := &componentsService{}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "component-id", Required: true}, {Name: "version", Required: true}},
		Flags: []cliapp.Flag{
			{Name: "from-version"},
			{Name: "draft"},
			{Name: "file-name"},
			{Name: "source-file"},
			{Name: "parity-report"},
			{Name: "acknowledge-parity-waiver"},
			{Name: "changelog"},
		},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"component-id": "cmp-1", "version": "0.2.0-beta.1"},
		Flags:       map[string]string{"draft": "true", "from-version": "0.1.0"},
	})

	require.NoError(t, h.versionCreate(ctx))
	require.Len(t, svc.versionReqs, 1)
	require.Equal(t, "cmp-1", svc.versionReqs[0].ComponentId)
	require.Equal(t, "0.2.0-beta.1", svc.versionReqs[0].Version)
	require.Equal(t, componentsv1.ComponentVersionIntent_COMPONENT_VERSION_INTENT_DRAFT, svc.versionReqs[0].Intent)
	require.Contains(t, out.String(), "Created version 0.2.0-beta.1.")
}

func TestComponentsManifestUpdate_ForwardsMetadata(t *testing.T) {
	svc := &componentsService{}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, _ := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "component", Required: true}},
		Flags: []cliapp.Flag{
			{Name: "display-name"},
			{Name: "description"},
			{Name: "tags"},
			{Name: "latest-version"},
			{Name: "draft-version"},
			{Name: "deprecated-versions"},
			{Name: "retired-major-aliases"},
			{Name: "clear-retired-major-aliases"},
			{Name: "catalog-id"},
			{Name: "entry"},
			{Name: "replaced-by"},
			{Name: "clear-supplemental-justification", Bool: true},
			{Name: "clear-catalog-id", Bool: true},
		},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"component": "cmp-1"},
		Flags: map[string]string{
			"display-name":                     "Header",
			"description":                      "Updated",
			"tags":                             "layout,nav",
			"latest-version":                   "1.0.0",
			"deprecated-versions":              "0.1.0",
			"retired-major-aliases":            "0",
			"catalog-id":                       "navigation.header",
			"entry":                            "Header.tsx",
			"replaced-by":                      "navigation.page,navigation.sidebar",
			"clear-supplemental-justification": "true",
			"clear-catalog-id":                 "true",
		},
	})

	msg, err := h.manifestUpdateCall(ctx)
	require.NoError(t, err)
	require.NoError(t, ctx.RenderMutation(h.manifestUpdateReport(ctx, msg)))
	require.Len(t, svc.manifestReqs, 1)
	require.Equal(t, []string{"layout", "nav"}, svc.manifestReqs[0].Tags)
	require.Equal(t, []string{"0.1.0"}, svc.manifestReqs[0].DeprecatedVersions)
	require.Equal(t, []string{"0"}, svc.manifestReqs[0].RetiredMajorAliases)
	require.Equal(t, "navigation.header", svc.manifestReqs[0].CatalogId)
	require.Equal(t, "Header.tsx", svc.manifestReqs[0].Entry)
	require.Equal(t, []string{"navigation.page", "navigation.sidebar"}, svc.manifestReqs[0].ReplacedBy)
	require.True(t, svc.manifestReqs[0].ClearSupplementalJustification)
	require.True(t, svc.manifestReqs[0].ClearCatalogId)
}

func writeFile(path, body string) error {
	return os.WriteFile(path, []byte(body), 0o600)
}

func TestComponentsGet_ReportsNotFound(t *testing.T) {
	svc := &componentsService{getErr: connect.NewError(connect.CodeNotFound, io.ErrUnexpectedEOF)}
	core := clitest.NewTestApp(t, connectAPI(t, svc))
	h := newHandlers(core)
	ctx, _ := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true}},
	}, cliapptest.TestRunContextOptions{
		Positionals: map[string]string{"id": "ghost"},
	})

	msg, err := h.getCall(ctx)
	if err == nil {
		err = cliapp.RenderProtoList(ctx, msg, h.getReport(ctx, msg))
	}
	require.Error(t, err)
	require.Contains(t, err.Error(), "not_found")
}

func (s *componentsService) RetireComponent(_ context.Context, req *connect.Request[componentsv1.RetireComponentRequest]) (*connect.Response[componentsv1.RetireComponentResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retireReq = req.Msg
	if s.retireResp == nil {
		s.retireResp = &componentsv1.RetireComponentResponse{LibraryId: req.Msg.LibraryId, Ready: true, Retired: req.Msg.Apply}
	}
	return connect.NewResponse(s.retireResp), nil
}

func TestRetireCommandForwardsApplyAndPreservesFailureReceipt(t *testing.T) {
	for _, apply := range []bool{false, true} {
		svc := &componentsService{}
		core := clitest.NewTestApp(t, connectAPI(t, svc))
		h := newHandlers(core)
		flags := map[string]string{}
		if apply {
			flags["apply"] = "true"
		}
		ctx, _ := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "component", Required: true}}, Flags: []cliapp.Flag{{Name: "apply", Bool: true}}}, cliapptest.TestRunContextOptions{Positionals: map[string]string{"component": "library:Old"}, Flags: flags})
		msg, err := h.retireCall(ctx)
		require.NoError(t, err)
		require.Equal(t, apply, svc.retireReq.Apply)
		require.Equal(t, "library:Old", svc.retireReq.LibraryId)
		require.NoError(t, retireOutcome(ctx, msg))
		msg.Error = "receipt write failed"
		msg.SnapshotPath = "/archive/snapshot.json"
		require.Error(t, retireOutcome(ctx, msg))
		require.Contains(t, h.retireReport(ctx, msg).Changes, "/archive/snapshot.json")
	}
}

func TestComponentsCheckCommandTransportsAndPreservesPassOrFailJSON(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	require.NoError(t, err)

	for _, tc := range []struct {
		name        string
		passed      bool
		verdict     string
		message     string
		remediation string
		wantErr     bool
	}{
		{name: "pass", passed: true, verdict: "passed", message: "default story resolves"},
		{name: "fail", passed: false, verdict: "failed", message: "default story is missing", remediation: "add the default story", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const componentID = "lib:CollectionPage"
			const version = "0.1.0"
			component := sampleComponent()
			component.LibraryId = componentID
			svc := &componentsService{checkResp: &componentsv1.CheckComponentVersionResponse{
				Component: component, Version: version, Passed: tc.passed,
				Checks: []*componentsv1.ComponentVersionCheck{{
					Stage: "experience-contract", Verdict: tc.verdict, Message: tc.message, Remediation: tc.remediation,
				}}, PreviewPath: "ui/src/components/CollectionPage.preview.tsx",
			}}
			core := clitest.NewTestApp(t, connectAPI(t, svc))
			group, err := Register(core, manifest)
			require.NoError(t, err)
			var check cliapp.Command
			for _, command := range group.Subcommands {
				if command.Name == "check" {
					check = command
					break
				}
			}
			require.NotNil(t, check.RunCtx, "manifest check command must be bound")
			ctx, out := cliapptest.NewCapturedRunContext(core, check.Args, cliapptest.TestRunContextOptions{
				Positionals: map[string]string{"component": componentID},
				Flags:       map[string]string{"version": version},
				JSON:        true,
			})
			err = check.RunCtx(ctx)
			if tc.wantErr {
				require.ErrorContains(t, err, "component preflight failed for "+componentID+"@"+version)
			} else {
				require.NoError(t, err)
			}

			var got componentsv1.CheckComponentVersionResponse
			require.NoError(t, protojson.Unmarshal(out.Bytes(), &got))
			require.Equal(t, tc.passed, got.Passed)
			require.Equal(t, version, got.Version)
			require.Len(t, got.Checks, 1)
			require.Equal(t, "experience-contract", got.Checks[0].Stage)
			require.Equal(t, tc.verdict, got.Checks[0].Verdict)
			require.Equal(t, tc.message, got.Checks[0].Message)
			require.Equal(t, tc.remediation, got.Checks[0].Remediation)
			require.Len(t, svc.checkReqs, 1)
			require.Equal(t, componentID, svc.checkReqs[0].Component)
			require.Equal(t, version, svc.checkReqs[0].Version)
		})
	}
}
