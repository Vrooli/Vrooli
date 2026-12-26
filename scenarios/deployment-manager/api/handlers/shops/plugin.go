package shops

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

var pluginID = regexp.MustCompile("^[a-f0-9]{16}$")
var pluginRevision = regexp.MustCompile("^([a-f0-9]{40}|[a-f0-9]{64})$")
var stableManifest = regexp.MustCompile("^/v2/([a-z0-9]+([._-]+[a-z0-9]+)*/)+manifests/stable$")

// The coordinate is an approval constraint. Only the package owner contacts
// the registry and supplies its credentials.
func (c destinationConfig) validPlugin() bool {
	u, err := url.Parse(c.Coordinate)
	return pluginID.MatchString(c.PackageID) && pluginRevision.MatchString(c.SourceRevision) &&
		err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil &&
		stableManifest.MatchString(u.Path) && c.Coordinate == "https://"+u.Host+u.Path
}

func (c destinationConfig) pluginActions(v *View) {
	v.HumanJobs = append([]string{"Review " + c.Coordinate}, v.HumanJobs...)
	v.Actions = []string{"check", "observe"}
	switch v.State {
	case "waiting", "not_sure", "needs_you":
		v.Actions = []string{"observe"}
	case "listed":
		v.Parts = append(v.Parts, ramp.Part{Who: "you", What: "Try the plugin in an assistant", Proof: "Ask the assistant to find the tool and use it in a fresh session."})
	default:
		if len(v.Parts) == 0 {
			v.Actions = append(v.Actions, "open")
		}
	}
}

type pluginPublication struct {
	Scenario       string `json:"scenario"`
	SourceRevision string `json:"source_revision"`
	Digest         string `json:"digest"`
	Coordinate     string `json:"coordinate"`
	Channel        string `json:"channel"`
}

func (a Destination) plugin(ctx context.Context, c destinationConfig, q ramp.ShopRequest) (string, string, error) {
	if q.Platform != "tool" {
		return refused("Choose the plugin package for this app.")
	}
	if q.Action != "observe" && q.Action != "check" && q.Action != "open" {
		return refused("This connection can check and publish a plugin. It cannot remove one.")
	}
	base, err := a.Resolve(ctx, "scenario-to-plugin")
	if err != nil {
		return refused("Connect Scenario to Plugin and check the package again.")
	}
	endpoint := strings.TrimRight(base, "/") + "/api/v1/package/" + c.PackageID
	bearer, _ := ctx.Value(ownerSession{}).(string)
	token := strings.TrimPrefix(bearer, "Bearer ")
	target := pluginPublication{q.App, c.SourceRevision, "sha256:" + c.SHA, c.Coordinate, q.Channel}
	switch q.Action {
	case "check":
		var result struct {
			Package struct {
				ID             string `json:"id"`
				Scenario       string `json:"scenario"`
				SourceRevision string `json:"source_revision"`
				Digest         string `json:"digest"`
			} `json:"package"`
		}
		if err := a.request(ctx, http.MethodGet, endpoint, token, "", nil, &result); err != nil {
			return refused("Cannot read the saved plugin package.")
		}
		p := result.Package
		if p.ID != c.PackageID || p.Scenario != q.App || p.SourceRevision != c.SourceRevision || p.Digest != target.Digest {
			return refused("The plugin package differs from this release profile.")
		}
		return "ready", "The saved package matches. Publishing will check release approval and signed evidence for " + c.Coordinate, nil
	case "observe":
		return a.observePlugin(ctx, endpoint+"/publication", token, c.PackageID, target)
	default:
		return a.publishPlugin(ctx, endpoint+"/publication", token, q.Profile, target)
	}
}

// Publication decisions name the release gate. The registry observation
// describes the package independently of the profile used to release it.
type pluginDecision struct {
	pluginPublication
	ProfileID string `json:"profile_id"`
}

func (a Destination) publishPlugin(ctx context.Context, endpoint, token, profile string, target pluginPublication) (string, string, error) {
	body, err := json.Marshal(pluginDecision{target, profile})
	if err != nil {
		return "", "", err
	}
	var result struct {
		Published    bool   `json:"published"`
		Refusal      string `json:"refusal"`
		Digest       string `json:"digest"`
		Coordinate   string `json:"coordinate"`
		Confirmation string `json:"confirmation_reference"`
	}
	if err := a.request(ctx, http.MethodPost, endpoint, token, "application/json", body, &result); err != nil {
		return "", "", err
	}
	if !result.Published && result.Coordinate == "" && result.Confirmation == "" {
		switch {
		case strings.HasPrefix(result.Refusal, "PLG-DIST-GATE:"):
			return refused("Check the approved revision and registry destination in Scenario to Plugin.")
		case strings.HasPrefix(result.Refusal, "PLG-DIST-ATTEST:"):
			return refused("Check the package and its signed evidence in Scenario to Plugin.")
		case strings.HasPrefix(result.Refusal, "PLG-DIST-REGISTRY:"):
			return refused("Check the registry connection and saved package in Scenario to Plugin.")
		}
	}
	if !result.Published || result.Refusal != "" || result.Digest != target.Digest || result.Coordinate != target.Coordinate || result.Confirmation != target.Coordinate {
		return "", "", errors.New("plugin publication is unconfirmed")
	}
	return "waiting", "The registry accepted the package. Check the public copy to confirm its listing.", nil
}

func (a Destination) observePlugin(ctx context.Context, endpoint, token, id string, target pluginPublication) (string, string, error) {
	var result struct {
		pluginPublication
		PackageID string `json:"package_id"`
		Listed    *bool  `json:"listed"`
	}
	if err := a.request(ctx, http.MethodGet, endpoint+"?channel="+url.QueryEscape(target.Channel), token, "", nil, &result); err != nil {
		return refused("Could not verify the registry listing. Check the publication with Scenario to Plugin.")
	}
	if result.PackageID != id || result.pluginPublication != target || result.Listed == nil {
		return refused("The registry report does not identify this package and destination.")
	}
	if !*result.Listed {
		return "needs_you", "The registry does not list this exact package. Check the stable tag before publishing again.", nil
	}
	return "listed", "The registry lists this plugin. Installation and use by an assistant are still unverified.", nil
}
