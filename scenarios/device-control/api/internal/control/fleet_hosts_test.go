package control

import (
	"testing"
	"time"

	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
)

func TestSelectFleetHostsExcludesNonHostsLocalAndDuplicates(t *testing.T) {
	records := []FleetHostRecord{
		{ID: "control", Kind: "control_plane", Online: true, Fresh: true},
		{ID: "attached-phone", Kind: "attached", Online: true, Fresh: true},
		{ID: "revoked", Kind: "agent", Online: true, Fresh: true, Revoked: true},
		{ID: "localhost", Kind: "agent", Online: true, Fresh: true},
		{ID: "older-self", Kind: "agent", Online: true, Fresh: true, LooksLikeNodeID: "control"},
		{ID: "win", Kind: "agent", Online: true, Fresh: true},
		{ID: "win", Kind: "agent", Online: true, Fresh: true},
		{ID: "older-win", Kind: "agent", Online: false, Fresh: true, LooksLikeNodeID: "win"},
	}
	selected := selectFleetHosts(records, "localhost")
	if len(selected) != 1 || selected[0].ID != "win" {
		t.Fatalf("selected = %+v, want only win", selected)
	}
}

func TestProjectFleetHostStates(t *testing.T) {
	old := time.Now().UTC().Add(-2 * time.Hour)
	base := FleetHostRecord{ID: "win", Name: "Windows laptop", OS: "windows", Kind: "agent", Online: true, Fresh: true}
	cases := []struct {
		name      string
		record    FleetHostRecord
		companion CompanionObservation
		probed    bool
		state     string
		reachable bool
		screen    bool
		view      bool
		control   bool
		reason    string
	}{
		{"absent companion", base, CompanionObservation{Known: true, State: "absent", Reason: "artifact_not_installed", Recovery: "deliver_verified_companion_artifact"}, true, "setup_needed", true, false, false, false, "artifact_not_installed"},
		{"degraded permission", base, CompanionObservation{Known: true, State: "degraded", Reason: "screen_recording_permission_required"}, true, "setup_needed", true, false, false, false, "screen_recording_permission_required"},
		{"ready operate", base, CompanionObservation{Known: true, Ready: true, State: "ready"}, true, "ready", true, true, true, true, ""},
		{"ready look only", func() FleetHostRecord { r := base; r.LookOnly = true; return r }(), CompanionObservation{Known: true, Ready: true, State: "ready"}, true, "ready", true, true, true, false, "look_only"},
		{"unknown companion", base, CompanionObservation{State: "unknown", Reason: "probe_pending"}, true, "unknown", true, false, false, false, "probe_pending"},
		{"paired before first heartbeat", FleetHostRecord{ID: "new", Kind: "agent", OS: "windows"}, CompanionObservation{}, false, "offline", false, false, false, false, "node_offline"},
		{"offline", func() FleetHostRecord { r := base; r.Online = false; return r }(), CompanionObservation{}, false, "offline", false, false, false, false, "node_offline"},
		{"stale", func() FleetHostRecord { r := base; r.Online = false; r.Fresh = false; r.LastSeenAt = &old; return r }(), CompanionObservation{}, false, "stale", false, false, false, false, "heartbeat_stale"},
		{"needs update", func() FleetHostRecord { r := base; r.NeedsUpdate = true; return r }(), CompanionObservation{}, false, "setup_needed", false, false, false, false, "node_needs_update"},
		{"unknown platform", func() FleetHostRecord { r := base; r.OS = "freebsd"; return r }(), CompanionObservation{}, false, "unknown", true, false, false, false, "unknown_platform"},
		{"unknown kind", func() FleetHostRecord { r := base; r.Kind = ""; return r }(), CompanionObservation{}, false, "unknown", true, false, false, false, "unknown_node_kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := projectFleetHost(tc.record, tc.companion, tc.probed)
			if got.State != tc.state || got.Reachable != tc.reachable || got.Screen.Available != tc.screen ||
				got.CanView != tc.view || got.CanControl != tc.control || got.Reason != tc.reason {
				t.Fatalf("host = %+v, want state=%s reachable=%v screen=%v view=%v control=%v reason=%s",
					got, tc.state, tc.reachable, tc.screen, tc.view, tc.control, tc.reason)
			}
			if got.Screen.Available && !got.CanView {
				t.Fatalf("available screen must not withhold view: %+v", got)
			}
			if got.CanControl && !got.CanView {
				t.Fatalf("control without view: %+v", got)
			}
		})
	}
}

func TestCompanionObservationMapsBridgeStates(t *testing.T) {
	ready := companionObservation(&companionv1.CompanionOperation{State: companionv1.CompanionState_COMPANION_STATE_READY})
	if !ready.Known || !ready.Ready || ready.State != "ready" {
		t.Fatalf("ready = %+v", ready)
	}
	absent := companionObservation(&companionv1.CompanionOperation{
		State: companionv1.CompanionState_COMPANION_STATE_ABSENT, ReasonCode: "artifact_not_installed", Recovery: "deliver_verified_companion_artifact",
	})
	if !absent.Known || absent.Ready || absent.State != "absent" || absent.Reason != "artifact_not_installed" || absent.Recovery != "deliver_verified_companion_artifact" {
		t.Fatalf("absent = %+v", absent)
	}
	unknown := companionObservation(&companionv1.CompanionOperation{State: companionv1.CompanionState_COMPANION_STATE_UNSPECIFIED})
	if unknown.Known || unknown.State != "unknown" {
		t.Fatalf("unspecified = %+v, want unknown not absent", unknown)
	}
}
