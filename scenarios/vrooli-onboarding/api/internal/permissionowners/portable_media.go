package permissionowners

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/internal/config"
	ffmpeg "github.com/vrooli/vrooli/internal/tools/ffmpeg"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	hostdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcatalog"
)

// PortableMediaOwner is the narrow seam over the shared portable-media owner.
// It exists so independent tests can supply a fixture without a Windows host or
// a real archive.
type PortableMediaOwner interface {
	Supported(goos, goarch string) bool
	Inspect(ctx context.Context) (ffmpeg.Inspection, error)
	Plan(ctx context.Context, source ffmpeg.Source) (ffmpeg.InstallPlan, error)
	Apply(ctx context.Context, source ffmpeg.Source, approval ffmpeg.Approval, client *http.Client) (ffmpeg.Receipt, error)
	PlanRemoval(ctx context.Context) (ffmpeg.RemovalPlan, error)
	ApplyRemoval(ctx context.Context, approval ffmpeg.RemovalApproval) (ffmpeg.RemovalReceipt, error)
}

type hostPortableMediaOwner struct{}

func portableMediaHome() (string, error) {
	home, err := config.HomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve portable media home: %w", err)
	}
	return home, nil
}

func (hostPortableMediaOwner) Supported(goos, goarch string) bool {
	return ffmpeg.SupportedPlatform(goos, goarch)
}

func (hostPortableMediaOwner) Inspect(ctx context.Context) (ffmpeg.Inspection, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.Inspection{}, err
	}
	return ffmpeg.Inspect(ctx, home)
}

func (hostPortableMediaOwner) Plan(ctx context.Context, source ffmpeg.Source) (ffmpeg.InstallPlan, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.InstallPlan{}, err
	}
	return ffmpeg.Plan(ctx, ffmpeg.PlanRequest{Home: home, Source: source})
}

func (hostPortableMediaOwner) Apply(ctx context.Context, source ffmpeg.Source, approval ffmpeg.Approval, client *http.Client) (ffmpeg.Receipt, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.Receipt{}, err
	}
	return ffmpeg.Apply(ctx, ffmpeg.ApplyRequest{Home: home, Source: source, Approval: approval, HTTPClient: client})
}

func (hostPortableMediaOwner) PlanRemoval(ctx context.Context) (ffmpeg.RemovalPlan, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.RemovalPlan{}, err
	}
	return ffmpeg.PlanRemoval(ctx, home)
}

func (hostPortableMediaOwner) ApplyRemoval(ctx context.Context, approval ffmpeg.RemovalApproval) (ffmpeg.RemovalReceipt, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.RemovalReceipt{}, err
	}
	return ffmpeg.ApplyRemoval(ctx, ffmpeg.RemovalRequest{Home: home, Approval: approval})
}

// Test seams for the portable owner and platform.
var (
	PortableOwner  PortableMediaOwner = hostPortableMediaOwner{}
	PortableOSArch                    = func() (string, string) { return runtime.GOOS, runtime.GOARCH }
)

func portableSupported() bool {
	goos, goarch := PortableOSArch()
	return PortableOwner.Supported(goos, goarch)
}

func requireLocalTarget(target string) error {
	if strings.TrimSpace(target) != "local" {
		return errors.New("portable FFmpeg is available only on the local host control plane")
	}
	return nil
}

func hostCatalogList(ctx context.Context, target, query string) ([]hostdomain.CatalogItem, string, error) {
	portable, _ := portableCatalog(ctx, target)
	items, note, err := hostcatalog.List(ctx, target, query, portable)
	return items, note, err
}

