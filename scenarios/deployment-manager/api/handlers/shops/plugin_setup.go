package shops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"deployment-manager/internal/authz"
	"deployment-manager/profiles"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// A draft is private and can coexist with an older published version. Only
// the explicit qualification step can bind the stable shop to a new build.
type pluginDraft struct {
	ID             string    `json:"id"`
	Version        string    `json:"version"`
	Revision       string    `json:"source_revision"`
	Digest         string    `json:"digest"`
	CheckedAt      time.Time `json:"checked_at"`
	Conformant     bool      `json:"conformant"`
	Rehearsed      bool      `json:"rehearsed"`
	SourceVerified bool      `json:"source_verified"`
	Attested       bool      `json:"attested"`
	Reported       bool      `json:"reported"`
	Blocker        string    `json:"blocker,omitempty"`
}

type pluginPreparation struct {
	Scenario             string       `json:"scenario"`
	Version              string       `json:"version"`
	Tool                 string       `json:"tool,omitempty"`
	Eligible             bool         `json:"eligible"`
	ServiceClient        bool         `json:"service_client"`
	Blocker              string       `json:"blocker,omitempty"`
	Coordinate           string       `json:"coordinate,omitempty"`
	ProfileConfigured    bool         `json:"profile_configured"`
	ManagerConfigured    bool         `json:"manager_configured"`
	ProvenanceConfigured bool         `json:"provenance_configured"`
	SigningConfigured    bool         `json:"signing_configured"`
	ScannerConfigured    bool         `json:"scanner_configured"`
	Candidate            *pluginDraft `json:"candidate,omitempty"`
	ProfileVersion       int          `json:"profile_version"`
	Linked               bool         `json:"linked"`
}

type pluginOperation struct {
	Action     string `json:"action"`
	Revision   string `json:"source_revision,omitempty"`
	PackageID  string `json:"package_id,omitempty"`
	Digest     string `json:"digest,omitempty"`
	Coordinate string `json:"coordinate,omitempty"`
	Expected   int    `json:"expected_version,omitempty"`
}

var errPluginUnavailable = errors.New("plugin builder unavailable")

var pluginBlocker = regexp.MustCompile("^PLG-[A-Z0-9-]{1,64}$")

func (p pluginDraft) valid() bool {
	hash, prefixed := strings.CutPrefix(p.Digest, "sha256:")
	return pluginID.MatchString(p.ID) && (pluginRevision.MatchString(p.Revision) || p.Revision == "working-tree") &&
		prefixed && hexDigest.MatchString(hash) && p.Version != "" && len(p.Version) <= 128 && p.validChecks()
}

func (p pluginDraft) validChecks() bool {
	return !p.CheckedAt.IsZero() && (p.Blocker == "" || pluginBlocker.MatchString(p.Blocker)) &&
		(!p.Rehearsed || p.Conformant) && (!p.Attested || p.Rehearsed) && (!p.Reported || p.Attested && p.Blocker == "")
}

func (p pluginDraft) destination(coordinate string) destinationConfig {
	return destinationConfig{PackageID: p.ID, Version: p.Version, SourceRevision: p.Revision, SHA: strings.TrimPrefix(p.Digest, "sha256:"), Coordinate: coordinate}
}

func savedDraft(settings map[string]any) *pluginDraft {
	var draft pluginDraft
	b, err := json.Marshal(settings["plugin_draft"])
	if err == nil && json.Unmarshal(b, &draft) == nil && draft.valid() {
		return &draft
	}
	return nil
}

func (q pluginOperation) targets(p *pluginDraft) bool {
	return p != nil && p.ID == q.PackageID && p.Revision == q.Revision && p.Digest == q.Digest
}

func (q pluginOperation) newDraft() bool {
	return q.Digest == "" && q.PackageID == "" && q.Coordinate == "" && (q.Revision == "" || pluginRevision.MatchString(q.Revision))
}

func (q pluginOperation) matches(p *pluginDraft) bool {
	switch q.Action {
	case "compose":
		return q.newDraft()
	case "verify":
		return q.targets(p) && q.Coordinate == ""
	case "qualify":
		return q.targets(p) && p.Rehearsed && p.destination(q.Coordinate).validPlugin()
	}
	return false
}

