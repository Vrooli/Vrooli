package shops

import (
	"context"
	"crypto/sha256"
	"deployment-manager/internal/shops"
	"deployment-manager/profiles"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/vrooli/api-core/discovery"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// Destination binds each decision to the saved profile, including the remote
// account and the exact plans. Only public coordinates belong in these fields.
type Destination struct {
	Profiles profiles.Repository
	Ledger   shops.Ledger
	Resolve  func(context.Context, string) (string, error)
	client   *http.Client
	public   *http.Client
	token    func(string) (string, error)
	trust    []byte
}
type ownerSession struct{}
type destinationConfig struct {
	Version   string `json:"version"`
	SHA       string `json:"sha256"`
	Publisher string `json:"publisher_id"`
	Item      string `json:"item_id"`
	Build     string `json:"build_id"`
	Target    string `json:"target"`
	Stage     string `json:"stage_dir"`
	Site      string `json:"site"`
	AppPlan   string `json:"app_plan"`
	ListPlan  string `json:"list_plan"`
	// Omit absent plugin fields to preserve existing destination approvals.
	PackageID      string `json:"package_id,omitempty"`
	SourceRevision string `json:"source_revision,omitempty"`
	Coordinate     string `json:"coordinate,omitempty"`
}

var hexDigest = regexp.MustCompile("^[a-f0-9]{64}$")
var resourceID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var chromeID = regexp.MustCompile("^[a-p]{32}$")

func configOf(p profiles.Profile, shop string) (destinationConfig, bool) {
	raw, err := json.Marshal(p.Settings)
	var cfg struct {
		Shops map[string]destinationConfig `json:"shops"`
	}
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		return destinationConfig{}, false
	}
	c := cfg.Shops[shop]
	if c.Version == "" || !hexDigest.MatchString(c.SHA) {
		return c, false
	}
	if shop == "dir" {
		return c, c.validPlugin()
	}
	if shop == "chrome" {
		return c, resourceID.MatchString(c.Build) && chromeID.MatchString(c.Item) && resourceID.MatchString(c.Publisher)
	}

	return c, shop == "vrooli" && c.librarySiteValid()
}

func (c destinationConfig) librarySiteValid() bool {
	site, err := url.Parse(c.Site)

	return err == nil && site.Scheme == "https" && site.Hostname() != "" && site.User == nil && site.Path == "" && site.RawQuery == "" && site.Fragment == "" && c.Target != ""
}

