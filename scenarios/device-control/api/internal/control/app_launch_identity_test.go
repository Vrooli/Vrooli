package control

import (
	"context"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestLaunchIdentity(t *testing.T) {
	for input, want := range map[string]string{
		" com.Example.Player ": "com.Example.Player",
		" YouTube   TV ":       "com.google.android.youtube.tvunplugged",
	} {
		got, err := appCandidates(input)
		if err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("%q resolved to %v, %v", input, got, err)
		}
	}
	if _, err := appCandidates("com." + strings.Repeat("a", 253)); err == nil {
		t.Error("oversized package accepted before wake")
	}
}

func TestLaunchForegroundConsensus(t *testing.T) {
	state := strategy.AppLifecycleResult{ForegroundPackage: "com.player", ResumedActivity: "com.player/.Main", FocusedWindowActivity: "com.player/.Dialog"}
	if got := observedForegroundPackage(state); got != "com.player" {
		t.Fatal(got)
	}
	state.FocusedWindowActivity = "com.other/.Main"
	if got := observedForegroundPackage(state); got != "" {
		t.Fatalf("conflicting window verified as %q", got)
	}
	state.ResumedActivity = state.FocusedWindowActivity
	if got := observedForegroundPackage(state); got != "" {
		t.Fatalf("conflicting package verified as %q", got)
	}
}

func TestLaunchPinnedDeviceDoesNotFollowName(t *testing.T) {
	service, _ := androidADBRouteService(t, &androidADBRouteRunner{})
	ctx := context.Background()
	selected, err := service.resolveExactOrUniqueDevice(ctx, "id:target")
	if err != nil || selected.ID != "target" {
		t.Fatalf("pinned selection %q: %v", selected.ID, err)
	}
	record, _ := service.devices.Get("target")
	service.devices.Forget("target")
	record.ID = "replacement"
	record.Name = "target"
	record.Serial = "another"
	service.devices.Upsert(record)
	if _, err := service.LaunchApp(ctx, LaunchAppRequest{Device: "id:target", App: "settings", Wake: true}); err == nil || err.Error() != "selected device identity is no longer known" {
		t.Fatalf("expected refusal before wake, got %v", err)
	}
}
