package deployments

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	pipeline "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
	"google.golang.org/protobuf/proto"
)

func TestInstallerFileBoundOriginAndProcedure(t *testing.T) {
	const session = "test-only"
	const id = "2ced09e4-5576-4e86-970d-feb0f867f8c7"
	auth := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(session, "deployment-manager:read")}}
	r := httptest.NewRequest("GET", "/private", nil)
	r.Header.Set("X-Vrooli-Local-Session", session)
	r.RemoteAddr = "127.0.0.1:3400"
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("followed redirect to another service") }))
	defer target.Close()
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v1/desktop/installers/"+id+"/linux-amd64/inspect" || r.Method != http.MethodPost || r.Header.Get("X-Vrooli-Local-Session") != session {
			t.Error("unexpected request")
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer owner.Close()
	for _, tc := range []struct{ origin, id, target string }{
		{owner.URL, id, "linux-amd64"},
		{owner.URL, id + "/../other", "linux-amd64"},
		{owner.URL, "..", "linux-amd64"},
		{owner.URL, id, "linux-amd64?spoof"},
		{owner.URL + "?foo", id, "linux-amd64"},
		{"https://example.invalid", id, "linux-amd64"},
	} {
		client := &DesktopPackagerClient{baseURL: tc.origin}
		b := &PrivateInstaller{ID: tc.id, Target: tc.target, File: "test.AppImage", State: "completed"}
		if resp, err := client.InstallerFile(r, auth, b, false); resp != nil || (err == nil && b.State != "restricted") {
			t.Errorf("unsafe installer %v, err=%v", tc, err)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("origin called %d times, want once", n)
	}
}

func TestInstallerProjectionExposesOnlyServiceNames(t *testing.T) {
	const id = "2ced09e4-5576-4e86-970d-feb0f867f8c7"
	const done = shared.StageStatus_STAGE_STATUS_COMPLETED
	ready := &shared.PreflightReady{Ready: true, Details: []*shared.ServiceReadiness{
		{ServiceId: "api", Ready: true},
		{ServiceId: "worker--api", Message: proto.String("/private/sensitive.log")},
		{ServiceId: "resource:extra", Skipped: true},
		{ServiceId: "device--api", Message: proto.String("starting")},
		{ServiceId: "path/file"},
	}}
	stages := map[string]*pipeline.StageResult{
		"build":     {Status: done},
		"preflight": {Status: done, Details: &pipeline.StageDetails{Kind: &pipeline.StageDetails_Preflight{Preflight: &shared.PreflightResponse{Ready: ready}}}},
	}
	job := &pipeline.PipelineStatus{
		PipelineId: id, ScenarioName: "app", IdempotencyKey: proto.String(privateBuildKey("key")),
		Config: &pipeline.PipelineConfig{PlatformTargets: []string{"linux-amd64"}, LocationMode: proto.String("staging"), ArtifactTrustMode: proto.String("development-local")},
		Stages: stages, Status: done, FinalArtifacts: map[string]string{"linux-amd64": "/private/demo.AppImage"},
	}
	out, err := installerFromPipeline(job, "app", "key", id)
	if err != nil || out.File != "demo.AppImage" || strings.Join(out.Unavailable, ",") != "worker--api" ||
		strings.Join(out.Starting, ",") != "device--api" || strings.Join(out.Deferred, ",") != "resource:extra" {
		t.Fatalf("projection %+v %v", out, err)
	}
	response := connect.NewResponse(job)
	response.Header().Set("X-Vrooli-Artifact-Bytes", "413856129")
	for _, digest := range []string{strings.Repeat("a", 64), "invalid", ""} {
		response.Header().Set("X-Vrooli-Artifact-SHA256", digest)
		projected, err := installerFromResponse(response, "app", "key", id)
		want := ""
		if len(digest) == 64 {
			want = digest
		}
		if err != nil || projected.SHA256 != want || (want != "" && projected.Bytes != 413856129) || (want == "" && projected.Bytes != 0) {
			t.Fatalf("installer digest %q, want %q (%v)", projected.SHA256, want, err)
		}
	}
	job.Config.Sign = proto.Bool(true)
	if _, err := installerFromPipeline(job, "app", "key", id); err == nil {
		t.Fatal("signed job treated as private")
	}
}
