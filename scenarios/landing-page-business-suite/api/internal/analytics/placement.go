package analytics

import "github.com/vrooli/vrooli/packages/proto/contracts/placement"

// PlacementKey accepts only opaque placement tags. Malformed optional tracking
// is dropped, so a missing or bad tag can never prevent checkout.
func PlacementKey(raw string) string {
	if !placement.ValidKey(raw) {
		return ""
	}
	return raw
}