func portableCatalog(ctx context.Context, target string) (hostdomain.PortableCatalog, error) {
	if err := requireLocalTarget(target); err != nil {
		return hostdomain.PortableCatalog{
			Supported: false, State: "not_applicable",
			Detail: "Portable FFmpeg is managed on the computer where it is installed.",
		}, nil
	}
	if !portableSupported() {
		return hostdomain.PortableCatalog{
			Supported: false, State: "not_applicable",
			Detail: "Portable FFmpeg is available for Windows x64 in this release.",
		}, nil
	}
	inspection, err := PortableOwner.Inspect(ctx)
	if err != nil {
		return hostdomain.PortableCatalog{
			Supported: true, State: "not_known",
			Detail: "Vrooli could not check the optional FFmpeg folder.", Remediation: "Try again.",
		}, nil
	}
	status := mapInspection(inspection)
	artifact := ffmpeg.PinnedArtifact()
	costNote := fmt.Sprintf("Download %s; uses %s in your own folder plus temporary space. License: %s.",
		humanMB(artifact.ArchiveSize), humanMB(artifact.TreeBytes), artifact.LicenseID)
	return hostdomain.PortableCatalog{
		Supported: true, State: catalogState(status.Status), Detail: status.Detail, Remediation: status.Remediation,
		CostKnown: true, DownloadBytes: uint64(maxInt64(artifact.ArchiveSize)), InstallBytes: uint64(maxInt64(artifact.TreeBytes)), CostNote: costNote,
	}, nil
}

func catalogState(status string) string {
	switch status {
	case "ready":
		return "ready"
	case "missing":
		return "missing"
	case "drifted":
		return "content_mismatch"
	case "not_applicable":
		return "not_applicable"
	default:
		return "not_known"
	}
}

func portableInspect(ctx context.Context, target string) (hostdomain.PortableStatus, error) {
	if err := requireLocalTarget(target); err != nil {
		return hostdomain.PortableStatus{}, err
	}
	if !portableSupported() {
		return hostdomain.PortableStatus{
			Status: "not_applicable", Detail: "Portable FFmpeg is available for Windows x64 in this release.",
		}, nil
	}
	inspection, err := PortableOwner.Inspect(ctx)
	if err != nil {
		return hostdomain.PortableStatus{
			Status: "not_known", Detail: "Vrooli could not check the optional FFmpeg folder.", Remediation: "Try again.",
		}, nil
	}
	return mapInspection(inspection), nil
}

func mapInspection(inspection ffmpeg.Inspection) hostdomain.PortableStatus {
	status := hostdomain.PortableStatus{
		InstallDir: inspection.Root, License: ffmpeg.LicenseID,
		SystemChanges: false, PathChanges: false,
	}
	switch inspection.State {
	case ffmpeg.StateInstalled:
		status.Status = "ready"
		status.Detail = "Pinned FFmpeg and FFprobe are verified in your own folder."
		status.FFmpegReady = true
		status.FFprobeReady = true
		status.FFmpegVersion = ffmpeg.Version
		status.FFprobeVersion = ffmpeg.Version
	case ffmpeg.StateMissing:
		status.Status = "missing"
		status.Detail = "The optional private FFmpeg and FFprobe copy is not installed."
		status.Remediation = "Review the typed plan to add it to your own folder."
	case ffmpeg.StateDrift:
		status.Status = "drifted"
		status.Detail = "The existing FFmpeg folder differs from the approved copy."
		status.Remediation = "Vrooli will not overwrite or adopt it. Use controlled removal or move it yourself."
	case ffmpeg.StateUnmanaged:
		status.Status = "drifted"
		status.Detail = "An existing folder at the managed location is not owned by Vrooli."
		status.Remediation = "Vrooli preserves it. Remove or move it yourself before reviewing this change."
	default:
		status.Status = "not_known"
		status.Detail = "Vrooli could not check the optional FFmpeg folder."
		status.Remediation = "Try again."
	}
	return status
}

func portableOperation(operation string, source hostdomain.PortableSource) (string, error) {
	switch strings.TrimSpace(operation) {
	case "", "install":
		return "install", nil
	case "remove":
		if source.Kind != "" || strings.TrimSpace(source.Path) != "" {
			return "", errors.New("removal takes no source or archive path")
		}
		return "remove", nil
	default:
		return "", errors.New("choose install or remove")
	}
}

