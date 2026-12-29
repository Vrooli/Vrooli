package shops

import (
	"context"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func directDesktop(shop, platform string) bool {
	return (platform == "linux" && (shop == "linux" || shop == "website")) || (platform == "windows" && shop == "website")
}

func (a Website) pack(ctx context.Context, q ramp.ShopRequest) (string, string, string, error) {
	if a.Profiles == nil || q.Profile == "" {
		return "refused", "Choose a profile for this app.", "", nil
	}
	profile, err := a.Profiles.Get(ctx, q.Profile)
	if err != nil || profile == nil || profile.ID != q.Profile || profile.Scenario != q.App {
		return "refused", "Choose a profile for this app.", "", nil
	}
	capability, err := a.desktopCandidate(ctx, profile)
	if err != nil || (capability.Platform != "" && q.Platform != capability.Platform) {
		return "refused", "The profile target changed. Check the selected desktop installer.", "", nil
	}
	client, err := deployments.NewDesktopPackagerClient(func(string, map[string]any) {})
	if err != nil {
		return "refused", "Check the connection to the desktop builder.", "", nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	if directDesktop(q.Shop, q.Platform) && q.Channel == "stable" {
		previous, err := a.Ledger.LatestPrivateBuild(ctx, q.App, q.Profile, q.Platform, q.Key)
		if err != nil {
			return "refused", "Check the previous build before starting another.", "", nil
		}
		if previous != nil {
			b, err := client.InspectInstaller(ctx, q.App, previous.Key, previous.OperationID, previous.At)
			if err != nil || !b.MatchesDesktop(q.Platform) {
				return "refused", "Check the previous build before starting another.", "", nil
			}
			if b.State == "running" || b.State == "queued" {
				return "refused", "A private build is already in progress.", "", nil
			}
			if b.State == "starting" {
				return "refused", "Waiting for the builder to confirm the previous request.", "", nil
			}
		}
	}
	id, err := client.Pack(ctx, q.App, q.Platform, q.Key)
	if err != nil || id == "" {
		return "not_sure", "The builder didn’t confirm this request. Check its history before starting again.", "", nil
	}
	return "working", "The private build is queued.", id, nil
}

func (h *Handler) installer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	site, ok := h.Adapters[mux.Vars(r)["shop"]].(Website)
	if !ok || site.Profiles == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	app, profileID := q.Get("app"), q.Get("profile")
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	p, err := site.Profiles.Get(ctx, profileID)
	if err != nil || p == nil || p.ID != profileID || p.Scenario != app || profileID == "" {
		shared.JSONError(w, "Choose a profile for this app.", 400)
		return
	}
	platform := q.Get("platform")
	if platform == "" {
		platform = "linux"
	}
	capability, err := site.desktopCandidate(ctx, p)
	if err != nil || !directDesktop(mux.Vars(r)["shop"], platform) || (capability.Platform != "" && platform != capability.Platform) {
		shared.JSONError(w, "Choose the desktop installer for this profile.", 409)
		return
	}
	receipt, err := h.Ledger.LatestPrivateBuild(ctx, app, profileID, platform, "")
	if err != nil {
		shared.JSONError(w, "Couldn’t read build history. Try again.", 503)
		return
	}
	download := q.Has("download")
	if download && (receipt == nil || q.Get("download") == "" || q.Get("sha256") == "") {
		shared.JSONError(w, "A newer build may be available. Refresh before downloading.", 409)
		return
	}
	if receipt == nil {
		shared.JSONOK(w, deployments.PrivateInstaller{State: "none"})
		return
	}
	client, err := deployments.NewDesktopPackagerClient(func(string, map[string]any) {})
	if err != nil {
		shared.JSONError(w, "Check the connection to the desktop builder.", 503)
		return
	}
	b, err := client.InspectInstaller(ctx, app, receipt.Key, receipt.OperationID, receipt.At)
	if err != nil {
		shared.JSONError(w, "Can’t confirm this build yet. Check again before starting another.", 503)
		return
	}
	if !b.MatchesDesktop(platform) || download && b.ID != q.Get("download") {
		shared.JSONError(w, "A newer build may be available. Refresh before downloading.", 409)
		return
	}
	if b.State == "completed" {
		fileCtx := ctx
		if download {
			fileCtx = r.Context()
		}
		resp, err := client.InstallerFile(r.WithContext(fileCtx), site.Auth, &b, download)
		if err != nil {
			shared.JSONError(w, "The build finished, but the file could not be verified. Check again.", 503)
			return
		}
		if resp != nil {
			defer resp.Body.Close()
			if download && q.Get("sha256") == b.SHA256 {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": b.File}))
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Content-Length", strconv.FormatInt(b.Bytes, 10))
				w.Header().Set("X-Vrooli-Artifact-SHA256", b.SHA256)
				_, _ = io.Copy(w, resp.Body)
				return
			}
		}
	}
	if download {
		shared.JSONError(w, "The requested installer is unavailable or has changed. Check the build again.", 409)
		return
	}
	shared.JSONOK(w, b)
}
