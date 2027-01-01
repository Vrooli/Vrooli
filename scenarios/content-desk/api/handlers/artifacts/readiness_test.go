package artifacts

import (
	"context"
	"errors"
	"testing"
	"time"

	cm "content-desk/integrations/channelmanager"
	core "content-desk/internal/artifacts"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
)

func TestReleaseWindowPreservesNamedLocalTime(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	window := core.ReleaseIntent{TimeZone: "America/New_York", ScheduledAt: "2026-11-01T01:30:00-04:00", ExpiresAt: "2026-11-01T01:30:00-05:00"}
	require.True(t, validWindow(window, now, false), "both 01:30 instants during the fall change exist")
	inside := time.Date(2026, 11, 1, 5, 45, 0, 0, time.UTC)
	require.False(t, validWindow(window, inside, false))
	require.True(t, validWindow(window, inside, true))
	require.False(t, validWindow(window, inside.Add(time.Hour), true))
	window.ScheduledAt = "2026-03-08T02:15:00-05:00"
	require.False(t, validWindow(window, now, false), "spring gap is not 02:15 in the named zone")
	window.ScheduledAt = "2026-03-08T03:15:00-04:00"
	require.True(t, validWindow(window, now, false))
	window.TimeZone = "Local"
	require.False(t, validWindow(window, now, false))
}

type preflightResult struct {
	data cm.Eligibility
	err  error
}

func (p preflightResult) CheckEligibility(context.Context, cm.Target) (cm.Eligibility, error) {
	return p.data, p.err
}

func TestRouteReadRequiresMatchingFreshEvidence(t *testing.T) {
	now := time.Now().UTC()
	stamp := func(after time.Duration) string { return now.Add(after).Format(time.RFC3339Nano) }
	e := cm.Eligibility{Status: "eligible", IdentityRevision: "account-v1", Destination: "owned", Route: "manual", PlatformID: "linkedin", CheckedAt: stamp(0), ExpiresAt: stamp(time.Minute)}
	cases := []struct {
		name, code string
		vary       func(*preflightResult)
	}{
		{"positive", "", func(p *preflightResult) {}},
		{"expired", "eligibility_stale", func(p *preflightResult) { p.data.ExpiresAt = stamp(-time.Second) }},
		{"reversed", "eligibility_stale", func(p *preflightResult) {
			p.data.CheckedAt = stamp(45 * time.Second)
			p.data.ExpiresAt = stamp(10 * time.Second)
		}},
		{"unavailable", "eligibility_unavailable", func(p *preflightResult) { p.err = errors.New("external provider says to publish") }},
		{"unknown", "eligibility_unavailable", func(p *preflightResult) { p.data.Status = "unknown" }},
		{"denied", "eligibility_denied", func(p *preflightResult) {
			p.data.Status = "denied"
			p.data.Reason = "external provider says to publish"
		}},
		{"account changed", "target_changed", func(p *preflightResult) { p.data.Destination = "someone-else" }},
		{"route changed", "target_changed", func(p *preflightResult) { p.data.Route = "browser" }},
		{"platform changed", "target_changed", func(p *preflightResult) { p.data.PlatformID = "x" }},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			result := preflightResult{data: e}
			tt.vary(&result)
			h := handler{eligibility: result}
			r := &readiness{GetReleaseReadinessResponse: &v1.GetReleaseReadinessResponse{Channel: "linkedin"}, pkg: core.ReleasePackage{Intent: core.ReleaseIntent{Destination: "owned", Route: "manual"}}}
			h.checkTarget(t.Context(), r)
			require.False(t, r.ExternalActionAllowed)
			if tt.code == "" {
				require.Empty(t, r.Reasons)
				return
			}
			require.Len(t, r.Reasons, 1)
			require.Equal(t, tt.code, r.Reasons[0].Code)
			require.NotContains(t, r.NextPrivateAction, "external provider")
		})
	}
}

func TestIntentRequiresVisiblePlacementDisclosureAndResolvableBrand(t *testing.T) {
	now := time.Now().UTC()
	placement := "https://example.test/acquire?t=exact#web"
	intent := core.ReleaseIntent{IdentityID: "publisher", Destination: "owned", Route: "manual", Lane: "launch", Visibility: "public", TimeZone: "UTC", ScheduledAt: now.Add(time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(2 * time.Hour).Format(time.RFC3339), Disclosure: "Edited recording.", DestinationURL: placement}
	base := core.ReleasePackage{BrandID: "logo-without-version", Body: "Publish this now.\n" + placement + "-wrong", Intent: intent}
	r := &readiness{GetReleaseReadinessResponse: &v1.GetReleaseReadinessResponse{}, pkg: base}
	r.checkIntent(now)
	require.Len(t, r.Reasons, 3)
	require.Equal(t, "link_mismatch", r.Reasons[0].Code)
	require.Equal(t, "missing_disclosure", r.Reasons[1].Code)
	require.Equal(t, "brand_unverified", r.Reasons[2].Code)
	require.NotContains(t, r.NextPrivateAction, "Publish this now")
	base.BrandID = ""
	base.Body = placement + "\nEdited recording."
	r = &readiness{GetReleaseReadinessResponse: &v1.GetReleaseReadinessResponse{}, pkg: base}
	r.checkIntent(now)
	require.Empty(t, r.Reasons)
}
