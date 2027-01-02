package shops

import (
	"context"
	"deployment-manager/deployments"
	"deployment-manager/profiles"
	"deployment-manager/shared"
	"errors"
	"github.com/gorilla/mux"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"net/http"
)

func validateAudience(q ramp.ShopRequest) error {
	switch q.Audience {
	case "", "everyone":
		if q.TrialArtifact != 0 {
			return errors.New("a trial cannot be selected for a public action")
		}
		return nil
	case "first_ten":
		if trialTarget(q) {
			if q.Action == "open" && q.Compatibility == "compatible" && q.TrialArtifact >= 0 {
				return nil
			}
			if q.Action == "halt" && q.TrialArtifact > 0 {
				return nil
			}
		}
	}
	return errors.New("check the audience, trial, data compatibility and website revision")
}

func trialTarget(q ramp.ShopRequest) bool {
	return q.Platform == "linux" && q.Channel == "stable" && q.Predecessor > 0 && (q.Shop == "website" || q.Shop == "linux")
}

func (h *Handler) trial(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	site, ok := h.Adapters[mux.Vars(r)["shop"]].(Website)
	if !ok || site.Config == nil || site.Profiles == nil {
		http.NotFound(w, r)
		return
	}
	id := r.URL.Query().Get("profile")
	profile, err := site.Profiles.Get(r.Context(), id)
	if err != nil || profile == nil || id == "" || profile.ID != id || profile.Scenario != r.URL.Query().Get("app") {
		shared.JSONError(w, "Select an app and its deployment profile.", 400)
		return
	}

	h.reportTrial(w, r, site, profile)
}

func (h *Handler) reportTrial(w http.ResponseWriter, r *http.Request, site Website, profile *profiles.Profile) {
	cfg, err := site.Config.Get(r.Context(), profile.ID)
	if err != nil {
		shared.JSONError(w, "Cannot check website settings.", 503)
		return
	}
	if cfg == nil || cfg.LPBSRemoteProfile == "" || cfg.LPBSAppKey == "" {
		shared.JSONOK(w, map[string]string{"state": "unconnected"})
		return
	}
	owner, ok := site.Client.(deployments.TrialOwner)
	if !ok {
		shared.JSONError(w, "This website cannot report trials.", 503)
		return
	}
	candidate := r.URL.Query().Get("candidate_version")
	if len(candidate) > 128 {
		shared.JSONError(w, "Choose a shorter release version.", 400)
		return
	}
	t, err := owner.WebsiteTrial(r.Context(), cfg.LPBSRemoteProfile, deployments.TrialChange{AppKey: cfg.LPBSAppKey, Platform: "linux", Variant: "default", Version: candidate})
	if err != nil {
		shared.JSONError(w, "Could not check the first ten. A public stable version is required.", 503)
		return
	}
	if err := h.Ledger.ConfirmTrial(r.Context(), profile.Scenario, profile.ID, t.Version, t.Revision, t.ArtifactID, t.State); err != nil {
		shared.JSONError(w, "Cannot record the website trial receipt.", 503)
		return
	}
	shared.JSONOK(w, t)
}

// Check before enqueueing. The website repeats the decision under the
// channel lock with the staged file's digest.
func (a Website) checkAudience(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig) error {
	if q.Platform != "linux" || q.Channel != "stable" {
		return nil
	}
	if q.Predecessor == 0 && q.Audience != "first_ten" {
		tracked, err := a.Ledger.HasTrial(ctx, q.App, q.Profile)
		if err != nil {
			return errors.New("Cannot check previous trials. Refresh Versions before trying again.")
		}
		if !tracked {
			return nil
		}
	}
	owner, ok := a.Client.(deployments.TrialOwner)
	if !ok {
		return errors.New("The website cannot check limited updates.")
	}
	t, err := owner.WebsiteTrial(ctx, cfg.LPBSRemoteProfile, deployments.TrialChange{AppKey: cfg.LPBSAppKey, Platform: q.Platform, Variant: "default", Version: q.Version})
	if err != nil || !t.AllowsAudience(q) {
		return errors.New("The website did not confirm this version for the selected group. Refresh Versions before trying again.")
	}
	return nil
}
