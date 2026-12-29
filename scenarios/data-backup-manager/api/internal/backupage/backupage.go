// Package backupage says how old the last good backup of each app is, in the
// words the health page and the notices share.
package backupage

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/operatordecision"
)

// Item is one backed-up thing of an app. A zero LastGood means no good backup
// is on record.
type Item struct {
	App      string
	LastGood time.Time
}

// App sums up the items of one app.
type App struct {
	Name  string
	Items int
	// Never counts the items without any good backup.
	Never int
	// Oldest is the oldest good backup among the other items, because an app is
	// only as safe as the item that has waited longest.
	Oldest time.Time
}

// ByApp groups items per app: those with an item that was never backed up come
// first, then the oldest.
func ByApp(items []Item) []App {
	byName := map[string]*App{}
	for _, item := range items {
		app := byName[item.App]
		if app == nil {
			app = &App{Name: item.App}
			byName[item.App] = app
		}
		app.Items++
		switch {
		case item.LastGood.IsZero():
			app.Never++
		case app.Oldest.IsZero() || item.LastGood.Before(app.Oldest):
			app.Oldest = item.LastGood
		}
	}
	apps := make([]App, 0, len(byName))
	for _, app := range byName {
		apps = append(apps, *app)
	}
	sort.Slice(apps, func(i, j int) bool {
		a, b := apps[i], apps[j]
		if (a.Never > 0) != (b.Never > 0) {
			return a.Never > 0
		}
		if !a.Oldest.Equal(b.Oldest) {
			return a.Oldest.Before(b.Oldest)
		}
		return a.Name < b.Name
	})
	return apps
}

// Age is the app's line without its name, such as "23 days" or "never".
func (a App) Age(now time.Time) string {
	switch {
	case a.Never == 0:
		return Days(now, a.Oldest)
	case a.Never == a.Items:
		return "never"
	default:
		return fmt.Sprintf("%s, %d of %d items never", Days(now, a.Oldest), a.Never, a.Items)
	}
}

// Days is the age of a backup in whole days, or in hours within the first two.
func Days(now, at time.Time) string {
	age := max(now.Sub(at), 0)
	if age < 48*time.Hour {
		hours := int(age.Hours())
		return fmt.Sprintf("%d %s", hours, operatordecision.Plural(hours, "hour", "hours"))
	}
	return fmt.Sprintf("%d days", int(age.Hours()/24))
}

// List names up to most apps with their ages and counts the rest.
func List(apps []App, now time.Time, most int, separator string) string {
	lines := make([]string, 0, most+1)
	for i, app := range apps {
		if i == most {
			lines = append(lines, fmt.Sprintf("and %d more", len(apps)-most))
			break
		}
		lines = append(lines, app.Name+": "+app.Age(now))
	}
	return strings.Join(lines, separator)
}
