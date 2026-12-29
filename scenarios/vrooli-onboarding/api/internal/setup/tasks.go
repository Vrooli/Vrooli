package setup

import (
	"context"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/proto"
)

// Wants returns the choices without asking for another network check.
func (s *Service) Wants(ctx context.Context) ([]*setupv1.Want, error) {
	answer, err := s.ListWants(ctx, false)
	return answer.GetWants(), err
}

// ListWants reports the same inventory and verification status used by Apps.
func (s *Service) ListWants(ctx context.Context, refresh bool) (*setupv1.ListWantsResponse, error) {
	apps, site, err := s.readApps(ctx, refresh)
	if err != nil {
		return nil, err
	}
	answer := &setupv1.ListWantsResponse{Computer: s.Library.ThisComputer(), Site: site}
	for _, want := range wants {
		answer.Wants = append(answer.Wants, s.task(ctx, want, apps, site))
	}
	return answer, nil
}

func (s *Service) task(ctx context.Context, want wantData, apps map[string]*libraryv1.App, site *libraryv1.SiteStatus) *setupv1.Want {
	app := apps[want.App]
	// Only a potentially usable task may inspect a remote release. Other
	// suggestions can explain their unmet requirements from local facts.
	if site.GetDesktop() && !site.GetRefreshing() && !want.StaysOn && want.DesktopRequirement == "" &&
		app.GetEligibility().GetState() == libraryv1.Availability_AVAILABILITY_NEEDS_CHECK {
		if details, ok := s.Library.(interface {
			App(context.Context, string) (*libraryv1.GetAppResponse, error)
		}); ok {
			if response, err := details.App(ctx, want.App); err == nil && response.GetDetail().GetApp().GetId() == want.App {
				app = response.Detail.App
			}
		}
	}

	one := &setupv1.Want{Id: want.ID, Sentence: want.Sentence, AppId: want.App, AppName: app.GetName(), Room: app.GetRoom(), NeedsToStayOn: want.StaysOn}
	eligibility := proto.CloneOf(app.GetEligibility())
	if eligibility == nil {
		eligibility = &libraryv1.Eligibility{}
	}
	one.Eligibility = eligibility
	refuse := func(state libraryv1.Availability, reason string) *setupv1.Want {
		eligibility.State, eligibility.Reason, one.WhyNot = state, reason, reason
		return one
	}
	switch {
	case site.GetDesktop() && want.DesktopRequirement != "":
		return refuse(libraryv1.Availability_AVAILABILITY_MISSING_REQUIREMENT, want.DesktopRequirement)
	case site.GetDesktop() && want.StaysOn:
		return refuse(libraryv1.Availability_AVAILABILITY_MISSING_REQUIREMENT, "This task needs background work. This desktop runs apps on demand.")
	case app == nil:
		state, reason := missingApp(site)
		return refuse(state, reason)
	case eligibility.State != libraryv1.Availability_AVAILABILITY_UNSPECIFIED && !library.Reviewable(eligibility):
		return refuse(eligibility.State, eligibility.Reason)
	case site.GetDesktop() && !library.Reviewable(eligibility):
		return refuse(libraryv1.Availability_AVAILABILITY_UNKNOWN, "We could not verify this app. Check again before adding it.")
	case !app.GetHasScreen():
		return refuse(libraryv1.Availability_AVAILABILITY_INCOMPATIBLE, app.GetName()+" has no screen to open on this computer.")
	}
	for _, id := range s.JobApps(want.App) {
		helper := apps[id]
		if helper == nil || (site.GetDesktop() && !library.Reviewable(helper.GetEligibility())) {
			return refuse(libraryv1.Availability_AVAILABILITY_MISSING_REQUIREMENT, "The first job needs "+id+". Check Get more and try again.")
		}
	}
	if eligibility.State == libraryv1.Availability_AVAILABILITY_UNSPECIFIED {
		eligibility.State = libraryv1.Availability_AVAILABILITY_NEEDS_APPROVAL
		if yours(app) {
			eligibility.State = libraryv1.Availability_AVAILABILITY_READY
		}
	}
	one.Available = true
	one.DownloadBytes = app.DownloadBytes
	if eligibility.State == libraryv1.Availability_AVAILABILITY_READY || eligibility.Included {
		one.DownloadBytes = proto.Uint64(0)
	}
	return one
}

// Only a verified list can say that a missing app is unavailable.
func missingApp(site *libraryv1.SiteStatus) (libraryv1.Availability, string) {
	switch {
	case site.GetRefusedReason() != "" && !site.GetFresh():
		return libraryv1.Availability_AVAILABILITY_UNVERIFIED, site.GetRefusedReason()
	case site.GetRefreshing() && site.GetListedAt() == nil:
		return libraryv1.Availability_AVAILABILITY_UNKNOWN, "Still checking the app list."
	case !site.GetReachable() && site.GetTriedAt() != nil && !site.GetFresh():
		return libraryv1.Availability_AVAILABILITY_OFFLINE, "The site did not respond. Reconnect and check for apps."
	case site.GetDesktop() && site.GetListedAt() != nil && !site.GetFresh():
		return libraryv1.Availability_AVAILABILITY_UNVERIFIED, "This app list has expired. Check for a newer list."
	case !site.GetReachable() && site.GetListedAt() == nil:
		return libraryv1.Availability_AVAILABILITY_UNKNOWN, "We could not check the app list. Try again."
	default:
		return libraryv1.Availability_AVAILABILITY_UNAVAILABLE, "This app is not on the current list. Check Get more for other apps."
	}
}
