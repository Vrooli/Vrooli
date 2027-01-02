package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	hostv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host"
	hostv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host/hostv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
)

func testHostClient(t *testing.T, service host.Service) hostv1connect.HostServiceClient {
	t.Helper()
	path, handler := hostv1connect.NewHostServiceHandler(NewConnectHandler(service))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return hostv1connect.NewHostServiceClient(server.Client(), server.URL)
}

func TestTypedCatalogClientReadsSearchableTruthfulRows(t *testing.T) {
	service := host.Service{
		ListCatalogFn: func(_ context.Context, target, query string) ([]host.CatalogItem, string, error) {
			if target != "local" || query != "ffmpeg" {
				t.Fatalf("target=%q query=%q", target, query)
			}
			return []host.CatalogItem{{
				ID: "portable_ffmpeg", Kind: "tool", Name: "portable_ffmpeg",
				PlainName: "FFmpeg and FFprobe", PlainLine: "Optional private copy.",
				Description: "Pinned build", Risk: "low", Privilege: "user",
				State: "missing", StateDetail: "Not installed", CostKnown: true,
				DownloadBytes: 119467219, InstallBytes: 221044037, CostNote: "Measured cost.",
				Operations: []string{"portable_media"}, Actionability: "Review the plan.",
				Source: "portable_media", Platforms: []string{"windows"},
				ConfigSchema: map[string]any{"type": "object"},
			}}, "partial note", nil
		},
	}
	client := testHostClient(t, service)
	answer, err := client.ListHostCatalog(context.Background(), connect.NewRequest(&hostv1.ListHostCatalogRequest{Target: "local", Query: "ffmpeg"}))
	if err != nil {
		t.Fatal(err)
	}
	if answer.Msg.GetCatalogNote() != "partial note" || len(answer.Msg.GetItems()) != 1 {
		t.Fatalf("response = %+v", answer.Msg)
	}
	item := answer.Msg.GetItems()[0]
	if item.GetId() != "portable_ffmpeg" || item.GetKind() != hostv1.HostCatalogKind_HOST_CATALOG_KIND_TOOL ||
		item.GetState() != hostv1.HostCatalogState_HOST_CATALOG_STATE_MISSING ||
		len(item.GetOperations()) != 1 || item.GetOperations()[0] != hostv1.HostCatalogOperation_HOST_CATALOG_OPERATION_PORTABLE_MEDIA ||
		!item.GetCostKnown() || item.GetDownloadBytes() != 119467219 || item.GetConfigSchema() == nil {
		t.Fatalf("item = %+v", item)
	}
}

