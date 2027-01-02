package permissionowners

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
	ffmpeg "github.com/vrooli/vrooli/internal/tools/ffmpeg"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	hostdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
)

type fakePortableOwner struct {
	supported         bool
	inspection        ffmpeg.Inspection
	plan              ffmpeg.InstallPlan
	planErr           error
	applyErr          error
	inspectErr        error
	afterApply        ffmpeg.Inspection
	planCalls         int
	applyCalls        int
	lastSource        ffmpeg.Source
	lastApproval      ffmpeg.Approval
	removalPlan       ffmpeg.RemovalPlan
	removalPlanErr    error
	removalApplyErr   error
	afterRemoval      ffmpeg.Inspection
	removalPlanCalls  int
	removalApplyCalls int
	lastRemoval       ffmpeg.RemovalApproval
	events            []string
}

func (f *fakePortableOwner) Supported(goos, goarch string) bool { return f.supported }

func (f *fakePortableOwner) Inspect(context.Context) (ffmpeg.Inspection, error) {
	if f.inspectErr != nil {
		return ffmpeg.Inspection{}, f.inspectErr
	}
	return f.inspection, nil
}

func (f *fakePortableOwner) Plan(_ context.Context, source ffmpeg.Source) (ffmpeg.InstallPlan, error) {
	f.planCalls++
	f.events = append(f.events, "plan")
	f.lastSource = source
	if f.planErr != nil {
		return ffmpeg.InstallPlan{}, f.planErr
	}
	plan := f.plan
	plan.SourceKind = string(source.Kind)
	plan.SourcePath = source.Path
	return plan, nil
}

func (f *fakePortableOwner) Apply(_ context.Context, source ffmpeg.Source, approval ffmpeg.Approval, _ *http.Client) (ffmpeg.Receipt, error) {
	f.applyCalls++
	f.events = append(f.events, "apply")
	f.lastSource = source
	f.lastApproval = approval
	if f.applyErr != nil {
		return ffmpeg.Receipt{}, f.applyErr
	}
	f.inspection = f.afterApply
	return ffmpeg.Receipt{Action: ffmpeg.ActionInstalled, Verified: true, ReviewedDigest: approval.ReviewedDigest}, nil
}

func (f *fakePortableOwner) PlanRemoval(context.Context) (ffmpeg.RemovalPlan, error) {
	f.removalPlanCalls++
	f.events = append(f.events, "plan_removal")
	if f.removalPlanErr != nil {
		return ffmpeg.RemovalPlan{}, f.removalPlanErr
	}
	return f.removalPlan, nil
}

func (f *fakePortableOwner) ApplyRemoval(_ context.Context, approval ffmpeg.RemovalApproval) (ffmpeg.RemovalReceipt, error) {
	f.removalApplyCalls++
	f.events = append(f.events, "apply_removal")
	f.lastRemoval = approval
	if f.removalApplyErr != nil {
		return ffmpeg.RemovalReceipt{}, f.removalApplyErr
	}
	f.inspection = f.afterRemoval
	return ffmpeg.RemovalReceipt{Action: ffmpeg.ActionRemoved, Removed: true, ReviewedDigest: approval.ReviewedDigest, Detail: "extra and unrelated files preserved"}, nil
}

func useFakePortable(t *testing.T, owner *fakePortableOwner, supportedPlatform bool) {
	t.Helper()
	previousOwner, previousPlatform := PortableOwner, PortableOSArch
	PortableOwner = owner
	PortableOSArch = func() (string, string) {
		if supportedPlatform {
			return "windows", "amd64"
		}
		return "linux", "amd64"
	}
	t.Cleanup(func() { PortableOwner, PortableOSArch = previousOwner, previousPlatform })
}

func fixturePlan(digest string) ffmpeg.InstallPlan {
	return ffmpeg.InstallPlan{
		Action: ffmpeg.ActionInstall, Version: ffmpeg.Version, Root: "/home/fixture/opt/ffmpeg-portable/9.1-windows-x64",
		ArchiveSHA256: ffmpeg.ArchiveSHA256, ArchiveSizeBytes: 1000, TreeBytes: 800,
		LicenseID: ffmpeg.LicenseID, SystemPathChanges: false,
		Files:          []ffmpeg.PlanFile{{Role: "ffmpeg", Path: "bin/ffmpeg.exe"}, {Role: "ffprobe", Path: "bin/ffprobe.exe"}},
		ReviewedDigest: digest,
	}
}

