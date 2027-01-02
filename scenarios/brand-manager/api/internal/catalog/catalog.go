// Package catalog reads deployed identity once for the library, checks and
// Test Genie. A draft cannot make an app pass before its files are delivered.
package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"brand-manager/internal/workspace"

	"github.com/vrooli/repo-contract-go/brandlock"
)

type Answer struct {
	FilePath string `json:"path,omitempty"`
	Kind     string `json:"k"`
	Text     string `json:"t"`
	Fixable  bool   `json:"fixable"`
}

type App struct {
	TabVariants       map[string]string `json:"tabVariants,omitempty"`
	LinkPreview       *linkPreview      `json:"linkPreview,omitempty"`
	VerifiedLock      bool              `json:"verifiedLock,omitempty"`
	Unavailable       string            `json:"unavailable,omitempty"`
	Scenario          string            `json:"s"`
	Name              string            `json:"n"`
	Description       string            `json:"d"`
	Kind              string            `json:"k"`
	Types             []string          `json:"t"`
	Title             string            `json:"ti"`
	Home              string            `json:"hm"`
	Color             string            `json:"k0,omitempty"`
	OG                int               `json:"og"`
	Icon              string            `json:"icon,omitempty"`
	Tab               string            `json:"tabIcon,omitempty"`
	Brand             string            `json:"brand,omitempty"`
	Version           int               `json:"version,omitempty"`
	Answers           map[string]Answer `json:"answers"`
	Issues            []string          `json:"targetIssues,omitempty"`
	External          bool              `json:"external"`
	service           []byte
	page              *page
	icon, tab         asset
	tabLight, tabDark asset
	display           string
	share             string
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
	raw, err := workspace.Settings()
	if err != nil {
		return Policy{}, err
	}
	p := &Policy{Stop: true, OnChange: true, OnApproval: true, Nightly: true}
	if err := json.Unmarshal(raw, &p); err != nil {
		return Policy{}, err
	}
	if p == nil {
		return Policy{}, fmt.Errorf("release settings: expected an object")
	}
	return *p, nil
}

var (
	errManifest = errors.New("read .vrooli/service.json")
	errPage     = errors.New("read ui/index.html")
	errVersion  = errors.New("check approved version")
)

func Inspect(scenario, dir string, policy Policy) (*App, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var config *struct {
		Service  struct{ DisplayName, Description string }
		Branding struct {
			Brand   string
			Version int
		}
	}
	raw, err := readInput(root, ".vrooli/service.json")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errManifest, err)
	}
	if err = json.Unmarshal(raw, &config); err != nil {
		return nil, fmt.Errorf("%w: %w", errManifest, err)
	}
	if config == nil {
		return nil, fmt.Errorf("%w: expected an object", errManifest)
	}
	a := &App{
		Scenario:    scenario,
		service:     raw,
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
	a.page, err = webPage(root)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errPage, err)
	}
	a.inspectSurfaces(root)
	a.checkLegacyTargets(root)
	if err := a.checkVersion(root); err != nil {
		return nil, fmt.Errorf("%w: %w", errVersion, err)
	}
	a.applyPolicy(policy)
	return a, nil
}

func (a *App) inspectSurfaces(root *os.Root) {
	if a.page.raw != nil {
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
	if a.Brand == "" || a.Version != 0 {
		return
	}
	var review string
	a.Issues, review = targetIssues(root, a.service)
	if a.Kind != "na" && a.Kind != "own" {
		return
	}
	if len(a.Issues) > 0 {
		file, _, _ := strings.Cut(a.Issues[0], ":")
		a.finding("icon", file, a.Issues[0], false)
	} else if review != "" {
		a.skip("icon", "Open "+review+" in an icon viewer to verify the artwork")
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
	file := "ui/index.html"
	if q == "ver" {
		file = brandlock.Path
	}
	a.finding(q, file, no, canFix)
}
func (a *App) finding(q, file, why string, canFix bool) {
	a.Answers[q] = Answer{Kind: "w", Text: why, Fixable: canFix, FilePath: file}
}

func (p Policy) Blocks(scenario, id string) bool {
	return p.Stop && slices.Contains(p.Outside, scenario) && p.M[id] != "off" && p.Muted[scenario+"|"+id] == ""
}
