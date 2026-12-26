package setup

import (
	"encoding/json"
	"regexp"
	"slices"
	"time"

	"compute-manager/internal/provider"
)

// Reserve at least two decimal GB for two staged 435 MiB releases and
// the 504 MiB transient report limit. This is a planning floor. Free space
// after the OS install and the measured worker limits remain host checks.
const stagedWorkspaceGB = 2

// A successful provider HTTP response is insufficient. A returned catalogue
// must include the requested region and at least the promised machine shape.
// The pricing read independently binds that type to the selected location.
func confirmsProbe(item Provider, probeID string, body json.RawMessage, region, size string) bool {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(body, &envelope) != nil {
		return false
	}
	var rows []struct {
		Name         string  `json:"name"`
		Cores        uint32  `json:"cores"`
		Memory       float64 `json:"memory"`
		Deprecated   bool    `json:"deprecated"`
		Architecture string  `json:"architecture"`
		DiskGB       uint32  `json:"disk"`
	}
	if json.Unmarshal(envelope[probeID], &rows) != nil || rows == nil {
		return false
	}
	if item.ID != "hetzner" || size == "" {
		return true
	}
	switch probeID {
	case "locations":
		for _, row := range rows {
			if row.Name == region {
				return true
			}
		}
		return false
	case "server_types":
		for _, offer := range item.Offers {
			if offer.ID != size || !slices.Contains(offer.Regions, region) {
				continue
			}
			for _, row := range rows {
				// The current dedicated runtime is Linux amd64. Keep space
				// for both reviewed releases and private ephemeral evidence.
				if row.Name == offer.ID && !row.Deprecated && row.Architecture == "x86" && row.DiskGB >= stagedWorkspaceGB && row.Cores >= offer.VCPUCount && row.Memory >= float64(offer.MemoryGB) {
					return true
				}
			}
		}
		return false
	}
	return true
}

const providerFreshness = 5 * time.Minute

// verifiedPrices joins the current verification to the catalogue. A failed
// refresh supersedes a previous success even before that quote's deadline.
func verifiedPrices(prices []provider.PriceFact, evidence map[string]Evidence, now time.Time) []provider.PriceFact {
	var result []provider.PriceFact
	for _, f := range prices {
		e := evidence["price:"+f.Region+":"+f.Size]
		if e.State != OfferAvailable || !e.Verified || !e.CheckedAt.Equal(f.ObservedAt) || e.SourceURL == "" || f.SourceURL != e.SourceURL || e.SourceVersion == "" || f.SourceVersion != e.SourceVersion {
			continue
		}
		if f.ObservedAt.After(now) || !now.Before(f.ExpiresAt) || f.ExpiresAt.Sub(f.ObservedAt) > providerFreshness || f.ServerMinor <= 0 || f.IPv4Minor < 0 {
			continue
		}
		result = append(result, f)
	}
	return result
}

func probeState(id string) State {
	if id == "servers" || id == "droplets" {
		return AccountUsable
	}
	return Authenticated
}

var providerRegion = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// DigitalOcean lists its regions only in the selected live size fact. An
// empty region catalogue never suffices for admission without that fact.
func (o Offer) matches(region, size string) bool {
	return o.ID == size && providerRegion.MatchString(region) && (len(o.Regions) == 0 || slices.Contains(o.Regions, region))
}
