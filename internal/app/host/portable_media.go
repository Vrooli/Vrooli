package hostapp

import (
	"context"
	"fmt"
	"net/http"

	"github.com/vrooli/vrooli/internal/config"
	ffmpeg "github.com/vrooli/vrooli/internal/tools/ffmpeg"
)

// PortableMediaSupported reports whether the pinned portable profile targets
// this host platform. Callers must also require an explicit operator opt-in.
func PortableMediaSupported(goos, goarch string) bool {
	return ffmpeg.SupportedPlatform(goos, goarch)
}

func portableMediaHome() (string, error) {
	home, err := config.HomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve portable media owner home: %w", err)
	}
	return home, nil
}

// PortableMediaInspect observes only the exact managed versioned root.
func (Service) PortableMediaInspect(ctx context.Context) (ffmpeg.Inspection, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.Inspection{}, err
	}
	return ffmpeg.Inspect(ctx, home)
}

// PortableMediaLookup returns ffmpeg.exe and ffprobe.exe from one verified root.
func (Service) PortableMediaLookup(ctx context.Context) (ffmpeg.LookupResult, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.LookupResult{}, err
	}
	return ffmpeg.Lookup(ctx, home)
}

// PortableMediaPlan builds the read-only reviewed plan for the offered source.
func (Service) PortableMediaPlan(ctx context.Context, source ffmpeg.Source) (ffmpeg.InstallPlan, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.InstallPlan{}, err
	}
	return ffmpeg.Plan(ctx, ffmpeg.PlanRequest{Home: home, Source: source})
}

// PortableMediaRecheck recomputes the plan and requires the reviewed digest.
func (Service) PortableMediaRecheck(ctx context.Context, source ffmpeg.Source, reviewedDigest string) (ffmpeg.InstallPlan, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.InstallPlan{}, err
	}
	return ffmpeg.Recheck(ctx, ffmpeg.PlanRequest{Home: home, Source: source}, reviewedDigest)
}

// PortableMediaApply applies only after explicit human approval of the digest.
func (Service) PortableMediaApply(ctx context.Context, source ffmpeg.Source, approval ffmpeg.Approval, client *http.Client) (ffmpeg.Receipt, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.Receipt{}, err
	}
	return ffmpeg.Apply(ctx, ffmpeg.ApplyRequest{Home: home, Source: source, Approval: approval, HTTPClient: client})
}

// PortableMediaPlanRemoval freezes removal of only the exact managed root.
func (Service) PortableMediaPlanRemoval(ctx context.Context) (ffmpeg.RemovalPlan, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.RemovalPlan{}, err
	}
	return ffmpeg.PlanRemoval(ctx, home)
}

// PortableMediaApplyRemoval removes only the exact approved managed root.
func (Service) PortableMediaApplyRemoval(ctx context.Context, approval ffmpeg.RemovalApproval) (ffmpeg.RemovalReceipt, error) {
	home, err := portableMediaHome()
	if err != nil {
		return ffmpeg.RemovalReceipt{}, err
	}
	return ffmpeg.ApplyRemoval(ctx, ffmpeg.RemovalRequest{Home: home, Approval: approval})
}