func portablePlan(ctx context.Context, target, operation string, source hostdomain.PortableSource) (hostdomain.PortablePlan, hostdomain.PortableStatus, error) {
	if err := requireLocalTarget(target); err != nil {
		return hostdomain.PortablePlan{}, hostdomain.PortableStatus{}, err
	}
	if !portableSupported() {
		return hostdomain.PortablePlan{}, hostdomain.PortableStatus{}, errors.New("Portable FFmpeg is available for Windows x64 in this release.")
	}
	operation, err := portableOperation(operation, source)
	if err != nil {
		return hostdomain.PortablePlan{}, hostdomain.PortableStatus{}, err
	}
	if operation == "remove" {
		plan, err := PortableOwner.PlanRemoval(ctx)
		if err != nil {
			return hostdomain.PortablePlan{}, hostdomain.PortableStatus{}, portableRemovalError(err)
		}
		current, _ := portableInspect(ctx, target)
		return mapRemovalPlan(plan), current, nil
	}
	offered, err := portableSource(source)
	if err != nil {
		return hostdomain.PortablePlan{}, hostdomain.PortableStatus{}, err
	}
	plan, err := PortableOwner.Plan(ctx, offered)
	if err != nil {
		return hostdomain.PortablePlan{}, hostdomain.PortableStatus{}, portablePlanError(err, offered)
	}
	current, _ := portableInspect(ctx, target)
	return mapPlan(plan, offered), current, nil
}

func portableApply(ctx context.Context, target, operation string, source hostdomain.PortableSource, review string, approve bool) (string, hostdomain.PortableStatus, error) {
	if !approve {
		return "", hostdomain.PortableStatus{}, errors.New("confirm the reviewed change before applying")
	}
	if err := requireLocalTarget(target); err != nil {
		return "", hostdomain.PortableStatus{}, err
	}
	if !portableSupported() {
		return "", hostdomain.PortableStatus{}, errors.New("Portable FFmpeg is available for Windows x64 in this release.")
	}
	operation, err := portableOperation(operation, source)
	if err != nil {
		return "", hostdomain.PortableStatus{}, err
	}
	review = strings.ToLower(strings.TrimSpace(review))
	if operation == "remove" {
		if err := authorizePortableRemoval(ctx); err != nil {
			return "", hostdomain.PortableStatus{}, err
		}
		// Recompute the removal plan and require its own fresh digest. An
		// installation approval digest never authorizes or reaches removal.
		plan, err := PortableOwner.PlanRemoval(ctx)
		if err != nil {
			return "", hostdomain.PortableStatus{}, portableRemovalError(err)
		}
		if !strings.EqualFold(plan.ReviewedDigest, review) {
			return "", hostdomain.PortableStatus{}, errors.New("The reviewed removal is no longer current. Review it again before applying.")
		}
		receipt, err := PortableOwner.ApplyRemoval(ctx, ffmpeg.RemovalApproval{ReviewedDigest: review})
		if err != nil {
			return "", hostdomain.PortableStatus{}, portableRemovalError(err)
		}
		if !receipt.Removed || receipt.Action != ffmpeg.ActionRemoved {
			return "", hostdomain.PortableStatus{}, errors.New("The portable FFmpeg removal did not complete. Recheck the folder before retrying.")
		}
		current, _ := portableInspect(ctx, target)
		if current.Status != "missing" {
			return "", hostdomain.PortableStatus{}, errors.New("The portable FFmpeg folder still shows files after removal. Recheck before retrying.")
		}
		return "removed", current, nil
	}
	offered, err := portableSource(source)
	if err != nil {
		return "", hostdomain.PortableStatus{}, err
	}
	// Recompute from the same exact source and archive path before any write.
	plan, err := PortableOwner.Plan(ctx, offered)
	if err != nil {
		return "", hostdomain.PortableStatus{}, portablePlanError(err, offered)
	}
	if !strings.EqualFold(plan.ReviewedDigest, review) {
		return "", hostdomain.PortableStatus{}, errors.New("The reviewed plan is no longer current. Review it again before applying.")
	}
	receipt, err := PortableOwner.Apply(ctx, offered, ffmpeg.Approval{ReviewedDigest: review}, nil)
	if err != nil {
		return "", hostdomain.PortableStatus{}, portableApplyError(err)
	}
	current, _ := portableInspect(ctx, target)
	status := "installed"
	if receipt.Action == ffmpeg.ActionAlreadyPresent {
		status = "already_installed"
	}
	return status, current, nil
}

