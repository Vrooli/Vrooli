package catalog

import (
	"os"
	"slices"
	"strings"
)

type iconSet struct {
	remote                          bool
	own, starter, broken, brokenTab bool
	icon, tab                       asset
	light, dark                     tabVisibility
	brokenPath                      string
	reviewPath                      string
}

func (icons *iconSet) add(root *os.Root, link tag) {
	rel := strings.ToLower(link.attrs["rel"])
	phone := strings.HasPrefix(rel, "apple-touch-icon")
	if rel != "mask-icon" && !phone && !slices.Contains(strings.Fields(rel), "icon") {
		return
	}
	href := link.attrs["href"]
	if href == "data:," {
		return
	}
	tab := !phone && rel != "mask-icon"
	pic := picture(root, href, tab)
	if !icons.usable(pic, href, tab) {
		return
	}
	icons.chooseIcon(pic, phone)
	if tab {
		icons.checkTab(root, link, pic)
	}
}

func (icons *iconSet) usable(pic asset, href string, tab bool) bool {
	if pic.mime == "" {
		icons.broken = true
		icons.brokenPath = publicPath(href)
		icons.brokenTab = icons.brokenTab || tab
		return false
	}
	if pic.unverified {
		icons.reviewPath = publicPath(href)
	}
	return true
}

// Prefer the phone artwork over a tiny tab image, and original art over
// a starter regardless of the order of the links.
func (icons *iconSet) chooseIcon(pic asset, phone bool) {
	if pic.starter {
		icons.starter = true
	} else {
		icons.own = true
	}
	if icons.icon.mime == "" || !pic.starter && (icons.icon.starter || phone) {
		icons.icon = pic
	}
}

// A candidate can be readable in one theme and unusable in the other.
// A readable PNG fallback does not make a faint SVG readable in browsers that pick it.
type tabVisibility struct {
	linked, review bool
	faintPath      string
	pic            asset
}

func (v *tabVisibility) add(pic asset, theme, href string) {
	if pic.starter {
		return
	}
	v.linked = true
	if v.pic.mime == "" || (v.faintPath == "" && pic.mime == "image/svg+xml") {
		v.pic = pic
	}
	switch pic.faint {
	case visualReview:
		v.review = true
	case theme:
		if v.faintPath == "" || pic.mime == "image/svg+xml" {
			v.faintPath = publicPath(href)
			v.pic = pic
		}
	}
}

func (a *App) tabIssue(theme string, v tabVisibility) bool {
	switch {
	case !v.linked:
		a.answer("tab", false, "", "No tab icon for the "+theme+" theme", false)
	case v.faintPath != "":
		a.finding("tab", v.faintPath, v.faintPath+" almost vanishes on a "+theme+" tab", false)
	default:
		return false
	}
	return true
}

func (icons *iconSet) checkTab(root *os.Root, link tag, pic asset) {
	if icons.tab.mime == "" || icons.tab.starter || pic.mime == "image/svg+xml" && !pic.starter {
		icons.tab = pic
	}
	if dark := link.attrs["data-dark-icon"]; dark != "" {
		icons.light.add(pic, "light", link.attrs["href"])
		alternate := picture(root, dark, true)
		if icons.usable(alternate, dark, true) {
			icons.starter = icons.starter || alternate.starter
			icons.dark.add(alternate, "dark", dark)
		}
		return
	}
	media := strings.ToLower(link.attrs["media"])
	if matchesTheme(media, "light") {
		icons.light.add(pic, "light", link.attrs["href"])
	}
	if matchesTheme(media, "dark") {
		icons.dark.add(pic, "dark", link.attrs["href"])
	}
}

func matchesTheme(media, theme string) bool {
	return !strings.Contains(media, "prefers-color-scheme") || strings.Contains(media, theme)
}

func (icons iconSet) kind() string {
	switch {
	case icons.own && icons.starter:
		return "part"
	case icons.broken:
		return "broken"
	case icons.own:
		return "own"
	case icons.starter:
		return "tpl"
	default:
		return "missing"
	}
}

func (a *App) inspectIcons(root *os.Root) {
	var icons iconSet
	for _, link := range a.page.links {
		icons.add(root, link)
	}
	icons.addManifest(root, a.page)
	a.Kind = icons.kind()
	a.icon, a.tab = icons.icon, icons.tab
	a.tabLight, a.tabDark = icons.light.pic, icons.dark.pic
	prefix := "/api/v1/catalog/" + a.Scenario
	if a.icon.mime != "" {
		a.Icon = prefix + "/icon"
	}
	if a.tab.mime != "" {
		a.Tab = prefix + "/tab"
	}
	labels := map[string]string{"part": "Some devices still use a starter icon", "tpl": "Uses the starter icon", "missing": "No icon linked", "broken": "An icon is missing, unreadable or unsafe"}
	if a.Kind == "own" && icons.reviewPath != "" {
		a.skip("icon", "Open "+icons.reviewPath+" in an icon viewer to verify the artwork")
	} else if icons.remote && (a.Kind == "own" || a.Kind == "missing") {
		a.skip("icon", "Review the remote web manifest or app icon on a device")
	} else if a.Kind == "broken" && icons.brokenPath != "" {
		a.finding("icon", icons.brokenPath, labels[a.Kind]+" ("+icons.brokenPath+")", false)
	} else {
		a.answer("icon", a.Kind == "own", "Has its own icon", labels[a.Kind], false)
	}
	a.answerTab(icons)
}

func (a *App) answerTab(icons iconSet) {
	switch {
	case !icons.own:
		a.skip("tab", "Waits for an icon")
	case a.tab.mime == "" || a.tab.starter:
		a.answer("tab", false, "", "No distinct tab icon", false)
	case a.tabIssue("light", icons.light) || a.tabIssue("dark", icons.dark):
		return
	case icons.brokenTab:
		a.skip("tab", "Verify all tab icons after repairing the unreadable file")
	case icons.light.review || icons.dark.review:
		a.skip("tab", "Review the tab image visually on light and dark backgrounds")
	default:
		a.answer("tab", true, "Visible in tabs", "", false)
	}
}
