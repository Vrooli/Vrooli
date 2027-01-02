package catalog

import (
	"net/url"
	"os"
	"strings"
)

// Resolve app icons against the manifest URL. Resolving against the page
// instead silently checks the wrong file for a nested web manifest.
func (p *page) manifestIcons(visit func(href string)) {
	entries, ok := p.manifest["icons"]
	if !ok {
		return
	}
	icons, ok := entries.([]any)
	if !ok {
		visit("")
		return
	}
	base, err := url.Parse(p.manifestHref)
	if err != nil {
		return
	}
	for _, entry := range icons {
		icon, _ := entry.(map[string]any)
		src := strings.TrimSpace(text(icon, "src"))
		ref, err := url.Parse(src)
		if err != nil || src == "" {
			visit("")
			continue
		}
		visit(base.ResolveReference(ref).String())
	}
}

func (icons *iconSet) addManifest(root *os.Root, p *page) {
	if externalImage(p.manifestHref) {
		icons.remote = true
		return
	}
	seen := map[string]bool{}
	p.manifestIcons(func(href string) {
		if externalImage(href) {
			icons.remote = true
			return
		}
		rel := publicPath(href)
		if rel == "" {
			icons.broken = true
			icons.brokenPath = p.manifestPath
			return
		}
		if seen[rel] {
			return
		}
		seen[rel] = true
		pic := picture(root, href, false)
		if icons.usable(pic, href, false) {
			icons.chooseIcon(pic, false)
		}
	})
}
