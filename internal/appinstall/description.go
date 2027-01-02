package appinstall

import (
	"context"
	"errors"

	repocontract "github.com/vrooli/repo-contract-go"
)

// DesktopDescription inspects one offered app on demand. It fetches only
// signed metadata, never an archive. The actual plan and apply independently
// reread their inputs. A private catalog cannot authorize public downloads.
func (a *Apps) DesktopDescription(ctx context.Context, id, digest string, sequence uint64) ([]byte, error) {
	if !a.bundled || a.catalog == nil || a.catalog.Private || !repocontract.IsScenarioSlug(id) || digest == "" || sequence == 0 {
		return nil, errors.New("the desktop cannot check this app")
	}
	kept, err := a.site.Kept()
	if err != nil {
		return nil, err
	}
	if !kept.Fresh || !kept.Reachable || kept.RefusedReason != "" || kept.List.GetSequence() != sequence {
		return nil, errors.New("check the app list again before reviewing this app")
	}
	view, err := a.look(ctx, id, kept.List)
	if err != nil {
		return nil, err
	}
	if view.Offered == nil || view.Offered.Included || view.Installed != nil || view.OfferDigest != digest || view.Price != PriceIncluded {
		return nil, errors.New("this release is no longer offered for this computer")
	}
	entry, err := a.packageEntry(ctx, view.Offered.ID, &view)
	if err != nil {
		return nil, err
	}
	return entry.Manifest, nil
}
