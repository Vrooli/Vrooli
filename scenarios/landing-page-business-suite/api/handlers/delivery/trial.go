package delivery

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	internal "landing-page-business-suite-api/internal/delivery"
)

type TrialStore interface {
	Trial(context.Context, string, internal.TrialRequest, *internal.TrialVisit) (internal.TrialSummary, *internal.TrialOffer, error)
}

func TrialAdmin(deps UpdateDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		req := internal.TrialRequest{App: q.Get("app_key"), Platform: q.Get("platform"), Variant: q.Get("variant_key")}
		if r.Method == http.MethodGet && q.Has("candidate_version") {
			version := q.Get("candidate_version")
			req.CandidateVersion = &version
		}
		if r.Method == http.MethodPost {
			if !deps.DecodeJSON(w, r, &req) {
				return
			}
			if req.Action == "" {
				deps.WriteError(w, 400, "action required", "validation")
				return
			}
		}
		result, _, err := deps.Trials.Trial(r.Context(), deps.BundleKey(), req, nil)
		if err != nil {
			switch {
			case errors.Is(err, internal.ErrTrialConflict), errors.Is(err, internal.ErrChannelRevisionConflict):
				deps.WriteError(w, 409, "Trial or release changed. Check the current version.", "conflict")
			case errors.Is(err, internal.ErrTrialInvalid):
				deps.WriteError(w, 400, internal.ErrTrialInvalid.Error(), "validation")
			default:
				deps.WriteError(w, 503, "Trial state unavailable.", "server_error")
			}
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		deps.WriteData(w, result)
	}
}

func TrialSignal(deps UpdateDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		app, _ := deps.appKey(r)
		channel, _ := deps.PathParam(r, "channel")
		var body struct {
			Event string `json:"event"`
			ID    int64  `json:"artifact_id"`
		}
		if !deps.DecodeJSON(w, r, &body) {
			return
		}
		if channel != "stable" || body.ID <= 0 || (body.Event != "applying" && body.Event != "opened" && body.Event != "failed") {
			deps.WriteError(w, 400, "invalid trial outcome", "validation")
			return
		}
		_, offer, err := deps.Trials.Trial(r.Context(), deps.BundleKey(), internal.TrialRequest{App: app, Platform: "linux"}, &internal.TrialVisit{Event: body.Event, ArtifactID: body.ID, Token: r.Header.Get("X-Vrooli-Trial")})
		if err != nil || offer == nil {
			deps.WriteError(w, 409, "trial unavailable", "conflict")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func trialArtifact(r *http.Request, deps UpdateDependencies, resolver UpdateArtifactResolver, app string, v internal.TrialVisit) (*internal.Artifact, *internal.TrialOffer, error) {
	if deps.Trials == nil {
		return nil, nil, nil
	}
	v.Token = r.Header.Get("X-Vrooli-Trial")
	if v.Token == "" {
		return nil, nil, nil
	}
	v.Version = r.Header.Get("X-Vrooli-Version")
	_, offer, err := deps.Trials.Trial(r.Context(), deps.BundleKey(), internal.TrialRequest{App: app, Platform: "linux"}, &v)
	if err != nil || offer == nil {
		return nil, nil, err
	}
	a, err := resolver.GetArtifact(r.Context(), deps.BundleKey(), offer.ID)
	if err != nil || a == nil || a.ID != offer.ID || a.AppKey != app || a.Platform != "linux" || a.SHA512 != offer.SHA512 || a.ReleaseVersion != offer.Version || a.OriginalFilename != offer.Filename {
		return nil, nil, internal.ErrTrialConflict
	}
	return a, offer, nil
}

func downloadTarget(r *http.Request, deps UpdateDependencies, assets UpdateAssetLookup, resolver UpdateArtifactResolver, app, channel, variant, file string) (*internal.Artifact, *internal.Asset, error) {
	bundle := deps.BundleKey()
	if channel == "stable" && strings.HasPrefix(file, "trial-") {
		key, name, ok := strings.Cut(strings.TrimPrefix(file, "trial-"), "-")
		if id, err := strconv.ParseInt(key, 10, 64); ok && err == nil && id > 0 {
			artifact, offer, err := trialArtifact(r, deps, resolver, app, internal.TrialVisit{Event: "download", ArtifactID: id, Filename: name})
			if err != nil || offer == nil {
				return nil, nil, internal.ErrTrialConflict
			}
			asset, err := assets.GetAssetByVariant(bundle, app, "linux", variant)
			if err != nil || asset == nil {
				return nil, nil, internal.ErrTrialConflict
			}
			gated := *asset
			gated.RequiresEntitlement = gated.RequiresEntitlement || offer.Paid
			return artifact, &gated, nil
		}
	}
	artifact, err := resolver.GetCurrentArtifactByFilename(r.Context(), bundle, app, variant, file)
	if err != nil || artifact == nil {
		return nil, nil, internal.ErrAssetNotFound
	}
	asset, err := assets.GetAssetByVariant(bundle, app, artifact.Platform, variant)
	if err != nil || asset == nil || asset.ArtifactID == nil || *asset.ArtifactID != artifact.ID {
		return nil, nil, internal.ErrAssetNotFound
	}
	return artifact, asset, nil
}
