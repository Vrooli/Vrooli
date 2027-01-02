package catalog

import (
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/vrooli/repo-contract-go/brandlock"
)

type linkPreview struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty"`
	Linked      bool   `json:"linked,omitempty"`
	Remote      bool   `json:"remote,omitempty"`
}

func (a *App) tabImages() {
	if a.tabLight.mime == "" && a.tabDark.mime == "" {
		return
	}
	a.TabVariants = map[string]string{}
	for key, pic := range map[string]asset{"light": a.tabLight, "dark": a.tabDark} {
		if pic.mime != "" {
			a.TabVariants[key] = "/api/v1/catalog/" + a.Scenario + "/tab-" + key
		}
	}
}

func (a *App) readWeb(root *os.Root) {
	p := a.page
	a.Title = p.title
	a.Home = first(text(p.manifest, "short_name"), text(p.manifest, "name"), p.content("apple-mobile-web-app-title"), p.content("application-name"))
	a.Color = first(p.content("theme-color"), text(p.manifest, "theme_color"))
	a.inspectIcons(root)
	a.tabImages()
	_, lockErr := root.Lstat(brandlock.Path)
	canFix := p.close >= 0 && a.display != "" && a.Version == 0 && errors.Is(lockErr, os.ErrNotExist)
	canFix = canFix && safeMetadataPath(root, "ui/index.html")
	a.checkName(canFix && (p.manifest == nil || safeMetadataPath(root, p.manifestPath)))
	a.checkLink(root, canFix)
}

func (a *App) checkName(canFix bool) {
	p := a.page
	bad, file := "", "ui/index.html"
	switch {
	case a.display == "":
		a.finding("name", ".vrooli/service.json", "No display name in service.json", false)
		return
	case externalImage(p.manifestHref):
		a.skip("name", "Verify the home screen name in the remote web manifest")
		return
	case p.manifestHref != "" && p.manifest == nil:
		a.finding("name", first(p.manifestPath, file), "The linked web manifest is missing or unreadable", false)
		return
	case a.Home == "":
		bad = "No home screen name"
	case a.Home != a.Name:
		if first(text(p.manifest, "short_name"), text(p.manifest, "name")) != "" {
			file = p.manifestPath
		}
		bad = "Home screen shows “" + a.Home + "”"
	case !strings.Contains(strings.ToLower(a.Title), strings.ToLower(a.Name)):
		bad = "Tab title does not include “" + a.Name + "”"
	}
	if bad != "" {
		a.finding("name", file, bad, canFix)
		return
	}
	for _, key := range []string{"apple-mobile-web-app-title", "application-name"} {
		if s := p.content(key); s != "" && s != a.Name {
			bad = "Shows “" + s + "”"
		}
	}
	a.answer("name", bad == "", "Shows its real name", bad, canFix)
}

func (p *page) shareImage(root *os.Root) (string, asset) {
	for _, href := range []string{p.content("og:image"), p.content("twitter:image"), "/public/og-image.png", "/og-image.png"} {
		if href == "" {
			continue
		}
		if pic := picture(root, href, false); pic.mime != "" && !pic.starter {
			return href, pic
		}
	}
	return "", asset{}
}

func externalImage(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "")
}

func (a *App) checkLink(root *os.Root, canFix bool) {
	p := a.page
	a.LinkPreview = &linkPreview{Title: p.content("og:title"), Description: p.content("og:description"), Remote: externalImage(p.content("og:image"))}
	hasCopy := a.LinkPreview.Title != "" && a.LinkPreview.Description != ""
	if a.LinkPreview.Remote {
		a.checkRemoteCopy(hasCopy)
		return
	}
	a.share, _ = p.shareImage(root)
	if a.share != "" {
		a.LinkPreview.Image = "/api/v1/catalog/" + a.Scenario + "/share"
	}
	a.LinkPreview.Linked = a.share != "" && p.content("og:image") == a.share
	if a.LinkPreview.Linked && hasCopy {
		a.OG = 1
	}
	reason := "Missing link title or description"
	if !a.LinkPreview.Linked {
		reason = "No usable local preview image"
	}
	a.answer("link", a.OG == 1, "Has a picture and a line", reason, canFix && a.share != "" && a.Description != "")
}

func (a *App) checkRemoteCopy(hasCopy bool) {
	if hasCopy {
		a.skip("link", "Review the external preview image in a shared link")
		return
	}
	a.finding("link", "ui/index.html", "Missing link title or description", false)
}
