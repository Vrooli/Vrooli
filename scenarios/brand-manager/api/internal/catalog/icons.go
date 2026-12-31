package catalog

import (
	"os"
	"slices"
	"strings"
)

type iconSet struct {
	own, starter, broken bool
	icon, tab            asset
	faint                string
}

func (icons *iconSet) add(root *os.Root, link tag) {
	rel := strings.ToLower(link.attrs["rel"])
	phone := strings.HasPrefix(rel, "apple-touch-icon")
	if rel != "mask-icon" && !phone && !slices.Contains(strings.Fields(rel), "icon") {
		return
	}
	href := link.attrs["href"]
	if href == "" || href == "data:," {
		return
	}
	pic := picture(root, href, !phone)
	if pic.mime == "" {
		icons.broken = true
		return
	}
	icons.chooseIcon(pic, phone)
	if !phone && rel != "mask-icon" {
		icons.checkTab(root, link, pic)
	}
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

func (icons *iconSet) checkTab(root *os.Root, link tag, pic asset) {
	if icons.tab.mime == "" || pic.mime == "image/svg+xml" {
		icons.tab = pic
	}
	media := strings.ToLower(link.attrs["media"])
	if dark := link.attrs["data-dark-icon"]; dark != "" {
		alternate := picture(root, dark, true)
		if alternate.mime == "" || alternate.starter {
			icons.broken = true
		} else if alternate.faint == "dark" {
			icons.faint = "dark"
		}
		media = "prefers-color-scheme: light"
	}
	if pic.faint != "" && !pic.starter && matchesTheme(media, pic.faint) {
		icons.faint = pic.faint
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
	a.Kind = icons.kind()
	a.icon, a.tab = icons.icon, icons.tab
	prefix := "/api/v1/catalog/" + a.Scenario
	if a.icon.mime != "" {
		a.Icon = prefix + "/icon"
	}
	if a.tab.mime != "" {
		a.Tab = prefix + "/tab"
	}
	labels := map[string]string{"part": "Some devices still use a starter icon", "tpl": "Uses the starter icon", "missing": "No icon linked", "broken": "An icon is missing, unreadable or unsafe"}
	a.answer("icon", a.Kind == "own", "Has its own icon", labels[a.Kind], false)
	a.answerTab(icons.own, icons.faint)
}

func (a *App) answerTab(own bool, faint string) {
	switch {
	case !own:
		a.skip("tab", "Waits for an icon")
	case a.tab.mime == "" || a.tab.starter:
		a.answer("tab", false, "", "No distinct tab icon", false)
	case a.tab.mime == "image/x-icon" || a.tab.mime == "image/webp":
		a.skip("tab", "Review the tab image visually")
	default:
		a.answer("tab", faint == "", "Visible in tabs", "Almost vanishes on a "+faint+" tab", false)
	}
}
