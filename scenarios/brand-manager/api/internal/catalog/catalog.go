// Package catalog reads deployed identity once for the library, checks and
// Test Genie. A draft cannot make an app pass before its files are delivered.
package catalog

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"brand-manager/internal/workspace"

	"github.com/vrooli/repo-contract-go/brandlock"
)

type Answer struct {
	Kind    string `json:"k"`
	Text    string `json:"t"`
	Fixable bool   `json:"fixable"`
}

type App struct {
	Scenario    string            `json:"s"`
	Name        string            `json:"n"`
	Description string            `json:"d"`
	Kind        string            `json:"k"`
	Types       []string          `json:"t"`
	Title       string            `json:"ti"`
	Home        string            `json:"hm"`
	Color       string            `json:"k0,omitempty"`
	OG          int               `json:"og"`
	Icon        string            `json:"icon,omitempty"`
	Tab         string            `json:"tabIcon,omitempty"`
	Brand       string            `json:"brand,omitempty"`
	Version     int               `json:"version,omitempty"`
	Answers     map[string]Answer `json:"answers"`
	Issues      []string          `json:"targetIssues,omitempty"`
	External    bool              `json:"external"`
	page        *page
	icon, tab   asset
	display     string
	share       string
}

type Policy struct {
	OnChange   bool `json:"when_app"`
	OnApproval bool `json:"when_ok"`
	Nightly    bool `json:"when_night"`
	Outside    []string
	Stop       bool
	M          map[string]string
	Muted      map[string]string
}

func LoadPolicy() (Policy, error) {
	p := Policy{Stop: true, OnChange: true, OnApproval: true, Nightly: true}
	raw, err := workspace.Settings()
	if err == nil {
		err = json.Unmarshal(raw, &p)
	}
	return p, err
}

func Inspect(scenario, dir string, policy Policy) (*App, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var config struct {
		Service  struct{ DisplayName, Description string }
		Branding struct {
			Brand   string
			Version int
		}
	}
	if err = json.Unmarshal(read(root, ".vrooli/service.json"), &config); err != nil {
		return nil, fmt.Errorf("%s service manifest: %w", scenario, err)
	}
	a := &App{
		Scenario:    scenario,
		display:     strings.TrimSpace(config.Service.DisplayName),
		Description: strings.TrimSpace(config.Service.Description),
		Brand:       config.Branding.Brand,
		Version:     config.Branding.Version,
		Kind:        "na",
		Answers:     map[string]Answer{},
		External:    slices.Contains(policy.Outside, scenario),
		Types:       []string{},
	}
	a.Name = first(a.display, scenario)
	a.inspectSurfaces(root)
	a.checkLegacyTargets(root)
	a.checkVersion(dir)
	a.applyPolicy(policy)
	return a, nil
}

func (a *App) inspectSurfaces(root *os.Root) {
	p := parsePage(root)
	a.page = p
	if p.raw != nil {
		a.Types = append(a.Types, "web")
		a.readWeb(root)
	} else {
		for _, q := range []string{"icon", "tab", "name", "link"} {
			a.skip(q, "No web page")
		}
	}
	for _, part := range []string{"cli", "desktop", "android", "api"} {
		if info, e := root.Stat(part); e == nil && info.IsDir() {
			a.Types = append(a.Types, part)
		}
	}
}

func (a *App) checkLegacyTargets(root *os.Root) {
	if a.Brand != "" && a.Version == 0 {
		a.Issues = targetIssues(root)
		if len(a.Issues) > 0 && (a.Kind == "na" || a.Kind == "own") {
			a.answer("icon", false, "", a.Issues[0], false)
		}
	}
}

func (a *App) applyPolicy(policy Policy) {
	scenario := a.Scenario
	for id, r := range a.Answers {
		if note := policy.Muted[scenario+"|"+id]; note != "" {
			a.skip(id, "Set aside. "+note)
			continue
		}
		if r.Kind == "w" && policy.Blocks(scenario, id) {
			r.Kind = "b"
			a.Answers[id] = r
		}
	}
}

func (a *App) skip(q, why string) { a.Answers[q] = Answer{Kind: "q", Text: why} }