func (c destinationConfig) approval() string {
	b, _ := json.Marshal(c)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (a Destination) Project(ctx context.Context, v *View, app, platform, channel string) error {
	// These adapters previously used partly_open for a public listing
	// without installation evidence. Preserve the original receipt.
	if v.State == "partly_open" && (v.ID == "chrome" || v.ID == "vrooli") {
		v.State = "listed"
	}
	available, err := a.Profiles.List(ctx)
	if err != nil {
		return err
	}
	v.Actions = []string{"check"}
	chosen, c, ambiguous := destinationProfile(available, app, v.ID, v.Profile)
	if ambiguous {
		v.Parts = append(v.Parts, ramp.Part{Who: "you", ShopAction: "choose-profile", What: "Choose one " + v.Name + " release profile", Proof: "The account and version to use"})
		return nil
	}
	if chosen == "" || channel != "stable" {
		v.Parts = append(v.Parts, ramp.Part{Who: "agent", What: "Link the " + v.Name + " release profile", Proof: "A stable build, its SHA-256 and the destination"})
		return nil
	}

	c.project(v, chosen)
	if v.ID == "chrome" {
		a.verifyChromeSubmission(ctx, v)
	}
	return nil
}

func destinationProfile(available []profiles.Profile, app, shop, selected string) (id string, config destinationConfig, ambiguous bool) {
	for _, p := range available {
		if p.Scenario != app || selected != "" && selected != p.ID {
			continue
		}
		candidate, ok := configOf(p, shop)
		if !ok {
			continue
		}
		if id != "" {
			return "", destinationConfig{}, true
		}
		id, config = p.ID, candidate
	}
	return id, config, false
}

func (a Destination) verifyChromeSubmission(ctx context.Context, v *View) {
	// Historical observations may predate the exact submission check. Do
	// not expose a public decision based on the remote version alone.
	if v.State == "ready" && v.Receipt != nil && v.Receipt.Action == "observe" {
		last, err := a.Ledger.LastTransfer(ctx, v.Receipt.ShopRequest)
		if err != nil || !sameChromeTransfer(last, v.Receipt.ShopRequest) || last.Action != "submit" || last.State != "in_review" {
			v.State = "needs_you"
			v.Actions = []string{"observe"}
			v.Parts = append(v.Parts, ramp.Part{What: "Verify the submission receipt in Chrome", Who: "you", Proof: "The same ZIP must have been submitted for staged review."})
		}
	}
}

func (c destinationConfig) project(v *View, chosen string) {
	v.Profile, v.ApprovalID, v.Version, v.Digest = chosen, c.approval(), c.Version, c.SHA
	if v.Receipt != nil && (v.Receipt.Version != c.Version || v.Receipt.Digest != c.SHA || v.Receipt.ApprovalID != c.approval()) {
		v.Receipt = nil
		v.State = "none"
	}

	if v.ID == "dir" {
		c.pluginActions(v)
		return
	}
	c.actions(v)
	if v.ID == "vrooli" && c.ListPlan != "" {
		switch v.State {
		case "none", "ready":
			v.Actions = append(v.Actions, "status", "open", "withdraw")
		case "closed":
			v.Actions = []string{"status", "observe", "restore"}
		}

	}
}

func (c destinationConfig) actions(v *View) {
	v.Actions = []string{"check", "pack", "observe"}
	switch v.State {
	case "ready":
		readyActions(v)
	case "ready_to_send":
		if v.ID == "chrome" {
			v.Actions = []string{"submit", "observe"}
		} else {
			v.Actions = []string{"status", "observe"}
			if c.ListPlan != "" {
				v.Actions = append(v.Actions, "open")
			}
		}
	case "in_review":
		v.Actions = []string{"observe", "halt"}
	case "waiting", "not_sure":
		v.Actions = []string{"observe"}
	case "open", "listed":
		v.Actions = []string{"observe", "withdraw", "restore"}
		if v.ID == "chrome" {
			v.Actions = []string{"observe", "status"}
			if chromeID.MatchString(c.Item) {
				v.ChromeItem = c.Item
			}
			v.Parts = append(v.Parts, ramp.Part{Who: "you", ShopAction: "verify-install", What: "Confirm installation from the Chrome Web Store", Proof: "Open the published version in a clean browser"})
		}
	}
}

func readyActions(v *View) {
	v.Actions = []string{"put", "observe"}
	if v.ID == "chrome" && v.Receipt != nil && v.Receipt.Action == "observe" {
		v.Actions = []string{"observe", "open", "halt"}
	}
}

func (a Destination) Call(ctx context.Context, q ramp.ShopRequest) (string, string, error) {
	p, err := a.Profiles.Get(ctx, q.Profile)
	if err != nil || p == nil || p.ID != q.Profile || p.Scenario != q.App || q.Channel != "stable" {
		return refused("Choose this app’s stable release profile.")
	}
	c, ok := configOf(*p, q.Shop)
	if !ok || q.Version != c.Version || q.Digest != c.SHA || q.ApprovalID != c.approval() {
		return refused("Refresh the shop and confirm its exact build and destination.")
	}

	return a.callConfigured(ctx, c, q)
}

func (a Destination) callConfigured(ctx context.Context, c destinationConfig, q ramp.ShopRequest) (string, string, error) {
	if a.Resolve == nil {
		a.Resolve = discovery.ResolveScenarioURLDefault
	}
	if a.client == nil {
		a.client = &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if q.Action == "report" {
		return "needs_you", "Installs, sales, reviews and crashes are not counted by this connection.", nil
	}
	if a.public == nil {
		a.public = publicClient()
	}
	if q.Shop == "chrome" {
		return a.chrome(ctx, c, q)
	}
	if q.Shop == "dir" {
		return a.plugin(ctx, c, q)
	}
	return a.library(ctx, c, q)
}

func refused(reason string) (string, string, error) { return "refused", reason, nil }
