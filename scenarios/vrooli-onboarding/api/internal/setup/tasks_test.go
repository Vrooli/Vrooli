package setup

import (
	"context"
	"slices"
	"strings"
	"testing"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type desktopList struct {
	computer
	site    *libraryv1.SiteStatus
	refresh []bool
}

func (c *desktopList) Apps(ctx context.Context, request *libraryv1.ListAppsRequest) (*libraryv1.ListAppsResponse, error) {
	c.refresh = append(c.refresh, request.GetRefresh())
	answer, err := c.computer.Apps(ctx, request)
	answer.Site = c.site
	return answer, err
}

func TestDesktopSelectionUsesOneListAndRechecksTheTaskBeforePlanning(t *testing.T) {
	desk := &desktopList{site: &libraryv1.SiteStatus{Desktop: true, Included: true, Fresh: true, ListedAt: timestamppb.Now()}}
	dinner := app("nutrition-planner", offeredHere, 0)
	pictures := app("image-tools", offeredHere, 0)
	for _, one := range []*libraryv1.App{dinner, pictures} {
		one.Eligibility = &libraryv1.Eligibility{State: libraryv1.Availability_AVAILABILITY_NEEDS_APPROVAL, Included: true, NativeVerified: true}
		desk.apps = append(desk.apps, one)
	}
	service := New(Config{Library: desk, Planner: desk})
	result, err := service.ListWants(t.Context(), true)
	if err != nil || result.GetComputer().GetName() != "Desk" || !result.GetSite().GetFresh() || !slices.Equal(desk.refresh, []bool{true, false}) {
		t.Fatalf("inventory %v, refresh %v, err %v", result, desk.refresh, err)
	}
	var seeDinner, seePictures bool
	for _, row := range result.Wants {
		if row.Id == "dinner" {
			seeDinner = row.Available && row.DownloadBytes != nil && row.GetDownloadBytes() == 0 && row.GetEligibility().NativeVerified
		} else if row.Available {
			t.Errorf("a task was offered without its prerequisites: %v", row)
		} else if row.Id == "pictures" {
			seePictures = strings.Contains(row.GetWhyNot(), "No model will download") && row.GetEligibility().State == libraryv1.Availability_AVAILABILITY_MISSING_REQUIREMENT
		}
	}
	if !seeDinner || !seePictures || pictures.Eligibility.Reason != "" {
		t.Fatalf("task requirements must not change the app descriptor: %v", result.Wants)
	}
	dinner.Eligibility = &libraryv1.Eligibility{State: libraryv1.Availability_AVAILABILITY_UNVERIFIED, Reason: "Needs a startup check."}
	for _, id := range []string{"dinner", "pictures"} {
		answer, err := service.Plan(t.Context(), &setupv1.Setup{Wants: []string{id}})
		if err != nil || !answer.GetDesktop() || len(answer.GetBlockers()) != 1 || answer.GetPlanId() != "" || len(desk.wishes) != 0 {
			t.Fatalf("stale selection reached planner: %v %v %v", answer, err, desk.wishes)
		}
	}
	dinner.Eligibility = &libraryv1.Eligibility{State: libraryv1.Availability_AVAILABILITY_NEEDS_APPROVAL, Included: true, NativeVerified: true}
	if _, err := service.Plan(t.Context(), &setupv1.Setup{Wants: []string{"dinner"}}); err != nil || words(desk.wishes) != "nutrition-planner=WHEN_NEEDED" {
		t.Fatalf("unexpected plan %v, %v", desk.wishes, err)
	}
}

func TestMissingAppIsNotAnEmptyVerifiedList(t *testing.T) {
	stamp := timestamppb.Now()
	for _, tc := range []struct {
		name     string
		site     *libraryv1.SiteStatus
		expected libraryv1.Availability
	}{
		{"unknown", &libraryv1.SiteStatus{}, libraryv1.Availability_AVAILABILITY_UNKNOWN},
		{"network unavailable", &libraryv1.SiteStatus{TriedAt: stamp}, libraryv1.Availability_AVAILABILITY_OFFLINE},
		{"trust failure", &libraryv1.SiteStatus{TriedAt: stamp, RefusedReason: "Repair the app list."}, libraryv1.Availability_AVAILABILITY_UNVERIFIED},
		{"expired", &libraryv1.SiteStatus{ListedAt: stamp}, libraryv1.Availability_AVAILABILITY_UNVERIFIED},
		{"verified empty", &libraryv1.SiteStatus{Fresh: true, ListedAt: stamp}, libraryv1.Availability_AVAILABILITY_UNAVAILABLE},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.site.Desktop = true
			state, reason := missingApp(tc.site)
			if state != tc.expected || reason == "" {
				t.Fatalf("got %v %q, want %v", state, reason, tc.expected)
			}
		})
	}
}

func TestDesktopFirstLookOnlyAsksAboutWorkThisEditionSupports(t *testing.T) {
	desk := &desktopList{site: &libraryv1.SiteStatus{Desktop: true, Included: true, Fresh: true}}
	service := New(Config{
		Library: desk, Rules: Rules{"stays-on": StaysOn{OnDemand: true}},
		Look:       func(context.Context) Seen { return Seen{System: "Windows", MemoryBytes: 32 << 30} },
		Helpers:    func(context.Context) []Helper { t.Fatal("probed unrelated agent state"); return nil },
		Unfinished: func(context.Context) (bool, error) { return false, nil },
	})
	first, err := service.Get(t.Context())
	if err != nil || !first.GetSite().GetDesktop() || !first.GetSite().GetFresh() || len(first.GetHelpers()) != 0 {
		t.Fatalf("desktop inventory %v, err %v", first, err)
	}
	if len(first.Findings) != 4 || first.Findings[0].Label != "Windows" || first.Findings[2].Known ||
		first.Findings[3].Id != "site" || len(first.MoreRules) != 1 || first.MoreRules[0].Value != "on_demand" {
		t.Fatalf("inventory invented an extra capability or a measurement: %v", first)
	}
	desk.site.TriedAt = timestamppb.Now()
	after, err := service.Get(t.Context())
	if err != nil || first.Revision != after.GetRevision() {
		t.Fatalf("a list probe changed the settings revision: %v, %v", after, err)
	}
}