func TestPortableMediaPlanAndExplicitApplyBindExactArchivePath(t *testing.T) {
	digest := strings.Repeat("a", 64)
	owner := &fakePortableOwner{
		supported:  true,
		inspection: ffmpeg.Inspection{State: ffmpeg.StateMissing, Version: ffmpeg.Version},
		plan:       fixturePlan(digest),
		afterApply: ffmpeg.Inspection{State: ffmpeg.StateInstalled, Version: ffmpeg.Version, Root: "/home/fixture/opt/ffmpeg-portable/9.1-windows-x64"},
	}
	useFakePortable(t, owner, true)
	archive := "/tmp/opencode/exact-ffmpeg.zip"
	ctx := context.Background()

	plan, current, err := portablePlan(ctx, "local", "install", hostdomain.PortableSource{Kind: "local_archive", Path: archive})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ReviewSHA256 != digest || plan.Source != "local_archive" || plan.Action != "install" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.DownloadBytes != 0 || plan.InstallBytes != 800 || !plan.CostKnown || plan.NetworkRequired {
		t.Fatalf("local archive cost = %+v", plan)
	}
	if owner.lastSource.Kind != ffmpeg.SourceLocalZip || owner.lastSource.Path != archive {
		t.Fatalf("plan source = %+v", owner.lastSource)
	}
	if current.Status != "missing" {
		t.Fatalf("current = %+v", current)
	}
	if strings.Contains(fmt.Sprintf("%+v %+v", plan, current), archive) {
		t.Fatalf("plan leaked private archive path: %+v", plan)
	}

	if _, _, err := portableApply(ctx, "local", "install", hostdomain.PortableSource{Kind: "local_archive", Path: archive}, digest, false); err == nil {
		t.Fatal("apply without approve succeeded")
	}
	if owner.applyCalls != 0 {
		t.Fatalf("apply called %d times before approval", owner.applyCalls)
	}
	if _, _, err := portableApply(ctx, "local", "install", hostdomain.PortableSource{Kind: "local_archive", Path: archive}, strings.Repeat("b", 64), true); err == nil || owner.applyCalls != 0 {
		t.Fatal("apply accepted a mismatched review digest")
	}

	status, applied, err := portableApply(ctx, "local", "install", hostdomain.PortableSource{Kind: "local_archive", Path: archive}, digest, true)
	if err != nil {
		t.Fatal(err)
	}
	if status != "installed" || applied.Status != "ready" || !applied.FFmpegReady || !applied.FFprobeReady {
		t.Fatalf("status=%q applied=%+v", status, applied)
	}
	if owner.lastApproval.ReviewedDigest != digest || owner.lastSource.Path != archive || owner.applyCalls != 1 {
		t.Fatalf("owner apply = %+v calls=%d source=%+v", owner.lastApproval, owner.applyCalls, owner.lastSource)
	}
	if strings.Contains(fmt.Sprintf("%+v", applied), archive) {
		t.Fatalf("status leaked archive path: %+v", applied)
	}
}

func TestPortableMediaPinnedCatalogAndUnsupportedPlatform(t *testing.T) {
	owner := &fakePortableOwner{supported: true, inspection: ffmpeg.Inspection{State: ffmpeg.StateMissing, Version: ffmpeg.Version}}
	useFakePortable(t, owner, true)
	catalog, err := portableCatalog(context.Background(), "local")
	if err != nil {
		t.Fatal(err)
	}
	if !catalog.Supported || catalog.State != "missing" || !catalog.CostKnown || catalog.DownloadBytes == 0 || catalog.InstallBytes == 0 {
		t.Fatalf("catalog = %+v", catalog)
	}
	if strings.Contains(catalog.CostNote, "https://") {
		t.Fatalf("cost note leaked URL: %q", catalog.CostNote)
	}

	unsupported := &fakePortableOwner{supported: false}
	useFakePortable(t, unsupported, false)
	catalog, err = portableCatalog(context.Background(), "local")
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Supported || catalog.State != "not_applicable" {
		t.Fatalf("unsupported catalog = %+v", catalog)
	}
	if _, _, err := portablePlan(context.Background(), "local", "install", hostdomain.PortableSource{Kind: "pinned"}); err == nil {
		t.Fatal("unsupported platform planned")
	}
	if unsupported.planCalls != 0 {
		t.Fatalf("owner plan called on unsupported platform")
	}
	if _, err := portableInspect(context.Background(), "remote"); err == nil {
		t.Fatal("remote target accepted")
	}
}

