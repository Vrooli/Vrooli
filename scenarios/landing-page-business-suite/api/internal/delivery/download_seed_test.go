package delivery

import "testing"

func TestDefaultDownloadSeedPreservesExactFallbackCatalog(t *testing.T) {
	apps, err := DefaultDownloadSeed()
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(apps))
	for _, app := range apps {
		if app.BundleKey != "business_suite" {
			t.Fatalf("app %q has bundle %q", app.AppKey, app.BundleKey)
		}
		keys = append(keys, app.AppKey)
	}
	wantKeys := []string{
		"device-control", "landing-page-business-suite", "web-console", "audio-tools",
		"git-control-tower", "agent-manager", "swarm-manager", "prompt-manager", "app-library",
		"scenario-to-plugin", "vrooli-onboarding", "vrooli-bridge", "notification-hub",
		"switchboard", "treasury", "system-monitor", "portal", "vrooli-memory", "channel-manager",
	}
	if got, want := keys, wantKeys; len(got) != len(want) {
		t.Fatalf("app key count = %d, want %d", len(got), len(want))
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("app key %d = %q, want %q", i, got[i], want[i])
			}
		}
	}

	channel := apps[len(apps)-1]
	if channel.Metadata["enabled"] != false || channel.Metadata["catalog_status"] != "planned" || len(channel.Platforms) != 0 || len(channel.Storefronts) != 0 {
		t.Fatalf("Channel Manager has no approved offer or public distribution: %#v", channel)
	}

	control := apps[0]
	if control.Name != "Device Control" || control.Metadata["enabled"] != false || control.Metadata["catalog_status"] != "planned" || len(control.Platforms) != 0 {
		t.Fatalf("seed cannot advertise an unreleased installer: %#v", control)
	}
	if len(apps[1].Platforms) != 0 || len(apps[2].Platforms) != 0 {
		t.Fatalf("hosted apps unexpectedly gained installer records")
	}

	// The web-console desktop release depends on this exact catalog row being
	// live and enabled before scenario-to-desktop can promote to LPBS.
	console := apps[2]
	if console.AppKey != "web-console" || console.Metadata["enabled"] != true || console.Metadata["catalog_status"] != "live" {
		t.Fatalf("web-console release app is not live/enabled: %#v", console)
	}
	if console.IconURL != "/public/apps/aquila.png" || console.Name != "Aquila" {
		t.Fatalf("web-console lost its Aquila branding: %#v", console)
	}

	// The platform catalog row is the subscription authority, not the Aquila
	// product itself; it must not reuse the Aquila name.
	if platform := apps[1]; platform.AppKey != "landing-page-business-suite" || platform.Name != "Vrooli Business Suite" {
		t.Fatalf("platform catalog row is misbranded: %#v", platform)
	}

	for _, app := range apps {
		if app.Metadata["enabled"] == false && len(app.Platforms) > 0 {
			t.Fatalf("inactive app %s advertises a download", app.AppKey)
		}
	}
}
