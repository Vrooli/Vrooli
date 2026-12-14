// Package preferences mounts the plain-REST notification-preferences surface:
// the per-recipient catalog read and the preference upsert the hub's own
// Settings UI drives. It deliberately mirrors the proto-free operator-config
// REST style (see internal/integrations.Handler) rather than Connect-RPC, so
// there are no proto changes and no generated-client dependency.
//
// Read-only catalog and preference views use the installation's configured
// recipient. In production, writes require a verified identity that resolves
// to the same recipient; this prevents a successful save from landing in a
// different preference account than the one the UI reads. The module mounts
// behind optional owner-context middleware, which does not itself reject reads.
package preferences

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	identity "notification-hub/internal/identity"
	"notification-hub/internal/module"
	"notification-hub/internal/permissionpolicy"
	"notification-hub/internal/preferences"

	"github.com/gorilla/mux"
)

type handler struct {
	store       *preferences.Storage
	verifier    identity.Verifier
	recipient   func(context.Context) string
	permissions interface {
		IsAllowed(context.Context, string, string, string) (bool, error)
	}
}

// Module wires the preferences REST surface with no identity verifier; useful
// for isolated handler tests that inject the legacy subject header.
func Module(store *preferences.Storage) module.Module {
	return ModuleWithVerifier(store, nil)
}

// ModuleWithVerifier wires the preferences REST surface with owner verification
// for writes. Read-only preference views have no configured recipient unless
// ModuleWithRecipientResolver is used.
func ModuleWithVerifier(store *preferences.Storage, verifier identity.Verifier) module.Module {
	return ModuleWithRecipientResolver(store, nil, verifier)
}

// ModuleWithRecipientResolver scopes reads to the installation's configured
// recipient and rejects writes by another verified subject. Without a
// configured recipient, writes use their verified subject as their own key.
func ModuleWithRecipientResolver(store *preferences.Storage, recipient func(context.Context) string, verifier identity.Verifier) module.Module {
	return ModuleWithPolicy(store, recipient, verifier, nil)
}

// ModuleWithPolicy applies the operator-managed permission catalog to
// notification delivery preference writes while preserving the owner and
// recipient identity checks above it.
func ModuleWithPolicy(store *preferences.Storage, recipient func(context.Context) string, verifier identity.Verifier, policy interface {
	IsAllowed(context.Context, string, string, string) (bool, error)
}) module.Module {
	h := &handler{store: store, verifier: verifier, recipient: recipient, permissions: policy}
	return module.Module{Name: "preferences", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/notifications/catalog", h.getCatalog).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/notifications/preferences", h.getPreferences).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/notifications/preferences", h.putPreference).Methods(http.MethodPut)
	}}
}

func (h *handler) subject(r *http.Request) (string, error) {
	return identity.Subject(r.Context(), r.Header, h.verifier)
}

func (h *handler) configuredRecipient(ctx context.Context) string {
	if h.recipient == nil {
		return ""
	}
	return strings.TrimSpace(h.recipient(ctx))
}

func (h *handler) authenticatedRecipient(w http.ResponseWriter, r *http.Request) (string, bool) {
	subject, err := h.subject(r)
	if err != nil {
		http.Error(w, "unauthenticated", http.StatusUnauthorized)
		return "", false
	}
	if recipient := h.configuredRecipient(r.Context()); recipient != "" && subject != recipient {
		http.Error(w, "verified identity is not the configured notification recipient", http.StatusForbidden)
		return "", false
	}
	return subject, true
}