func (h *Handler) pluginSetup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a, p, settings := h.pluginProfile(w, r)
	if p == nil {
		return
	}
	draft := savedDraft(settings)
	if r.Method == http.MethodGet && r.URL.Query().Has("download") {
		a.downloadPlugin(w, r, *p, draft)
		return
	}
	q, ok := h.pluginInput(w, r, p.Version, draft)
	if !ok {
		return
	}
	report, err := a.preparePlugin(r.Context(), authn.SignedInBearer(r.Header), *p, q)
	if err != nil {
		pluginPreparationError(w, err)
		return
	}
	report.ProfileVersion = p.Version
	if report.Candidate == nil {
		report.Candidate = draft
	} else {
		if err := a.savePlugin(r.Context(), p, settings, q, &report); err != nil {
			if errors.Is(err, profiles.ErrVersionConflict) {
				shared.JSONError(w, "Someone changed the profile. Refresh to see the current package.", 409)
				return
			}
			shared.JSONError(w, "Couldn’t save this package. Refresh the profile before retrying.", 503)
			return
		}
	}
	report.Linked = report.linkedTo(*p)
	shared.JSONOK(w, report)
}

func pluginPreparationError(w http.ResponseWriter, err error) {
	var transport net.Error
	if errors.Is(err, errPluginUnavailable) || errors.As(err, &transport) {
		shared.JSONError(w, "Scenario to Plugin is unavailable. Reconnect the builder and refresh to check the latest package.", http.StatusServiceUnavailable)
		return
	}
	shared.JSONError(w, "Couldn’t confirm the package with Scenario to Plugin. Check the connection and refresh before retrying.", 502)
}

func (r pluginPreparation) linkedTo(p profiles.Profile) bool {
	current, linked := configOf(p, "dir")
	return linked && r.Candidate != nil && r.Candidate.destination(r.Coordinate) == current
}

func (a Destination) preparePlugin(ctx context.Context, session string, p profiles.Profile, q pluginOperation) (pluginPreparation, error) {
	var result pluginPreparation
	api, err := a.ownerAPI(ctx, "scenario-to-plugin", session)
	if err != nil {
		return result, errors.Join(errPluginUnavailable, err)
	}
	var body []byte
	method := http.MethodGet
	if q.Action != "" {
		method = http.MethodPost
		q.Expected = 0
		body, err = json.Marshal(q)
		if err != nil {
			return result, err
		}
	}
	if err := api.request(ctx, method, "/api/v1/preparation/"+p.Scenario, url.Values{"profile": {p.ID}}, "application/json", body, &result); err != nil {
		return result, err
	}
	if !result.validFor(p.Scenario, q) {
		return result, errors.New("unrecognized plugin preparation")
	}
	return result, nil
}

func (r pluginPreparation) validFor(app string, q pluginOperation) bool {
	if r.Scenario != app || r.Blocker != "" && !pluginBlocker.MatchString(r.Blocker) {
		return false
	}
	if r.Coordinate != "" && !validPluginCoordinate(r.Coordinate) {
		return false
	}
	// A GET must never change the draft or cause a profile write.
	if q.Action == "" {
		return r.Candidate == nil
	}
	return r.matches(q)
}

func (r pluginPreparation) configured() bool {
	return r.ServiceClient && r.ProvenanceConfigured && r.ProfileConfigured && r.ManagerConfigured && r.SigningConfigured && r.ScannerConfigured
}

func (r pluginPreparation) matches(q pluginOperation) bool {
	c := r.Candidate
	if r.Blocker != "" {
		return c == nil
	}
	if !r.Eligible || c == nil || !c.valid() {
		return false
	}
	if q.Action == "qualify" {
		return q.targets(c) && q.Coordinate == r.Coordinate && (c.Blocker != "" || r.qualified())
	}
	return c.matchesLocal(q)
}

func (r pluginPreparation) qualified() bool {
	return r.Candidate != nil && r.Candidate.Reported && r.Candidate.SourceVerified && r.configured()
}

func (c pluginDraft) matchesLocal(q pluginOperation) bool {
	if c.Reported || c.Attested {
		return false
	}
	if q.Action == "compose" {
		return c.Revision == q.Revision || (q.Revision == "" && c.Revision == "working-tree")
	}
	return q.targets(&c)
}