func authorizePortableRemoval(ctx context.Context) error {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() || !principal.IsVerified() || principal.Subject == "" {
		return errors.New("a verified person at this computer has to approve removing portable FFmpeg")
	}
	if err := authz.RequireMutation(ctx); err != nil {
		return errors.New("a verified person at this computer has to approve removing portable FFmpeg")
	}
	return nil
}

func portableSource(source hostdomain.PortableSource) (ffmpeg.Source, error) {
	switch source.Kind {
	case "", "pinned":
		return ffmpeg.Source{Kind: ffmpeg.SourceHTTPS}, nil
	case "local_archive":
		path := strings.TrimSpace(source.Path)
		if path == "" {
			return ffmpeg.Source{}, errors.New("choose the exact local archive file")
		}
		if !filepath.IsAbs(path) {
			return ffmpeg.Source{}, errors.New("choose an absolute path to the exact local archive file")
		}
		return ffmpeg.Source{Kind: ffmpeg.SourceLocalZip, Path: path}, nil
	default:
		return ffmpeg.Source{}, errors.New("choose the pinned release or an exact local archive")
	}
}

func mapPlan(plan ffmpeg.InstallPlan, source ffmpeg.Source) hostdomain.PortablePlan {
	action := plan.Action
	switch action {
	case ffmpeg.ActionInstall:
		action = "install"
	case ffmpeg.ActionAlreadyPresent:
		action = "keep"
	default:
		action = "blocked"
	}
	sourceKind := "pinned"
	if source.Kind == ffmpeg.SourceLocalZip {
		sourceKind = "local_archive"
	}
	download := uint64(0)
	networkRequired := source.Kind == ffmpeg.SourceHTTPS && plan.Action == ffmpeg.ActionInstall
	if networkRequired {
		download = uint64(maxInt64(plan.ArchiveSizeBytes))
	}
	installBytes := uint64(maxInt64(plan.TreeBytes))
	files := make([]string, 0, 2)
	for _, file := range plan.Files {
		if file.Role == "ffmpeg" || file.Role == "ffprobe" {
			files = append(files, file.Path)
		}
	}
	if len(files) == 0 {
		files = []string{"bin/ffmpeg.exe", "bin/ffprobe.exe"}
	}
	summary := "Installs FFmpeg 9.1 and FFprobe in your own folder. No PATH or registry changes."
	if plan.Action == ffmpeg.ActionAlreadyPresent {
		summary = "Verified FFmpeg and FFprobe are already present. Applying changes no files."
	}
	sourceNote := "Owner-pinned Gyan FFmpeg 9.1 essentials build over HTTPS."
	if source.Kind == ffmpeg.SourceLocalZip {
		sourceNote = "Exact local zip matching the pinned FFmpeg 9.1 identity."
	}
	return hostdomain.PortablePlan{
		ReviewSHA256: plan.ReviewedDigest, Action: action, Source: sourceKind,
		Version: plan.Version, ArchiveSHA256: plan.ArchiveSHA256, License: plan.LicenseID,
		DownloadBytes: download, InstallBytes: installBytes,
		CostKnown:  plan.ArchiveSizeBytes > 0 || plan.TreeBytes > 0,
		InstallDir: plan.Root, Files: files, Summary: summary,
		Risk: "low", Privilege: "user",
		SystemChanges: plan.SystemPathChanges, PathChanges: plan.SystemPathChanges,
		NetworkRequired: networkRequired, SourceNote: sourceNote,
	}
}

