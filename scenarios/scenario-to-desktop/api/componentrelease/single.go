package componentrelease

import (
	list "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/proto"
	"slices"
)

// A shop may act on a single app only. The desktop operator may still approve
// a batch directly. Include the previous packages for an explicit withdrawal.
func singleAppChange(before, after *list.AppList) *domain.AppListChange {
	previous := map[string]*list.ListedApp{}
	next := map[string]*list.ListedApp{}
	for _, entry := range before.Apps {
		previous[entry.Id] = entry
	}
	for _, entry := range after.Apps {
		next[entry.Id] = entry
	}
	var ids []string
	for id, entry := range previous {
		if !proto.Equal(entry, next[id]) {
			ids = append(ids, id)
		}
	}
	for id := range next {
		if previous[id] == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) != 1 {
		return nil
	}
	id := ids[0]
	without := func(entries []*list.WithdrawnApp) []*list.WithdrawnApp {
		var out []*list.WithdrawnApp
		for _, entry := range entries {
			if entry.Id != id {
				out = append(out, entry)
			}
		}
		return out
	}
	if !slices.EqualFunc(without(before.Withdrawn), without(after.Withdrawn), func(a, b *list.WithdrawnApp) bool { return proto.Equal(a, b) }) {
		return nil
	}
	item := next[id]
	change := &domain.AppListChange{AppId: id}
	if item == nil {
		if !slices.ContainsFunc(after.Withdrawn, func(app *list.WithdrawnApp) bool { return app.Id == id }) {
			return nil
		}
		item = previous[id]
		change.Withdrawn = true
	}
	for _, pkg := range item.Packages {
		change.Packages = append(change.Packages, &domain.AppListPackage{Version: pkg.Version, Sha256: pkg.Sha256, EntryUrl: pkg.EntryUrl})
	}
	return change
}
