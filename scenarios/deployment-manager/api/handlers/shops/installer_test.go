package shops_test

import (
	"context"
	"database/sql"
	"deployment-manager/deployments"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/types/known/timestamppb"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/handlers/shops"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/modules"
	"deployment-manager/internal/office"
	domain "deployment-manager/internal/shops"
	"deployment-manager/profiles"
	"deployment-manager/releases"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	pipeline "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline/pipelineconnect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
	"google.golang.org/protobuf/proto"
)

const privateID = "28a1dbfe-bf59-433e-bbca-180b0056ac06"

type privateBuilder struct {
	pipelineconnect.UnimplementedPipelineServiceHandler
	runs     atomic.Int32
	state    atomic.Int32
	platform string
	filename string
	changed  atomic.Bool
}

func (p *privateBuilder) Run(_ context.Context, r *connect.Request[pipeline.PipelineRunRequest]) (*connect.Response[pipeline.PipelineRunResponse], error) {
	c := r.Msg.GetConfig()
	p.runs.Add(1)
	if p.platform != "" && (len(c.GetPlatformTargets()) != 1 || c.PlatformTargets[0] != p.platform+"-amd64") {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("wrong private architecture"))
	}
	if c.GetScenarioName() != "notes" || c.GetPublish() || c.GetDeploy() != nil || c.GetSign() || c.GetDistribute() || c.GetLocationMode() != "staging" || c.GetIdempotencyKey() != "deployment-manager/private/request-1" || c.GetArtifactTrustMode() != "development-local" || c.GetDeploymentMode() != shared.DeploymentMode_DEPLOYMENT_MODE_BUNDLED || len(c.GetStages()) != 4 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("invalid private job"))
	}
	return connect.NewResponse(&pipeline.PipelineRunResponse{PipelineId: privateID}), nil
}
func (p *privateBuilder) Get(_ context.Context, r *connect.Request[pipeline.PipelineGetRequest]) (*connect.Response[pipeline.PipelineStatus], error) {
	state := shared.StageStatus(p.state.Load())
	target, file := p.platform+"-amd64", p.filename
	if p.platform == "" {
		target, file = "linux-amd64", "Notes.AppImage"
	}
	job := &pipeline.PipelineStatus{
		PipelineId: r.Msg.PipelineId, ScenarioName: "notes", IdempotencyKey: proto.String("deployment-manager/private/request-1"),
		Config:       &pipeline.PipelineConfig{PlatformTargets: []string{target}, LocationMode: proto.String("staging"), ArtifactTrustMode: proto.String("development-local")},
		StageOrder:   []shared.StageName{shared.StageName_STAGE_NAME_BUNDLE, shared.StageName_STAGE_NAME_BUILD},
		CurrentStage: shared.StageName_STAGE_NAME_BUILD.Enum(),
		Stages:       map[string]*pipeline.StageResult{"bundle": {Status: shared.StageStatus_STAGE_STATUS_COMPLETED}, "build": {Status: state}},
		Status:       state, FinalArtifacts: map[string]string{target: "/private/source/" + file},
	}
	if state == shared.StageStatus_STAGE_STATUS_FAILED {
		job.Error = proto.String("no space left on /private/source")
	}
	result := connect.NewResponse(job)
	if p.changed.Load() {
		result.Header().Set("X-Vrooli-Artifact-SHA256", strings.Repeat("a", 64))
		result.Header().Set("X-Vrooli-Artifact-Bytes", "5")
	}
	return result, nil
}

func (p *privateBuilder) List(_ context.Context, _ *connect.Request[pipeline.PipelineListRequest]) (*connect.Response[pipeline.PipelineListResponse], error) {
	return connect.NewResponse(&pipeline.PipelineListResponse{Pipelines: []*pipeline.PipelineListItem{{ScenarioName: "notes", PipelineId: privateID, CreatedAt: timestamppb.Now()}}}), nil
}
func TestPrivateBuildRecoveryUsesExactOwnerKey(t *testing.T) {
	p := &privateBuilder{}
	p.state.Store(int32(shared.StageStatus_STAGE_STATUS_RUNNING))
	server := http.NewServeMux()
	server.Handle(pipelineconnect.NewPipelineServiceHandler(p))
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	t.Setenv("SCENARIO_TO_DESKTOP_URL", httpServer.URL)
	client, err := deployments.NewDesktopPackagerClient(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key       string
		at        time.Time
		state, id string
	}{
		{"request-1", time.Now(), "starting", ""},
		{"request-1", time.Now().Add(-time.Minute), "running", privateID},
		{"request-2", time.Now().Add(-time.Minute), "unconfirmed", ""},
	} {
		got, err := client.InspectInstaller(t.Context(), "notes", tc.key, "", tc.at)
		if err != nil || got.State != tc.state || got.ID != tc.id || p.runs.Load() != 0 {
			t.Fatal(tc, got, err)
		}
	}
}

func TestPrivateInstallerFlow(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		t.Run(platform, func(t *testing.T) { testPrivateInstallerFlow(t, platform) })
	}
}

