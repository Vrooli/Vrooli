package listing

import (
	"fmt"
	"strings"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// PublicPages exports a reviewable metadata fragment, never an entire private listing.
// Publication is a separate operation performed by the website owner.
func PublicPages(d *ramp.Listing) (map[string]any, error) {
	if d == nil || d.Revision <= 0 {
		return nil, fmt.Errorf("%w: save the listing first", ErrInvalid)
	}
	pages := map[string]any{"app": d.App, "revision": d.Revision}
	for _, key := range []string{"collect", "sharing", "ai", "age", "deletion", "conditions", "support"} {
		fact := d.Facts[key]
		if fact.Source != "operator" || strings.TrimSpace(fact.Value) == "" {
			return nil, fmt.Errorf("%w: confirm %s before making public pages", ErrInvalid, key)
		}
		pages[key] = strings.TrimSpace(fact.Value)
	}
	return map[string]any{"listing_pages": pages}, nil
}