func (h *handler) readableRecipient(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h.permissions == nil {
		return h.configuredRecipient(r.Context()), true
	}
	recipient, err := identity.ReadSubject(r.Context(), r.Header, h.verifier)
	if err != nil {
		http.Error(w, "unauthenticated", http.StatusUnauthorized)
		return "", false
	}
	if configured := h.configuredRecipient(r.Context()); configured == "" || recipient != configured {
		http.Error(w, "verified identity is not the configured notification recipient", http.StatusForbidden)
		return "", false
	}
	allowed, err := h.permissions.IsAllowed(r.Context(), permissionpolicy.OwnerActor, "notification_delivery_preferences", "read")
	if err != nil {
		w.Header().Set("Hub-Permission-Error-Reason", "policy_unavailable")
		http.Error(w, "Notification Hub permission policy is unavailable", http.StatusServiceUnavailable)
		return "", false
	}
	if !allowed {
		w.Header().Set("Hub-Permission-Error-Reason", "permission_disabled")
		w.Header().Set("Hub-Permission-Resource", "notification_delivery_preferences")
		w.Header().Set("Hub-Permission-Action", "read")
		http.Error(w, "notification preference reads are disabled by the active permission policy", http.StatusForbidden)
		return "", false
	}
	return recipient, true
}

// categoryView is one category under a source in the catalog response.
type categoryView struct {
	Category          string `json:"category"`
	DisplayName       string `json:"display_name"`
	Description       string `json:"description"`
	Declared          bool   `json:"declared"`
	DefaultEnabled    bool   `json:"default_enabled"`
	DefaultMinUrgency string `json:"default_min_urgency"`
}

// sourceView is one notification-producing scenario and its categories.
type sourceView struct {
	SourceScenario string         `json:"source_scenario"`
	DisplayName    string         `json:"display_name"`
	Icon           string         `json:"icon"`
	DeepLinkBase   string         `json:"deep_link_base"`
	Declared       bool           `json:"declared"`
	Categories     []categoryView `json:"categories"`
}

// preferencePayload is the JSON request and response form of one stored
// per-recipient preference. ScopeKey is empty for a global preference and set
// for a per-instance (e.g. per-session) override.
type preferencePayload struct {
	SourceScenario  string `json:"source_scenario"`
	Category        string `json:"category"`
	ScopeKey        string `json:"scope_key"`
	Enabled         bool   `json:"enabled"`
	MinUrgency      string `json:"min_urgency"`
	ChannelOverride string `json:"channel_override"`
}

type catalogResponse struct {
	Sources     []sourceView        `json:"sources"`
	Preferences []preferencePayload `json:"preferences"`
}

type preferencesResponse struct {
	Preferences []preferencePayload `json:"preferences"`
}

// sourceFilter parses the optional `source_scenario` query parameter that
// scopes the catalog and preference reads to one or more producing scenarios.
// It accepts repeated parameters and comma-separated values
// (?source_scenario=a&source_scenario=b or ?source_scenario=a,b). A nil result
// means "no filter": every source is returned, which is what the hub's own
// Settings page wants. A scenario's own settings page passes its slug so it
// shows only the categories it declared.
func sourceFilter(r *http.Request) map[string]struct{} {
	var out map[string]struct{}
	for _, raw := range r.URL.Query()["source_scenario"] {
		for _, part := range strings.Split(raw, ",") {
			if part = strings.TrimSpace(part); part != "" {
				if out == nil {
					out = map[string]struct{}{}
				}
				out[part] = struct{}{}
			}
		}
	}
	return out
}

func filterSources(sources []preferences.Source, filter map[string]struct{}) []preferences.Source {
	if filter == nil {
		return sources
	}
	out := make([]preferences.Source, 0, len(filter))
	for _, src := range sources {
		if _, ok := filter[src.SourceScenario]; ok {
			out = append(out, src)
		}
	}
	return out
}

func filterPreferences(prefs []preferences.Preference, filter map[string]struct{}) []preferences.Preference {
	if filter == nil {
		return prefs
	}
	out := make([]preferences.Preference, 0, len(prefs))
	for _, p := range prefs {
		if _, ok := filter[p.SourceScenario]; ok {
			out = append(out, p)
		}
	}
	return out
}

func (h *handler) getCatalog(w http.ResponseWriter, r *http.Request) {
	recipient, ok := h.readableRecipient(w, r)
	if !ok {
		return
	}
	filter := sourceFilter(r)
	sources, err := h.store.ListCatalog(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	prefs, err := h.store.ListPreferences(r.Context(), recipient)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, catalogResponse{
		Sources:     sourceViews(filterSources(sources, filter)),
		Preferences: preferenceViews(filterPreferences(prefs, filter)),
	})
}