func mapRemovalPlan(plan ffmpeg.RemovalPlan) hostdomain.PortablePlan {
	artifact := ffmpeg.PinnedArtifact()
	return hostdomain.PortablePlan{
		ReviewSHA256: plan.ReviewedDigest, Action: "remove", Source: "",
		Version: ffmpeg.Version, License: artifact.LicenseID,
		DownloadBytes: 0, InstallBytes: 0, CostKnown: false,
		InstallDir: plan.Root,
		Files:      []string{artifact.FFmpegPath, artifact.FFprobePath, artifact.LicensePath, artifact.ReadmePath},
		Summary:    "Remove only the verified portable FFmpeg and FFprobe files and their receipt from your own folder. Extra, modified, linked, unrelated, and system files are preserved; no PATH or registry changes.",
		Risk:       "low", Privilege: "user",
		SystemChanges: false, PathChanges: false, NetworkRequired: false,
		SourceNote: "Controlled removal of the exact verified portable FFmpeg folder.",
	}
}

func portableRemovalError(err error) error {
	switch {
	case errors.Is(err, ffmpeg.ErrNotInstalled):
		return errors.New("The optional private FFmpeg copy is not installed.")
	case errors.Is(err, ffmpeg.ErrDrift):
		return errors.New("The existing FFmpeg folder differs from the approved copy. Vrooli will not remove or change it.")
	case errors.Is(err, ffmpeg.ErrUnmanaged):
		return errors.New("An existing FFmpeg folder is not managed by Vrooli. Vrooli will not remove or change it.")
	case errors.Is(err, ffmpeg.ErrApprovalRequired), errors.Is(err, ffmpeg.ErrPlanChanged):
		return errors.New("The reviewed removal is no longer current. Review it again before applying.")
	default:
		return errors.New("Vrooli could not verify the portable FFmpeg removal.")
	}
}

func portablePlanError(err error, source ffmpeg.Source) error {
	switch {
	case errors.Is(err, ffmpeg.ErrUnsupportedSource):
		return errors.New("Use the pinned release or an exact local zip matching the approved FFmpeg identity.")
	case errors.Is(err, ffmpeg.ErrExistingInstall):
		return errors.New("An existing folder is in the way. Vrooli did not overwrite it.")
	case errors.Is(err, ffmpeg.ErrDrift):
		return errors.New("The existing FFmpeg folder differs from the approved copy. Vrooli will not change it.")
	case errors.Is(err, ffmpeg.ErrUnmanaged):
		return errors.New("An existing FFmpeg folder is not managed by Vrooli. Vrooli will not change it.")
	case errors.Is(err, ffmpeg.ErrApprovalRequired), errors.Is(err, ffmpeg.ErrPlanChanged):
		return errors.New("The reviewed plan is no longer current. Review it again before applying.")
	default:
		if source.Kind == ffmpeg.SourceLocalZip {
			return errors.New("The exact local archive did not match the approved FFmpeg identity.")
		}
		return errors.New("Vrooli could not verify the portable FFmpeg source. Review it again before applying.")
	}
}

func portableApplyError(err error) error {
	switch {
	case errors.Is(err, ffmpeg.ErrUnsupportedSource):
		return errors.New("Use the pinned release or an exact local zip matching the approved FFmpeg identity.")
	case errors.Is(err, ffmpeg.ErrExistingInstall):
		return errors.New("An existing folder is in the way. Vrooli did not overwrite it.")
	case errors.Is(err, ffmpeg.ErrDrift):
		return errors.New("The existing FFmpeg folder differs from the approved copy. Vrooli will not change it.")
	case errors.Is(err, ffmpeg.ErrUnmanaged):
		return errors.New("An existing FFmpeg folder is not managed by Vrooli. Vrooli will not change it.")
	case errors.Is(err, ffmpeg.ErrApprovalRequired), errors.Is(err, ffmpeg.ErrPlanChanged):
		return errors.New("The reviewed plan is no longer current. Review it again before applying.")
	default:
		return errors.New("The portable FFmpeg change could not be completed. Review it again before retrying.")
	}
}

func humanMB(bytes int64) string {
	if bytes <= 0 {
		return "0 MB"
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/float64(1024*1024))
}

func maxInt64(value int64) int64 {
	if value < 0 {
		return 0
	}
	return value
}