func TestPortableMediaErrorsRedactPrivatePath(t *testing.T) {
	secret := "/tmp/opencode/private-name-ffmpeg.zip"
	owner := &fakePortableOwner{supported: true, planErr: fmt.Errorf("verify local ffmpeg archive %s: digest mismatch", secret)}
	useFakePortable(t, owner, true)
	_, _, err := portablePlan(context.Background(), "local", "install", hostdomain.PortableSource{Kind: "local_archive", Path: secret})
	if err == nil {
		t.Fatal("expected local archive error")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "private-name") {
		t.Fatalf("error leaked private path: %v", err)
	}

	owner.planErr = nil
	owner.plan = fixturePlan(strings.Repeat("c", 64))
	owner.applyErr = fmt.Errorf("write %s failed", secret)
	_, _, err = portableApply(context.Background(), "local", "install", hostdomain.PortableSource{Kind: "local_archive", Path: secret}, strings.Repeat("c", 64), true)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("apply error = %v", err)
	}
	owner.inspectErr = errors.New("inspect /tmp/private failed")
	status, err := portableInspect(context.Background(), "local")
	if err != nil || status.Status != "not_known" || strings.Contains(status.Detail, "/tmp") {
		t.Fatalf("inspect status = %+v err=%v", status, err)
	}
}

func removalHumanContext() context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator-1", Verified: true,
		Source: identity.SourceScenarioAuthenticator, Scopes: []string{authz.MutationCapability},
	})
}

func TestPortableMediaRemovalRequiresOwnFreshApprovalAndPreservesState(t *testing.T) {
	installDigest := strings.Repeat("a", 64)
	removalDigest := strings.Repeat("e", 64)
	owner := &fakePortableOwner{
		supported:  true,
		inspection: ffmpeg.Inspection{State: ffmpeg.StateInstalled, Version: ffmpeg.Version, Root: "/home/fixture/opt/ffmpeg-portable/9.1-windows-x64", Owned: true},
		removalPlan: ffmpeg.RemovalPlan{
			ProfileID: ffmpeg.ProfileID, ToolName: ffmpeg.ToolName, Root: "/home/fixture/opt/ffmpeg-portable/9.1-windows-x64",
			State: string(ffmpeg.StateInstalled), ObservedTreeSHA256: strings.Repeat("f", 64), ReviewedDigest: removalDigest,
		},
		afterRemoval: ffmpeg.Inspection{State: ffmpeg.StateMissing, Version: ffmpeg.Version},
	}
	useFakePortable(t, owner, true)
	ctx := removalHumanContext()

	plan, current, err := portablePlan(ctx, "local", "remove", hostdomain.PortableSource{})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Action != "remove" || plan.ReviewSHA256 != removalDigest || plan.Source != "" || plan.CostKnown ||
		plan.DownloadBytes != 0 || plan.InstallBytes != 0 || plan.NetworkRequired || plan.SystemChanges || plan.PathChanges {
		t.Fatalf("removal plan = %+v", plan)
	}
	if current.Status != "ready" || !current.FFmpegReady {
		t.Fatalf("current before removal = %+v", current)
	}
	if !strings.Contains(plan.Summary, "preserved") || owner.removalPlanCalls != 1 || owner.planCalls != 0 {
		t.Fatalf("summary=%q removalPlans=%d plans=%d", plan.Summary, owner.removalPlanCalls, owner.planCalls)
	}

	// Unknown operation, conflicting source/path and non-local targets are refused.
	if _, _, err := portablePlan(ctx, "local", "delete", hostdomain.PortableSource{}); err == nil {
		t.Fatal("unknown operation planned")
	}
	if _, _, err := portablePlan(ctx, "local", "remove", hostdomain.PortableSource{Kind: "pinned"}); err == nil {
		t.Fatal("remove with pinned source planned")
	}
	if _, _, err := portablePlan(ctx, "local", "remove", hostdomain.PortableSource{Kind: "local_archive", Path: "/tmp/x.zip"}); err == nil {
		t.Fatal("remove with archive path planned")
	}
	if _, _, err := portablePlan(ctx, "remote", "remove", hostdomain.PortableSource{}); err == nil {
		t.Fatal("remote removal planned")
	}

	// Plan removal calls owner only; apply requires approve, human, and the
	// removal digest. An installation digest never reaches removal or install.
	if _, _, err := portableApply(ctx, "local", "remove", hostdomain.PortableSource{}, removalDigest, false); err == nil {
		t.Fatal("unapproved removal succeeded")
	}
	if _, _, err := portableApply(context.Background(), "local", "remove", hostdomain.PortableSource{}, removalDigest, true); err == nil {
		t.Fatal("anonymous removal succeeded")
	}
	readOnly := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator-1", Verified: true,
		Source: identity.SourceScenarioAuthenticator, Scopes: []string{"vrooli-onboarding:read"},
	})
	if _, _, err := portableApply(readOnly, "local", "remove", hostdomain.PortableSource{}, removalDigest, true); err == nil {
		t.Fatal("read-only human removal succeeded")
	}
	agent := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorAgent, Subject: "run-1", Verified: true,
		Source: identity.SourceAgentProvenance, Scopes: []string{authz.MutationCapability},
	})
	if _, _, err := portableApply(agent, "local", "remove", hostdomain.PortableSource{}, removalDigest, true); err == nil {
		t.Fatal("agent removal succeeded")
	}
	if _, _, err := portableApply(ctx, "local", "remove", hostdomain.PortableSource{}, installDigest, true); err == nil {
		t.Fatal("install digest removed portable media")
	}
	if owner.removalApplyCalls != 0 || owner.applyCalls != 0 {
		t.Fatalf("removal apply called before valid approval: removal=%d install=%d", owner.removalApplyCalls, owner.applyCalls)
	}

	status, after, err := portableApply(ctx, "local", "remove", hostdomain.PortableSource{}, removalDigest, true)
	if err != nil {
		t.Fatal(err)
	}
	if status != "removed" || after.Status != "missing" || after.FFmpegReady || after.FFprobeReady {
		t.Fatalf("status=%q after=%+v", status, after)
	}
	if owner.removalApplyCalls != 1 || owner.lastRemoval.ReviewedDigest != removalDigest || owner.applyCalls != 0 || owner.planCalls != 0 {
		t.Fatalf("calls removal=%d install=%d plan=%d approval=%+v", owner.removalApplyCalls, owner.applyCalls, owner.planCalls, owner.lastRemoval)
	}
	if got := strings.Join(owner.events, ","); !strings.Contains(got, "plan_removal,apply_removal") {
		t.Fatalf("expected recheck before remove, events = %q", got)
	}
}