func (h *handler) getPreferences(w http.ResponseWriter, r *http.Request) {
	recipient, ok := h.readableRecipient(w, r)
	if !ok {
		return
	}
	prefs, err := h.store.ListPreferences(r.Context(), recipient)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, preferencesResponse{Preferences: preferenceViews(filterPreferences(prefs, sourceFilter(r)))})
}

func (h *handler) putPreference(w http.ResponseWriter, r *http.Request) {
	subject, ok := h.authenticatedRecipient(w, r)
	if !ok {
		return
	}
	if h.permissions != nil {
		allowed, err := h.permissions.IsAllowed(r.Context(), permissionpolicy.OwnerActor, "notification_delivery_preferences", "manage")
		if err != nil {
			w.Header().Set("Hub-Permission-Error-Reason", "policy_unavailable")
			http.Error(w, "Notification Hub permission policy is unavailable; no preference was changed", http.StatusServiceUnavailable)
			return
		}
		if !allowed {
			w.Header().Set("Hub-Permission-Error-Reason", "permission_disabled")
			w.Header().Set("Hub-Permission-ID", "owner.manage_notifications")
			http.Error(w, "notification settings are disabled by the active permission policy", http.StatusForbidden)
			return
		}
	}
	var err error
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 64*1024+1))
	if err != nil {
		http.Error(w, "invalid preference body", http.StatusBadRequest)
		return
	}
	if len(rawBody) > 64*1024 {
		http.Error(w, "preference body is too large", http.StatusRequestEntityTooLarge)
		return
	}
	var body preferencePayload
	decoder := json.NewDecoder(bytes.NewReader(rawBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		http.Error(w, "invalid preference body", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "invalid preference body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.SourceScenario) == "" {
		http.Error(w, "source_scenario is required", http.StatusBadRequest)
		return
	}
	if len(body.SourceScenario) > 128 || len(body.Category) > 128 || len(body.ScopeKey) > 256 || len(body.MinUrgency) > 16 || len(body.ChannelOverride) > 128 {
		http.Error(w, "preference field is too long", http.StatusBadRequest)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := h.store.SetPreference(r.Context(), subject, body.SourceScenario, body.Category, body.Enabled, body.MinUrgency, body.ChannelOverride, body.ScopeKey, now); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, preferencePayload{
		SourceScenario:  strings.TrimSpace(body.SourceScenario),
		Category:        strings.TrimSpace(body.Category),
		ScopeKey:        strings.TrimSpace(body.ScopeKey),
		Enabled:         body.Enabled,
		MinUrgency:      strings.TrimSpace(body.MinUrgency),
		ChannelOverride: strings.TrimSpace(body.ChannelOverride),
	})
}

func sourceViews(sources []preferences.Source) []sourceView {
	out := make([]sourceView, 0, len(sources))
	for _, src := range sources {
		view := sourceView{
			SourceScenario: src.SourceScenario,
			DisplayName:    src.DisplayName,
			Icon:           src.Icon,
			DeepLinkBase:   src.DeepLinkBase,
			Declared:       src.Declared,
			Categories:     make([]categoryView, 0, len(src.Categories)),
		}
		for _, cat := range src.Categories {
			view.Categories = append(view.Categories, categoryView{
				Category:          cat.Category,
				DisplayName:       cat.DisplayName,
				Description:       cat.Description,
				Declared:          cat.Declared,
				DefaultEnabled:    cat.DefaultEnabled,
				DefaultMinUrgency: cat.DefaultMinUrgency,
			})
		}
		out = append(out, view)
	}
	return out
}

func preferenceViews(prefs []preferences.Preference) []preferencePayload {
	out := make([]preferencePayload, 0, len(prefs))
	for _, p := range prefs {
		out = append(out, preferencePayload{
			SourceScenario:  p.SourceScenario,
			Category:        p.Category,
			ScopeKey:        p.ScopeKey,
			Enabled:         p.Enabled,
			MinUrgency:      p.MinUrgency,
			ChannelOverride: p.ChannelOverride,
		})
	}
	return out
}

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}