func testPrivateInstallerFlow(t *testing.T, platform string) {
	const session = "in-process-test-session"
	digest := strings.Repeat("d", 64)
	path, filename := "linux", "Notes.AppImage"
	if platform == "windows" {
		path, filename = "website", "Notes Setup.exe"
	}
	p := &privateBuilder{platform: platform, filename: filename}
	p.state.Store(int32(shared.StageStatus_STAGE_STATUS_RUNNING))
	owner := http.NewServeMux()
	owner.Handle(pipelineconnect.NewPipelineServiceHandler(p))
	owner.HandleFunc("/api/v1/desktop/installers/"+privateID+"/"+platform+"-amd64/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("X-Vrooli-Local-Session") != session || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("X-Vrooli-Artifact-SHA256", digest)
		w.Header().Set("X-Vrooli-Artifact-Bytes", "5")
		if strings.HasSuffix(r.URL.Path, "/download") {
			_, _ = w.Write([]byte("bytes"))
		}
	})
	server := httptest.NewServer(owner)
	defer server.Close()
	t.Setenv("SCENARIO_TO_DESKTOP_URL", server.URL)

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := modules.Initialize(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	repo := profiles.NewSQLRepository(db)
	for _, id := range []string{"first", "second"} {
		if _, err := repo.Create(t.Context(), &profiles.Profile{ID: id, Scenario: "notes", Name: id, Tiers: []int{2}, Settings: map[string]any{"delivery_target": "desktop"}}); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := ramp.Shops()
	if err != nil {
		t.Fatal(err)
	}
	ledger := domain.Ledger{DB: db}
	auth := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(session, authz.ReadCapability, authz.WriteCapability)}}
	site := shops.Website{Auth: auth, Profiles: repo, Ledger: ledger}
	if platform == "windows" {
		site.DesktopTarget = func(context.Context, *profiles.Profile) (releases.DesktopCandidate, error) {
			return releases.DesktopCandidate{Platform: platform, Format: "nsis", TargetID: "win-x64"}, nil
		}
	}
	service := shops.Handler{Office: office.New(db, catalog), Ledger: ledger, Listings: listing.New(db), Catalog: catalog, Adapters: map[string]ramp.ShopAdapter{"website": site, "linux": site}}
	router := mux.NewRouter()
	service.RegisterRoutes(router)
	invoke := func(path, body string, signed bool, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "/api/v1/shops/"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:3001"
		if signed {
			req.Header.Set("X-Vrooli-Local-Session", session)
		}
		response := httptest.NewRecorder()
		authn.Middleware(auth)(router).ServeHTTP(response, req)
		if response.Code != want {
			t.Fatalf("%s got %d want %d, %s", path, response.Code, want, response.Body)
		}
		return response.Body.String()
	}
	request := `{"key":"request-1","app":"notes","profile":"first"}`
	read := path + "/installer?app=notes&profile=first"
	if platform == "windows" {
		request = `{"key":"request-1","app":"notes","profile":"first","platform":"windows"}`
		invoke(read, "", true, 409)
		invoke("linux/installer?app=notes&profile=first&platform=windows", "", true, 409)
		read += "&platform=windows"
	}
	if !strings.Contains(invoke(read, "", true, 200), `"state":"none"`) {
		t.Fatal("no empty state")
	}
	invoke("website/pack", request, false, 403)
	var receipt ramp.ShopReceipt
	first := invoke("website/pack", request, true, 200)
	if err := json.Unmarshal([]byte(first), &receipt); err != nil || receipt.OperationID != privateID || receipt.State != "working" {
		t.Fatal(first, err)
	}
	if again := invoke("website/pack", request, true, 200); first != again {
		t.Fatalf("non-idempotent\n%s\n%s", first, again)
	}
	if r := invoke(path+"/pack", strings.Replace(request, "request-1", "request-2", 1), true, 200); !strings.Contains(r, "already in progress") || p.runs.Load() != 1 {
		t.Fatal(r)
	}
	if r := invoke(read, "", true, 200); !strings.Contains(r, `"state":"running"`) || strings.Contains(r, "/private/") {
		t.Fatal(r)
	}
	if r := invoke(strings.Replace(read, "first", "second", 1), "", true, 200); !strings.Contains(r, `"state":"none"`) {
		t.Fatal(r)
	}
	invoke(strings.Replace(read, "notes", "unrelated", 1), "", true, 400)
	p.state.Store(int32(shared.StageStatus_STAGE_STATUS_FAILED))
	if r := invoke(read, "", true, 200); !strings.Contains(r, `"issue":"storage"`) || strings.Contains(r, "/private/") {
		t.Fatal(r)
	}
	p.state.Store(int32(shared.StageStatus_STAGE_STATUS_COMPLETED))
	if r := invoke(read, "", true, 200); !strings.Contains(r, filename) || !strings.Contains(r, digest) || strings.Contains(r, "/private/") {
		t.Fatal(r)
	}
	if r := invoke(read, "", false, 200); !strings.Contains(r, "restricted") || strings.Contains(r, digest) {
		t.Fatal(r)
	}
	invoke(read+"&download=other&sha256="+digest, "", true, 409)
	invoke(read+"&download="+privateID+"&sha256=stale", "", true, 409)
	if r := invoke(read+"&download="+privateID+"&sha256="+digest, "", true, 200); r != "bytes" {
		t.Fatal(r)
	}
	p.changed.Store(true)
	if r := invoke(read, "", true, 200); !strings.Contains(r, `"state":"changed"`) {
		t.Fatalf("replaced digest %s", r)
	}
	invoke(read+"&download="+privateID+"&sha256="+digest, "", true, 409)
	if platform == "windows" {
		invoke("website/installer?app=notes&profile=first&platform=linux", "", true, 409)
		if r := invoke("website/pack", `{"key":"different-platform","app":"notes","profile":"first","platform":"linux"}`, true, 200); !strings.Contains(r, `"state":"refused"`) || p.runs.Load() != 1 {
			t.Fatal("changed target reached builder", r)
		}
	}
}
