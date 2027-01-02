package routing

import (
	"strings"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

type providerHitKey struct {
	providerID string
	identity   hitIdentity
}

// A category cannot identify an individual result. Without a locator,
// only the same in-memory object can carry evidence across reordering.
type hitIdentity struct {
	kind, id, path string
	anonymous      *routingv1.SearchHit
}

func passageKey(hit *routingv1.SearchHit) hitIdentity {
	if strings.TrimSpace(hit.GetId()) == "" && strings.TrimSpace(hit.GetPath()) == "" {
		return hitIdentity{anonymous: hit}
	}
	return hitIdentity{kind: hit.GetType(), id: hit.GetId(), path: hit.GetPath()}
}

// Keep distinct passage IDs until choosing a representative. Only document
// providers can use a shared path to identify the same underlying resource.
func documentKey(hit *routingv1.SearchHit) hitIdentity {
	key := passageKey(hit)
	switch key.kind {
	case "", "doc", "document":
		if path := strings.TrimSpace(key.path); path != "" {
			key.id, key.path = "", path
		}
	}
	return key
}

// collapseDocumentHits makes the fan-out document-oriented before any shared
// reranking or response construction. Providers commonly return several
// passages for one source document; treating those passages as independent
// response slots wastes the page and lets a later chunk overwrite an earlier
// reranker judgment. The highest provider-score passage is the representative
// and merged_count makes the folding observable to consumers.
func collapseDocumentHits(groups []*routingv1.ProviderResultGroup) []*routingv1.ProviderResultGroup {
	for _, group := range groups {
		if group == nil {
			continue
		}
		positions := make(map[hitIdentity]int, len(group.Hits))
		// The first encounter fixes the slot even when a later passage wins.
		collapsed := group.Hits[:0]
		for _, hit := range group.Hits {
			if hit == nil {
				continue
			}
			key := documentKey(hit)
			count := max(hit.GetMergedCount(), 1)
			slot, ok := positions[key]
			if !ok {
				positions[key] = len(collapsed)
				hit.MergedCount = count
				collapsed = append(collapsed, hit)
				continue
			}
			previous := collapsed[slot]
			if previous == hit {
				continue
			}
			count += previous.GetMergedCount()
			if hit.GetScore() > previous.GetScore() {
				collapsed[slot] = hit
			}
			collapsed[slot].MergedCount = count
		}
		clear(group.Hits[len(collapsed):])
		group.Hits = collapsed
	}
	return groups
}