func (a Destination) savePlugin(ctx context.Context, p *profiles.Profile, settings map[string]any, q pluginOperation, report *pluginPreparation) error {
	draft := report.Candidate
	settings["plugin_draft"] = draft
	updates := map[string]any{"settings": settings, "expected_version": p.Version}
	if q.Action == "qualify" && report.qualified() && draft.Blocker == "" && report.Blocker == "" {
		shops, ok := settings["shops"].(map[string]any)
		if !ok && settings["shops"] != nil {
			return errors.New("invalid shop settings")
		}
		if shops == nil {
			shops = map[string]any{}
		}
		shops["dir"] = draft.destination(report.Coordinate)
		settings["shops"] = shops
		updates["require_plugin"] = true
	}
	updated, err := a.Profiles.Update(ctx, p.ID, updates)
	if err != nil {
		return err
	}
	if updated == nil {
		return profiles.ErrVersionConflict
	}
	*p = *updated
	report.ProfileVersion = updated.Version
	return nil
}

func (h *Handler) pluginProfile(w http.ResponseWriter, r *http.Request) (Destination, *profiles.Profile, map[string]any) {
	a, ok := h.Adapters["dir"].(Destination)
	if !ok || a.Profiles == nil {
		shared.JSONError(w, "AI directories are disconnected.", 503)
		return Destination{}, nil, nil
	}
	app, id := r.URL.Query().Get("app"), r.URL.Query().Get("profile")
	if !resourceID.MatchString(app) || id == "" {
		shared.JSONError(w, "Choose the app and deployment profile.", 400)
		return Destination{}, nil, nil
	}
	p, err := a.Profiles.Get(r.Context(), id)
	if err != nil || p == nil || p.ID != id || p.Scenario != app {
		shared.JSONError(w, "Couldn’t find this app’s deployment profile.", 404)
		return Destination{}, nil, nil
	}
	settings, ok := pluginSettings(p.Settings)
	if !ok {
		shared.JSONError(w, "Check the saved profile settings.", 409)
		return Destination{}, nil, nil
	}
	return a, p, settings
}

func pluginSettings(raw any) (map[string]any, bool) {
	settings, ok := raw.(map[string]any)
	if settings == nil {
		settings = map[string]any{}
	}
	return settings, ok || raw == nil
}

func (h *Handler) pluginInput(w http.ResponseWriter, r *http.Request, version int, draft *pluginDraft) (pluginOperation, bool) {
	var q pluginOperation
	if r.Method == http.MethodPost {
		if reason := h.deniedAction(r.Context(), ramp.ShopRequest{Action: "pack"}); reason != "" {
			shared.JSONError(w, reason, 403)
			return q, false
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || !q.matches(draft) || q.Expected != version {
			shared.JSONError(w, "Refresh the profile and check the selected package and source revision.", 409)
			return q, false
		}
		if q.Action == "qualify" && authz.RequireReleaseDecision(r.Context()) != nil {
			shared.JSONError(w, "A verified operator must link this release.", 403)
			return q, false
		}
	}

	return q, true
}

// Only export the rehearsed draft for this profile. Check the full digest
// before returning any bytes, including when a packaging worker is stale.
func (a Destination) downloadPlugin(w http.ResponseWriter, r *http.Request, p profiles.Profile, draft *pluginDraft) {
	q := r.URL.Query()
	if draft == nil || !draft.Rehearsed || q.Get("download") != draft.ID || "sha256:"+q.Get("sha256") != draft.Digest {
		shared.JSONError(w, "Check the current package and digest before downloading.", 409)
		return
	}
	api, err := a.ownerAPI(r.Context(), "scenario-to-plugin", authn.SignedInBearer(r.Header))
	if err != nil {
		shared.JSONError(w, "Check the connection to Scenario to Plugin.", 503)
		return
	}
	params := url.Values{"profile": {p.ID}, "download": {draft.ID}, "sha256": {strings.TrimPrefix(draft.Digest, "sha256:")}}
	data, err := api.pluginBytes(r.Context(), p.Scenario, params, draft.Digest)
	if err != nil {
		shared.JSONError(w, "The private archive could not be verified. Recheck the package before downloading.", 502)
		return
	}
	name := "plugin-" + draft.ID + ".tar.gz"
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("X-Vrooli-Artifact-SHA256", strings.TrimPrefix(draft.Digest, "sha256:"))
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func (api destinationAPI) pluginBytes(ctx context.Context, app string, params url.Values, digest string) ([]byte, error) {
	res, err := api.send(ctx, http.MethodGet, "/api/v1/preparation/"+app, params, "", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength <= 0 || res.ContentLength > 128<<20 {
		return nil, errors.New("private archive unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, res.ContentLength+1))
	if err != nil || int64(len(data)) != res.ContentLength || fmt.Sprintf("sha256:%x", sha256.Sum256(data)) != digest {
		return nil, errors.New("private archive changed")
	}
	return data, nil
}