func TestTypedPortableMediaRemovalUsesExplicitOperationAndDigest(t *testing.T) {
	removal := strings.Repeat("e", 64)
	var gotPlanOperation string
	var gotApplyOperation string
	var gotApplySource host.PortableSource
	var gotApplyReview string
	service := host.Service{
		PortablePlanFn: func(_ context.Context, target, operation string, source host.PortableSource) (host.PortablePlan, host.PortableStatus, error) {
			gotPlanOperation = operation
			if target != "local" || source.Kind != "" || source.Path != "" {
				t.Fatalf("plan target=%q source=%+v", target, source)
			}
			return host.PortablePlan{
				ReviewSHA256: removal, Action: "remove", Source: "", Version: "9.1",
				DownloadBytes: 0, InstallBytes: 0, CostKnown: false, InstallDir: "/home/fixture/opt/ffmpeg",
				Files:   []string{"bin/ffmpeg.exe", "bin/ffprobe.exe"},
				Summary: "Remove verified files; extra and system files are preserved.",
				Risk:    "low", Privilege: "user",
			}, host.PortableStatus{Status: "ready", FFmpegReady: true, FFprobeReady: true, FFmpegVersion: "9.1"}, nil
		},
		PortableApplyFn: func(_ context.Context, target, operation string, source host.PortableSource, reviewDigest string, approve bool) (string, host.PortableStatus, error) {
			gotApplyOperation, gotApplySource, gotApplyReview = operation, source, reviewDigest
			if !approve || target != "local" || reviewDigest != removal {
				t.Fatalf("apply approve=%v target=%q review=%q", approve, target, reviewDigest)
			}
			return "removed", host.PortableStatus{Status: "missing", Detail: "The optional private FFmpeg copy is not installed."}, nil
		},
	}
	client := testHostClient(t, service)
	plan, err := client.PlanPortableMedia(context.Background(), connect.NewRequest(&hostv1.PlanPortableMediaRequest{
		Target: "local", Operation: hostv1.PortableMediaOperation_PORTABLE_MEDIA_OPERATION_REMOVE,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if gotPlanOperation != "remove" || plan.Msg.GetPlan().GetAction() != "remove" || plan.Msg.GetPlan().GetReviewSha256() != removal ||
		plan.Msg.GetPlan().GetSource() != hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_UNSPECIFIED ||
		plan.Msg.GetPlan().GetDownloadBytes() != 0 || plan.Msg.GetPlan().GetInstallBytes() != 0 || plan.Msg.GetPlan().GetCostKnown() {
		t.Fatalf("plan response = %+v operation=%q", plan.Msg, gotPlanOperation)
	}
	applied, err := client.ApplyPortableMedia(context.Background(), connect.NewRequest(&hostv1.ApplyPortableMediaRequest{
		Target: "local", Operation: hostv1.PortableMediaOperation_PORTABLE_MEDIA_OPERATION_REMOVE,
		ReviewSha256: removal, Approve: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if gotApplyOperation != "remove" || gotApplySource.Kind != "" || gotApplySource.Path != "" || gotApplyReview != removal {
		t.Fatalf("apply op=%q source=%+v review=%q", gotApplyOperation, gotApplySource, gotApplyReview)
	}
	if applied.Msg.GetStatus() != "removed" || applied.Msg.GetCurrent().GetStatus() != "missing" ||
		applied.Msg.GetCurrent().GetFfmpegReady() || applied.Msg.GetCurrent().GetFfprobeReady() {
		t.Fatalf("apply response = %+v", applied.Msg)
	}
	for name, request := range map[string]*hostv1.PlanPortableMediaRequest{
		"unknown operation": {Target: "local", Operation: hostv1.PortableMediaOperation(99)},
		"remove source":     {Target: "local", Operation: hostv1.PortableMediaOperation_PORTABLE_MEDIA_OPERATION_REMOVE, Source: hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_PINNED},
		"remove archive":    {Target: "local", Operation: hostv1.PortableMediaOperation_PORTABLE_MEDIA_OPERATION_REMOVE, ArchivePath: "/tmp/opencode/private.zip"},
	} {
		if _, err := client.PlanPortableMedia(context.Background(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("%s code = %v err=%v", name, connect.CodeOf(err), err)
		}
	}
}

func TestTypedPortableMediaPlanApplyRecheckFlow(t *testing.T) {
	review := strings.Repeat("d", 64)
	archive := "/tmp/opencode/private-exact-ffmpeg.zip"
	var gotSource host.PortableSource
	var gotReview string
	var applyCalled bool
	service := host.Service{
		PortablePlanFn: func(_ context.Context, target, operation string, source host.PortableSource) (host.PortablePlan, host.PortableStatus, error) {
			if target != "local" || operation != "install" {
				t.Fatalf("target = %q operation = %q", target, operation)
			}
			gotSource = source
			return host.PortablePlan{
				ReviewSHA256: review, Action: "install", Source: "local_archive",
				Version: "9.1", ArchiveSHA256: "abc", License: "GPL-3.0-or-later",
				InstallBytes: 221044037, CostKnown: true, InstallDir: "/home/fixture/ffmpeg",
				Files:   []string{"bin/ffmpeg.exe", "bin/ffprobe.exe"},
				Summary: "Review this change.", Risk: "low", Privilege: "user",
				SourceNote: "Exact local zip matching the pinned identity.",
			}, host.PortableStatus{Status: "missing", Detail: "Not installed"}, nil
		},
		PortableInspectFn: func(context.Context, string) (host.PortableStatus, error) {
			return host.PortableStatus{Status: "ready", Detail: "Verified.", FFmpegReady: true, FFprobeReady: true, FFmpegVersion: "9.1"}, nil
		},
		PortableApplyFn: func(_ context.Context, target, operation string, source host.PortableSource, reviewDigest string, approve bool) (string, host.PortableStatus, error) {
			applyCalled = true
			gotReview = reviewDigest
			if !approve || reviewDigest != review || source.Path != archive || operation != "install" {
				t.Fatalf("apply target=%q operation=%q source=%+v review=%q approve=%v", target, operation, source, reviewDigest, approve)
			}
			return "installed", host.PortableStatus{Status: "ready", FFmpegReady: true, FFprobeReady: true}, nil
		},
	}
	client := testHostClient(t, service)
	plan, err := client.PlanPortableMedia(context.Background(), connect.NewRequest(&hostv1.PlanPortableMediaRequest{
		Target: "local", Source: hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE, ArchivePath: archive,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if gotSource.Kind != "local_archive" || gotSource.Path != archive {
		t.Fatalf("plan source = %+v", gotSource)
	}
	if plan.Msg.GetPlan().GetReviewSha256() != review || plan.Msg.GetPlan().GetSource() != hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE ||
		plan.Msg.GetCurrent().GetStatus() != "missing" {
		t.Fatalf("plan response = %+v", plan.Msg)
	}
	if strings.Contains(plan.Msg.String(), archive) {
		t.Fatalf("plan response echoed private path: %v", plan.Msg)
	}

	if _, err := client.PlanPortableMedia(context.Background(), connect.NewRequest(&hostv1.PlanPortableMediaRequest{
		Target: "local", Source: hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE, ArchivePath: "",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing archive path code = %v", connect.CodeOf(err))
	}
	if _, err := client.ApplyPortableMedia(context.Background(), connect.NewRequest(&hostv1.ApplyPortableMediaRequest{
		Target: "local", Source: hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE, ArchivePath: archive, ReviewSha256: review, Approve: false,
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition || applyCalled {
		t.Fatalf("unapproved apply code = %v called=%v", connect.CodeOf(err), applyCalled)
	}
	applied, err := client.ApplyPortableMedia(context.Background(), connect.NewRequest(&hostv1.ApplyPortableMediaRequest{
		Target: "local", Source: hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE, ArchivePath: archive, ReviewSha256: review, Approve: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !applyCalled || gotReview != review || applied.Msg.GetStatus() != "installed" || applied.Msg.GetCurrent().GetStatus() != "ready" {
		t.Fatalf("apply response = %+v review=%q", applied.Msg, gotReview)
	}
	recheck, err := client.RecheckPortableMedia(context.Background(), connect.NewRequest(&hostv1.RecheckPortableMediaRequest{Target: "local"}))
	if err != nil {
		t.Fatal(err)
	}
	if recheck.Msg.GetCurrent().GetStatus() != "ready" || !recheck.Msg.GetCurrent().GetFfmpegReady() || !recheck.Msg.GetCurrent().GetFfprobeReady() {
		t.Fatalf("recheck = %+v", recheck.Msg)
	}
}

func TestTypedAccountToolPlanAndApplyBindExactLocalNameAndDigest(t *testing.T) {
	digest := strings.Repeat("1", 64)
	var gotTarget, gotName, gotReview string
	var applyCalls int
	service := host.Service{
		AccountToolReviewFn: func(_ context.Context, target, name string) (host.AccountToolPlan, error) {
			gotTarget, gotName = target, name
			if target != "local" || name != "node" {
				t.Fatalf("review target=%q name=%q", target, name)
			}
			return host.AccountToolPlan{
				Name: "node", Version: "22.14.0", Action: "install",
				SHA256: strings.Repeat("a", 64), ReviewSHA256: digest,
				DownloadBytes: 1000, InstalledBytes: 800, RequiredBytes: 1200,
			}, nil
		},
		AccountToolApplyFn: func(_ context.Context, target, name, review string, approve bool) (host.AccountToolPlan, error) {
			applyCalls++
			gotTarget, gotName, gotReview = target, name, review
			if !approve || target != "local" || name != "node" || review != digest {
				t.Fatalf("apply target=%q name=%q review=%q approve=%v", target, name, review, approve)
			}
			return host.AccountToolPlan{
				Name: "node", Version: "22.14.0", Action: "keep",
				SHA256: strings.Repeat("a", 64), ReviewSHA256: digest,
				DownloadBytes: 1000, InstalledBytes: 800, RequiredBytes: 1200,
			}, nil
		},
	}
	client := testHostClient(t, service)
	plan, err := client.PlanAccountTool(context.Background(), connect.NewRequest(&hostv1.PlanAccountToolRequest{Target: "local", Name: "node"}))
	if err != nil {
		t.Fatal(err)
	}
	if gotTarget != "local" || gotName != "node" {
		t.Fatalf("review target=%q name=%q", gotTarget, gotName)
	}
	got := plan.Msg.GetPlan()
	if got.GetName() != "node" || got.GetVersion() != "22.14.0" || got.GetAction() != "install" ||
		got.GetSha256() != strings.Repeat("a", 64) || got.GetReviewSha256() != digest ||
		got.GetDownloadBytes() != 1000 || got.GetInstalledBytes() != 800 || got.GetRequiredBytes() != 1200 {
		t.Fatalf("plan = %+v", got)
	}
	if _, err := client.ApplyAccountTool(context.Background(), connect.NewRequest(&hostv1.ApplyAccountToolRequest{
		Target: "local", Name: "node", ReviewSha256: digest, Approve: false,
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition || applyCalls != 0 {
		t.Fatalf("unapproved apply code=%v calls=%d", connect.CodeOf(err), applyCalls)
	}
	if _, err := client.ApplyAccountTool(context.Background(), connect.NewRequest(&hostv1.ApplyAccountToolRequest{
		Target: "local", Name: "node", ReviewSha256: "not-a-digest", Approve: true,
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition || applyCalls != 0 {
		t.Fatalf("malformed digest apply code=%v calls=%d", connect.CodeOf(err), applyCalls)
	}
	applied, err := client.ApplyAccountTool(context.Background(), connect.NewRequest(&hostv1.ApplyAccountToolRequest{
		Target: "local", Name: "node", ReviewSha256: digest, Approve: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if applyCalls != 1 || gotReview != digest || gotTarget != "local" || gotName != "node" {
		t.Fatalf("apply calls=%d review=%q target=%q name=%q", applyCalls, gotReview, gotTarget, gotName)
	}
	current := applied.Msg.GetCurrent()
	if current.GetAction() != "keep" || current.GetName() != "node" || current.GetReviewSha256() != digest {
		t.Fatalf("current = %+v", current)
	}
}

func TestTypedCatalogMapsAccountToolOperation(t *testing.T) {
	service := host.Service{
		ListCatalogFn: func(context.Context, string, string) ([]host.CatalogItem, string, error) {
			return []host.CatalogItem{{
				ID: "tool:node", Kind: "tool", Name: "node",
				Operations: []string{"account_tool"}, Actionability: "Review the plan.",
			}}, "", nil
		},
	}
	client := testHostClient(t, service)
	answer, err := client.ListHostCatalog(context.Background(), connect.NewRequest(&hostv1.ListHostCatalogRequest{Target: "local"}))
	if err != nil {
		t.Fatal(err)
	}
	items := answer.Msg.GetItems()
	if len(items) != 1 || len(items[0].GetOperations()) != 1 ||
		items[0].GetOperations()[0] != hostv1.HostCatalogOperation_HOST_CATALOG_OPERATION_ACCOUNT_TOOL {
		t.Fatalf("items = %+v", items)
	}
}