func TestPortableMediaRemovalRejectsChangedStateAndReportsMissingOnly(t *testing.T) {
	removalDigest := strings.Repeat("9", 64)
	owner := &fakePortableOwner{
		supported:  true,
		inspection: ffmpeg.Inspection{State: ffmpeg.StateInstalled, Version: ffmpeg.Version},
		removalPlan: ffmpeg.RemovalPlan{
			ProfileID: ffmpeg.ProfileID, Root: "/home/fixture/opt/ffmpeg-portable/9.1-windows-x64",
			State: string(ffmpeg.StateInstalled), ReviewedDigest: removalDigest,
		},
		// Honest state: the owner claims removal but inspection still sees files.
		afterRemoval: ffmpeg.Inspection{State: ffmpeg.StateInstalled, Version: ffmpeg.Version},
	}
	useFakePortable(t, owner, true)
	ctx := removalHumanContext()
	if _, _, err := portableApply(ctx, "local", "remove", hostdomain.PortableSource{}, removalDigest, true); err == nil {
		t.Fatal("removal with remaining files succeeded")
	}

	owner.removalPlanErr = ffmpeg.ErrDrift
	if _, _, err := portablePlan(ctx, "local", "remove", hostdomain.PortableSource{}); err == nil || strings.Contains(err.Error(), "/home") {
		t.Fatalf("drift removal error = %v", err)
	}
	owner.removalPlanErr = nil
	owner.removalApplyErr = fmt.Errorf("%w: %s", ffmpeg.ErrPlanChanged, "/secret/path")
	if _, _, err := portableApply(ctx, "local", "remove", hostdomain.PortableSource{}, removalDigest, true); err == nil || strings.Contains(err.Error(), "/secret") {
		t.Fatalf("changed removal error = %v", err)
	}
}

func TestHostWiringExposesPortableCatalogWithoutCheckout(t *testing.T) {
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	owner := &fakePortableOwner{supported: true, inspection: ffmpeg.Inspection{State: ffmpeg.StateMissing, Version: ffmpeg.Version}}
	useFakePortable(t, owner, true)
	items, _, err := Host().ListCatalog(context.Background(), "local", "portable_ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.ID == "portable_ffmpeg" && len(item.Operations) == 1 && item.Operations[0] == "portable_media" {
			found = true
		}
	}
	if !found {
		t.Fatalf("portable catalog = %+v", items)
	}
}
