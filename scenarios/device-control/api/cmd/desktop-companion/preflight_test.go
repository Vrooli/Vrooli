package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
)

type preflightFixture struct {
	desktopwebrtc.Provider // Every call other than Readiness must fail the test.
	result                 *desktopv1.DesktopReadiness
	err                    error
}

func (p preflightFixture) Readiness(ctx context.Context, display string) (*desktopv1.DesktopReadiness, error) {
	if _, ok := ctx.Deadline(); !ok || display != "main" {
		return nil, errors.New("wrong preflight target")
	}
	return p.result, p.err
}

func TestPreflightRevealsOnlyCapabilityFacts(t *testing.T) {
	r := &desktopv1.DesktopReadiness{
		State: desktopv1.ReadinessState_READINESS_STATE_READY, ReasonCode: "ready",
		ActiveUser: "private-user", SelectedDisplayId: "private-id", GeometryRevision: "private-revision",
		CaptureAllowed: true, InputAllowed: true, HttpsFramesAllowed: true, ClipboardAllowed: true,
		Displays: []*desktopv1.Display{{Id: "private-id", Name: "private-monitor", Width: 1440, Height: 900, Selected: true}},
	}
	var buf bytes.Buffer
	check := func(provider desktopwebrtc.Provider) preflightReport {
		buf.Reset()
		require.NoError(t, preflight(t.Context(), &buf, "darwin", provider, "main"))
		require.NotContains(t, buf.String(), "private")
		require.NotContains(t, buf.String(), "clipboard")
		var report preflightReport
		require.NoError(t, json.Unmarshal(buf.Bytes(), &report))
		return report
	}
	report := check(preflightFixture{result: r})
	require.Equal(t, "ready", report.State)
	require.True(t, report.Capture && report.Input && report.HTTPS)
	require.Equal(t, uint32(1440), report.Width)
	require.Equal(t, uint32(900), report.Height)
	r.State, r.ReasonCode = desktopv1.ReadinessState_READINESS_STATE_LOCKED, "screen_locked"
	report = check(preflightFixture{result: r})
	require.Equal(t, "locked", report.State)
	require.Equal(t, "screen_locked", report.Reason)
	require.Zero(t, report.Width)
	require.False(t, report.Capture || report.Input || report.HTTPS)
	require.Equal(t, "readiness_unavailable", check(preflightFixture{err: errors.New("private detail")}).Reason)
}

func TestPreflightNeverGuessesADisplayOrWindowsTransport(t *testing.T) {
	for platform, reason := range map[string]string{"linux": "binding_required", "windows": "windows_transport_unavailable", "other": "unsupported_platform"} {
		var buf bytes.Buffer
		require.NoError(t, preflight(t.Context(), &buf, platform, nil, ""))
		var report preflightReport
		require.NoError(t, json.Unmarshal(buf.Bytes(), &report))
		require.Equal(t, reason, report.Reason)
		require.NotEmpty(t, report.Recovery)
		require.False(t, report.Capture || report.Input || report.HTTPS)
	}
}
