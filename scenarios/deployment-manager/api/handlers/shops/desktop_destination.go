package shops

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/internal/authz"
	"deployment-manager/releases"
	"deployment-manager/shared"
)

// Preparing a destination reads LPBS and records an immutable identity locally.
// A first release uses the same check as an update. Empty local history alone
// cannot establish a channel revision of zero.
func (h *Handler) desktopDestination(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if authz.RequireRead(ctx) != nil || authz.RequireWrite(ctx) != nil {
		shared.JSONError(w, "You need deployment permission to prepare this website.", http.StatusForbidden)
		return
	}
	var q struct {
		App     string `json:"app"`
		Profile string `json:"profile"`
		Version int    `json:"profile_version"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&q) != nil || decoder.Decode(&struct{}{}) != io.EOF || q.App == "" || q.Profile == "" || q.Version <= 0 {
		shared.JSONError(w, "Choose the current app and profile version.", 400)
		return
	}
	site, ok := h.Adapters["website"].(Website)
	if !ok || site.Profiles == nil || site.Config == nil || site.Client == nil || site.Releases == nil {
		shared.JSONError(w, "Website release services are unavailable. Try again.", 503)
		return
	}
	p, err := site.Profiles.Get(ctx, q.Profile)
	if err != nil || p == nil || p.ID != q.Profile || p.Scenario != q.App || p.Version != q.Version {
		shared.JSONError(w, "The profile changed. Refresh before preparing a release.", 409)
		return
	}
	capability, err := site.desktopCandidate(ctx, p)
	if err != nil {
		shared.JSONError(w, "Check the desktop target on the current profile.", 409)
		return
	}
	if capability.Blocker != "" {
		shared.JSONError(w, capability.Blocker, 409)
		return
	}
	cfg, err := site.Config.Get(ctx, q.Profile)
	if err != nil || cfg == nil || cfg.ProfileID != q.Profile || cfg.LPBSAppKey == "" || cfg.LPBSRemoteProfile == "" || cfg.LPBSDomain == "" {
		shared.JSONError(w, "Check the website saved on this profile.", 409)
		return
	}
	channel := cfg.DefaultChannel
	if channel == "" {
		channel = "stable"
	}
	head, err := site.Client.GetChannelHead(ctx, &deployments.Promotion{AppKey: cfg.LPBSAppKey, RemoteProfile: cfg.LPBSRemoteProfile, Channel: channel})
	if err != nil || head == nil || head.Revision < 0 || head.AppKey != "" && head.AppKey != cfg.LPBSAppKey {
		shared.JSONError(w, "Couldn’t confirm the website revision. Check the remote profile and site connection.", 502)
		return
	}
	revision := releases.DestinationRevision{
		Kind: "lpbs", DestinationID: cfg.LPBSRemoteProfile, Channel: channel,
		ExpectedChannelRevision: strconv.FormatInt(head.Revision, 10),
		ConfigurationDigest:     cfg.ConfigurationDigest(),
	}
	record, err := site.Releases.RegisterDestinationRevision(ctx, revision)
	if err != nil || record == nil || record.ID == "" || record.Revision != revision {
		shared.JSONError(w, "Couldn’t save this website revision. Check the profile and try again.", 503)
		return
	}
	shared.JSONOK(w, map[string]any{
		"app": p.Scenario, "profile": p.ID, "profile_version": p.Version,
		"domain": cfg.LPBSDomain, "app_key": cfg.LPBSAppKey, "update_url": cfg.UpdateURL,
		"destination": record,
	})
}
