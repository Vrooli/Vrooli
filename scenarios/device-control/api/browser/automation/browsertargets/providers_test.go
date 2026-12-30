package browsertargets

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestHostedCapacityRequiresExplicitConfiguration(t *testing.T) {
	t.Setenv("PLAYWRIGHT_DRIVER_URL", "")
	t.Setenv("BROWSERBASE_PROJECT_ID", uuid.NewString())
	t.Setenv("BROWSERBASE_API_KEY", "test-only")
	for _, invalid := range []string{"", "0", "-1", "3601", "90.1"} {
		t.Setenv("DEVICE_CONTROL_BROWSERBASE_MAX_SECONDS", invalid)
		p, present := DeploymentBrowserbase()
		require.True(t, present)
		require.Nil(t, p)
	}
	t.Setenv("DEVICE_CONTROL_BROWSERBASE_MAX_SECONDS", "120")
	p, present := DeploymentBrowserbase()
	require.True(t, present)
	require.Equal(t, 120, p.MaxSeconds())
	t.Setenv("PLAYWRIGHT_DRIVER_URL", "https://external.invalid")
	p, present = DeploymentBrowserbase()
	require.True(t, present)
	require.Nil(t, p)
}

func TestHostedAllocationIsExplicitBoundedAndSingleUse(t *testing.T) { // [REQ:DVC-HOSTED]
	root := t.TempDir()
	svc, browsers := newTestService(t, root)
	ctx := t.Context()
	id := uuid.NewString()
	project := uuid.NewString()
	endpoint := "wss://connect.browserbase.com/?apiKey=fixture"
	var posts []string
	bb := &Browserbase{project: project, key: "test-only", seconds: 120, client: &http.Client{Timeout: 10 * time.Second, Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "POST", req.Method)
		require.Equal(t, "test-only", req.Header.Get("X-BB-API-Key"))
		var body map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		require.Equal(t, project, body["projectId"])
		posts = append(posts, req.URL.String())
		if len(posts) == 1 {
			require.Equal(t, false, body["keepAlive"])
			require.Equal(t, float64(120), body["timeout"])
			require.Equal(t, false, body["browserSettings"].(map[string]any)["recordSession"])
		} else {
			require.Equal(t, "REQUEST_RELEASE", body["status"])
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"` + id + `","connectUrl":"` + endpoint + `"}`))}, nil
	})}}
	consent := HostedConsent{Approved: true, ApprovalID: "approved-generation", MaxSeconds: 120}
	current := func(context.Context) bool { return true }
	_, err := svc.CreateBrowserbase(ctx, ownerA, "Cloud", "", bb, consent, current)
	require.ErrorIs(t, err, ErrInvalid)
	for _, invalid := range []HostedConsent{
		{ApprovalID: "approved-generation", MaxSeconds: 120},
		{Approved: true, MaxSeconds: 120},
		{Approved: true, ApprovalID: "approved-generation", MaxSeconds: 180},
	} {
		_, err = svc.CreateBrowserbase(ctx, ownerA, "Cloud", "approve-once", bb, invalid, current)
		require.ErrorIs(t, err, ErrInvalid)
	}
	require.Empty(t, posts)
	start := svc.start
	svc.start = func(ctx context.Context, spec session.Spec) (browser, error) {
		require.Equal(t, "browserbase", spec.BrowserBackend)
		require.Equal(t, endpoint, spec.HostedEndpoint)
		require.Nil(t, spec.StorageState)
		require.Nil(t, spec.BrowserProfile)
		return start(ctx, spec)
	}
	target, err := svc.CreateBrowserbase(ctx, ownerA, "Cloud", "approve-once", bb, consent, current)
	require.NoError(t, err)
	require.Equal(t, "browserbase", target.Provider)
	require.Equal(t, "ready", target.Availability)
	retry, err := svc.CreateBrowserbase(ctx, ownerA, "Cloud", "approve-once", bb, consent, current)
	require.NoError(t, err)
	require.Equal(t, target, retry)
	_, err = svc.Create(ctx, ownerA, "Local", "approve-once")
	require.ErrorIs(t, err, ErrCreateConflict)
	require.Len(t, *browsers, 1)
	require.Len(t, posts, 1)
	svc.Flush(ctx)
	_, err = svc.Open(ctx, ownerA, target.ID)
	require.ErrorIs(t, err, ErrOffline)
	restarted, _ := newTestService(t, root)
	retry, err = restarted.CreateBrowserbase(ctx, ownerA, "Cloud", "approve-once", bb, consent, current)
	require.NoError(t, err)
	require.Equal(t, "offline", retry.Availability)
	require.Equal(t, []string{browserbaseAPI, browserbaseAPI + "/" + id}, posts)
	p, err := restarted.repository(ownerA).Get(profiles.ProfileID(target.ID.String()))
	require.NoError(t, err)
	serialized, err := json.Marshal(p)
	require.NoError(t, err)
	require.NotContains(t, string(serialized), "fixture")
	require.Empty(t, p.StorageState)
}

func TestHostedFailureReturnsCapacityWithoutCredentialLeak(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	n := 0
	offer := &hostedProvider{generation: "fixture", current: func(context.Context) bool { return true }, purchase: func(context.Context) (*allocation, error) {
		return &allocation{until: time.Now().Add(time.Minute), endpoint: "secret-endpoint", release: func(context.Context) error { n++; return nil }}, nil
	}}
	svc.start = func(ctx context.Context, spec session.Spec) (browser, error) {
		return nil, errors.New(spec.HostedEndpoint)
	}
	_, err := svc.createTarget(t.Context(), ownerA, createRequest{Name: "Cloud"}, "once", offer)
	require.ErrorIs(t, err, ErrUnavailable)
	require.NotContains(t, err.Error(), "secret-endpoint")
	require.Equal(t, 1, n)
}

func TestHostedGrantExpiryAndExplicitDisconnectEndAccess(t *testing.T) {
	for _, mode := range []string{"revoke", "timeout", "disconnect", "individual", "during-purchase"} {
		t.Run(mode, func(t *testing.T) {
			s, browsers := newTestService(t, t.TempDir())
			valid := true
			now := time.Now()
			s.now = func() time.Time { return now }
			released := 0
			offer := &hostedProvider{generation: "generation", current: func(ctx context.Context) bool {
				return valid && ctx.Err() == nil
			}, purchase: func(context.Context) (*allocation, error) {
				if mode == "during-purchase" {
					valid = false
				}
				return &allocation{endpoint: "wss://connect.browserbase.com/?fixture", until: now.Add(time.Minute), release: func(context.Context) error { released++; return nil }}, nil
			}}
			target, err := s.createTarget(t.Context(), ownerA, createRequest{Name: "Cloud"}, "new-hosted", offer)
			if mode == "during-purchase" {
				require.ErrorIs(t, err, ErrUnavailable)
				require.Empty(t, *browsers)
				require.Equal(t, 1, released)
				return
			}
			require.NoError(t, err)
			require.NoError(t, s.DisconnectBrowserbase(t.Context(), "other-owner", "generation"))
			require.NoError(t, s.DisconnectBrowserbase(t.Context(), ownerA, "other-generation"))
			asleep, cancel := context.WithCancel(t.Context())
			cancel()
			_, err = s.Frame(asleep, ownerA, target.ID)
			require.ErrorIs(t, err, context.Canceled)
			_, err = s.Open(t.Context(), ownerA, target.ID)
			require.NoError(t, err)
			require.Zero(t, released)
			switch mode {
			case "timeout":
				now = now.Add(time.Minute)
			case "revoke":
				valid = false
			case "individual":
				require.NotNil(t, target.HostedUntil)
				require.True(t, target.HostedUntil.Equal(now.Add(time.Minute)))
				end := func(owner, grant, control string) error {
					return s.EndBrowserbase(t.Context(), owner, target.ID, grant, control)
				}
				require.ErrorIs(t, end("other-owner", "generation", target.ControlID), ErrOffline)
				require.ErrorIs(t, end(ownerA, "other-generation", target.ControlID), ErrLease)
				held, err := s.Claim(t.Context(), ownerA, target.ID, "")
				require.NoError(t, err)
				require.ErrorIs(t, end(ownerA, "generation", held.ControlID), ErrClaimed)
				require.NoError(t, s.Release(t.Context(), ownerA, target.ID, held.LeaseID))
				require.ErrorIs(t, end(ownerA, "generation", target.ControlID), ErrLease)
				review, err := s.Open(t.Context(), ownerA, target.ID)
				require.NoError(t, err)
				require.Zero(t, released)
				require.NoError(t, end(ownerA, "generation", review.ControlID))
				require.ErrorIs(t, end(ownerA, "generation", review.ControlID), ErrOffline)
			case "disconnect":
				require.NoError(t, s.DisconnectBrowserbase(t.Context(), ownerA, "generation"))
				require.Equal(t, 1, released)
			}
			_, err = s.Frame(t.Context(), ownerA, target.ID)
			require.ErrorIs(t, err, ErrOffline)
			_, err = s.Open(t.Context(), ownerA, target.ID)
			require.ErrorIs(t, err, ErrOffline)
			require.True(t, (*browsers)[0].missing)
			require.Equal(t, 1, released)
		})
	}
}

func TestBrowserbaseProjectLookupNeverLaunchesOrRedirects(t *testing.T) {
	t.Setenv("PLAYWRIGHT_DRIVER_URL", "")
	id := uuid.NewString()
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{
		{200, `{"id":"` + id + `"}`, true},
		{200, `{"id":"` + uuid.NewString() + `"}`, false},
		{200, `{"id":"` + id + `"}{}`, false},
		{200, `{"id":"` + id + `"}` + strings.Repeat(" ", 65536), false},
		{401, `{"error":"fixture-key"}`, false},
		{307, `{}`, false},
	} {
		calls := 0
		client := NewBrowserbase(id, "fixture-key", 120, roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "https://api.browserbase.com/v1/projects/"+id, r.URL.String())
			require.Equal(t, "fixture-key", r.Header.Get("X-BB-API-Key"))
			require.Zero(t, r.ContentLength)
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://unapproved.invalid/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		}))
		err := client.Test(t.Context())
		if tc.ok {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, errBrowserbase)
			require.NotContains(t, err.Error(), "fixture")
		}
		require.Equal(t, 1, calls)
	}
}
