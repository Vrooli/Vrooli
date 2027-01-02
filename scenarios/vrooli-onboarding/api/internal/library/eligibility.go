package library

import (
	"context"
	"fmt"
	"runtime"
	"slices"

	"github.com/vrooli/vrooli/internal/appinstall"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

// Reviewable is the single gate used for first tasks, plan admission and
// opening. Reading an app's name or a compatible platform is insufficient.
func Reviewable(result *libraryv1.Eligibility) bool {
	switch result.GetState() {
	case libraryv1.Availability_AVAILABILITY_READY, libraryv1.Availability_AVAILABILITY_NEEDS_APPROVAL:
		return true
	}
	return false
}

func supportsMode(app *libraryv1.App, mode libraryv1.Mode) bool {
	return app.Eligibility == nil || slices.Contains(app.Eligibility.SupportedModes, mode)
}

func canRestart(app *libraryv1.App) bool {
	return app.Eligibility == nil || app.Eligibility.CanRestart
}

func startupReason(system string, refresh bool) string {
	name := map[string]string{"windows": "Windows", "darwin": "Mac", "linux": "Linux"}[system]
	if name == "" {
		name = "desktop"
	}
	if !refresh {
		return "This installer has no verified " + name + " version of this app. It cannot download a replacement."
	}
	return "This version has not passed a startup check for " + name + ". Check the app list for a newer version."
}

func (now *look) verification(id string, offer appinstall.App) appinstall.Verification {
	if class := now.verificationIssues[id]; class != "" {
		return class
	}
	if offer.ChangedFileCount != 0 {
		return appinstall.VerificationChangedFiles
	}
	return appinstall.VerificationNone
}

func (l *Library) desktopEligibility(ctx context.Context, now *look, app *libraryv1.App, offer appinstall.App) *libraryv1.Eligibility {
	release := offer.Offered
	local := app.Origin == libraryv1.Origin_ORIGIN_PACKAGE
	if local {
		release = offer.Installed
	}
	result := &libraryv1.Eligibility{RequiresDesktopWindow: true}
	// It must still be possible to stop a local app that fails verification.
	if local && app.Lock == nil {
		result.CanGoBack = offer.Previous != nil
		result.SupportedModes = []libraryv1.Mode{libraryv1.Mode_MODE_PUT_AWAY}
	}
	if release != nil {
		result.Included, result.NativeVerified = release.Included, release.Qualified
	}
	refuse := func(state libraryv1.Availability, reason string) *libraryv1.Eligibility {
		result.State, result.Reason = state, reason
		return result
	}
	// Ownership also covers saved work kept after removing an app. Check it
	// before offering a fresh install from the catalog.
	if class := now.verification(app.Id, offer); class != "" {
		state := libraryv1.Availability_AVAILABILITY_UNVERIFIED
		if class == appinstall.VerificationOtherInstallation || class == appinstall.VerificationOtherPublisher {
			state = libraryv1.Availability_AVAILABILITY_UNAVAILABLE
		}
		return refuse(state, class.Reason())
	}
	switch {
	case app.Origin == libraryv1.Origin_ORIGIN_SITE && release == nil:
		return refuse(libraryv1.Availability_AVAILABILITY_UNSUPPORTED, "There is no release for this operating system and processor. Try another computer.")
	case local && release == nil:
		return refuse(libraryv1.Availability_AVAILABILITY_UNVERIFIED, appinstall.VerificationUnreadable.Reason())
	case release == nil:
		return refuse(libraryv1.Availability_AVAILABILITY_UNAVAILABLE, "This installation has no signed desktop package for this app.")
	case !local && !now.site.Fresh:
		return refuse(libraryv1.Availability_AVAILABILITY_UNVERIFIED, "A current signed list is needed before you can add this app.")
	case !local && offer.Price != appinstall.PriceIncluded:
		return refuse(libraryv1.Availability_AVAILABILITY_UNAVAILABLE, "This edition does not include access to this app.")
	case !local && !release.Included && now.site.RefusedReason != "":
		return refuse(libraryv1.Availability_AVAILABILITY_UNVERIFIED, "Check for a current app list before downloading this app.")
	case !local && !release.Included && !now.site.Reachable:
		return refuse(libraryv1.Availability_AVAILABILITY_OFFLINE, "The download site did not respond. Reconnect and check for apps.")
	case !local && !release.Included && !release.Qualified && l.Describe != nil && offer.OfferDigest != "" && now.site.Sequence != 0:
		return refuse(libraryv1.Availability_AVAILABILITY_NEEDS_CHECK, "Open details to check this app’s requirements. It won’t be added without your approval.")
	case !release.Qualified:
		return refuse(libraryv1.Availability_AVAILABILITY_UNVERIFIED, startupReason(runtime.GOOS, now.site.CanRefresh))
	case len(offer.DesktopManifest) == 0:
		return refuse(libraryv1.Availability_AVAILABILITY_UNKNOWN, "We could not verify a way to open this app on this computer.")
	}
	record, err := parseApp(offer.DesktopManifest)
	if err != nil || !record.hasScreen {
		return refuse(libraryv1.Availability_AVAILABILITY_INCOMPATIBLE, "This package has no usable desktop screen.")
	}
	app.HasScreen = true
	if !local {
		// Use the verified app's own description and tags so the room in
		// the preview matches the one assigned after installation.
		app.Room = now.room(app.Id, record.kinds)
		if app.Line == "" {
			app.Line = record.line
		}
	}
	for _, group := range [][]need{record.engines, record.tools, record.apps} {
		if at := slices.IndexFunc(group, required); at >= 0 {
			return refuse(libraryv1.Availability_AVAILABILITY_MISSING_REQUIREMENT, fmt.Sprintf("This desktop cannot provide %s. Choose a computer with that service.", group[at].id))
		}
	}
	if record.requiresSafeguards {
		return refuse(libraryv1.Availability_AVAILABILITY_MISSING_REQUIREMENT, "This task needs protections the desktop cannot set up. Use a computer that has them.")
	}
	if l.Desktop == nil || l.Control == nil {
		return refuse(libraryv1.Availability_AVAILABILITY_UNAVAILABLE, "The desktop service is missing. Reopen Vrooli and try again.")
	}
	if local && app.GetTrouble() != "" {
		return refuse(libraryv1.Availability_AVAILABILITY_UNAVAILABLE, app.Trouble)
	}
	if !local || !isSetUp(app) {
		if reason, err := l.Desktop.Refusal(ctx, app.Id); err != nil || reason != "" {
			return refuse(libraryv1.Availability_AVAILABILITY_UNAVAILABLE, "The desktop service did not answer. Reopen the desktop app and try again.")
		}
		result.State = libraryv1.Availability_AVAILABILITY_NEEDS_APPROVAL
	} else {
		result.State = libraryv1.Availability_AVAILABILITY_READY
	}
	if app.Lock == nil {
		result.SupportedModes = []libraryv1.Mode{libraryv1.Mode_MODE_WHEN_NEEDED, libraryv1.Mode_MODE_PUT_AWAY}
	}
	return result
}