func (a *App) answer(q string, ok bool, yes, no string, canFix bool) {
	if ok {
		a.Answers[q] = Answer{Text: yes}
		return
	}
	a.Answers[q] = Answer{Kind: "w", Text: no, Fixable: canFix}
}

func (a *App) readWeb(root *os.Root) {
	p := a.page
	a.Title = p.title
	a.Home = first(text(p.manifest, "short_name"), text(p.manifest, "name"), p.content("apple-mobile-web-app-title"), p.content("application-name"))
	a.Color = first(p.content("theme-color"), text(p.manifest, "theme_color"))
	a.inspectIcons(root)
	canFix := p.close >= 0 && a.display != "" && a.Version == 0
	a.checkName(canFix)
	a.checkLink(root, canFix)
}

func (a *App) checkName(canFix bool) {
	p := a.page
	bad := ""
	switch {
	case a.display == "":
		bad = "No display name in service.json"
	case a.Home == "":
		bad = "No home screen name"
	case a.Home != a.Name:
		bad = "Home screen shows “" + a.Home + "”"
	case !strings.Contains(strings.ToLower(a.Title), strings.ToLower(a.Name)):
		bad = "Tab title does not include “" + a.Name + "”"
	}
	for _, key := range []string{"apple-mobile-web-app-title", "application-name"} {
		if s := p.content(key); s != "" && s != a.Name {
			bad = "Shows “" + s + "”"
		}
	}
	a.answer("name", bad == "", "Shows its real name", bad, canFix)
}

func (p *page) shareImage(root *os.Root) string {
	for _, href := range []string{p.content("og:image"), p.content("twitter:image"), "/public/og-image.png", "/og-image.png"} {
		if href == "" {
			continue
		}
		if pic := picture(root, href, false); pic.mime != "" && !pic.starter {
			return href
		}
	}
	return ""
}

func (a *App) checkLink(root *os.Root, canFix bool) {
	p := a.page
	a.share = p.shareImage(root)
	if a.share != "" && p.content("og:image") == a.share && p.content("og:title") != "" && p.content("og:description") != "" {
		a.OG = 1
	}
	reason := "Missing link title or description"
	if a.share == "" || a.share != p.content("og:image") {
		reason = "No usable local preview image"
	}
	a.answer("link", a.OG == 1, "Has a picture and a line", reason, canFix && a.share != "" && a.Description != "")
}

func (a *App) checkVersion(dir string) {
	if err := brandlock.Verify(dir); err != nil {
		a.answer("ver", false, "", err.Error(), false)
		return
	}
	if a.Brand == "" {
		a.skip("ver", "No approved brand linked")
		return
	}
	legacy := a.Version == 0
	if legacy {
		m, _ := a.page.manifest["_brand"].(map[string]any)
		if n, ok := m["version"].(float64); ok && text(m, "slug") == a.Brand {
			a.Version = int(n)
		}
	}
	latest := a.latestVersion(legacy)
	if latest < 1 {
		a.skip("ver", "No approved version available for comparison")
		return
	}
	if a.Version != latest {
		a.answer("ver", false, "", fmt.Sprintf("App version %d, approved version %d", a.Version, latest), false)
		return
	}
	if legacy {
		a.skip("ver", "No file hashes recorded yet")
		return
	}
	a.answer("ver", true, fmt.Sprintf("Version %d, as approved", a.Version), "", false)
}

func (p Policy) Blocks(scenario, id string) bool {
	return p.Stop && slices.Contains(p.Outside, scenario) && p.M[id] != "off" && p.Muted[scenario+"|"+id] == ""
}

func (a *App) latestVersion(legacy bool) int {
	var latest struct {
		Ver  int
		Apps []string
	}
	data, err := workspace.Approved(a.Brand, 0)
	if err == nil {
		if json.Unmarshal(data, &latest) == nil {
			return latest.Ver
		}
		return 0
	}
	// Older declarations use the brand slug. Migrated designs are keyed by
	// their assigned scenario, so require the recorded association.
	if legacy {
		data, err = workspace.Approved(a.Scenario, 0)
		if err == nil && json.Unmarshal(data, &latest) == nil && slices.Contains(latest.Apps, a.Scenario) {
			return latest.Ver
		}
	}
	return 0
}
