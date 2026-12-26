package main

import (
	"reflect"
	"testing"
	"time"

	exposure "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestLinkDestinations(t *testing.T) {
	now := time.Now()
	console := linkDestination{Scenario: "web-console", Local: "http://localhost:21233", APIPort: 15555}
	if got := linkDestinations(21233, 15555, nil, now); !reflect.DeepEqual(got, []linkDestination{console}) {
		t.Fatalf("without tunnel: %+v", got)
	}
	leased := &exposure.Exposure{Scenario: "device-control", LocalPort: 22222, PublicUrl: "https://devices.example.org/", Tier: "leased", Enabled: true,
		Lease: &exposure.Lease{Scenario: "device-control", Status: exposure.LeaseStatus_LEASE_STATUS_ACTIVE, ExpiresAt: timestamppb.New(now.Add(time.Minute))}}
	routes := []*exposure.Exposure{
		{Scenario: "web-console", LocalPort: 21233, PublicUrl: "https://console.example.org", Tier: "core", Enabled: true},
		leased,
		{Scenario: "disabled", LocalPort: 23456, PublicUrl: "https://off.example.org", Tier: "core"},
		{Scenario: "inactive", LocalPort: 23456, PublicUrl: "https://off.example.org", Tier: "leased", Enabled: true},
		{Scenario: "web-console", LocalPort: 32333, PublicUrl: "https://stale.example.org", Tier: "core", Enabled: true},
	}
	for _, raw := range []string{"http://example.org", "https://localhost", "https://127.0.0.1", "https://user@example.org", "https://example.org/foo", "https://example.org?secret=value"} {
		routes = append(routes, &exposure.Exposure{Scenario: "invalid", LocalPort: 22223, PublicUrl: raw, Tier: "core", Enabled: true})
	}
	console.External = "https://console.example.org"
	want := []linkDestination{console, {Scenario: "device-control", Local: "http://localhost:22222", External: "https://devices.example.org"}}
	if got := linkDestinations(21233, 15555, routes, now); !reflect.DeepEqual(got, want) {
		t.Fatalf("active routes: %+v", got)
	}
	if got := linkDestinations(21233, 15555, routes, now.Add(time.Minute)); !reflect.DeepEqual(got, want[:1]) {
		t.Fatalf("after expiration: %+v", got)
	}
}
