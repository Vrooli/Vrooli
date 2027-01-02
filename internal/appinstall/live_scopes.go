package appinstall

import (
	"github.com/vrooli/vrooli/internal/applist"
)

// DesktopScopes exposes the pinned desktop catalog's live read scope lookup.
type DesktopScopes interface {
	LiveReadScope(app string) (string, bool)
}

// OpenDesktopScopes opens only the verified, build-pinned desktop catalog.
func OpenDesktopScopes(root string) (DesktopScopes, error) {
	catalog, err := applist.OpenDesktop(root)
	if err != nil {
		return nil, err
	}
	return catalog, nil
}
