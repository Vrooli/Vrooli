package settings

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const source = "channel-manager"

var categories = []string{"review", "publishing", "account", "replies", "credits"}

type preference struct {
	Source   string `json:"source_scenario"`
	Category string `json:"category"`
	Enabled  *bool  `json:"enabled"`
	Minimum  string `json:"min_urgency"`
	Scope    string `json:"scope_key"`
	Channel  string `json:"channel_override"`
}

// Recipient credentials may only travel to the local Notification Hub
// origin returned by discovery. A remote UI link is never an API authority.
func hubOrigin(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.User != nil || strings.ContainsAny(base, "?#") || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return loopbackEndpoint(u)
}

func loopbackEndpoint(u *url.URL) bool {
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return false
	}
	addr, err := netip.ParseAddr(u.Hostname())
	return u.Hostname() == "localhost" || err == nil && addr.IsLoopback() && addr.Zone() == ""
}

func (p preference) validChange() bool {
	return p.Enabled != nil && p.Scope == "" && (p.Source == "" || p.Source == source) && slices.Contains(categories, p.Category) && slices.Contains([]string{"low", "normal", "high", "critical"}, p.Minimum)
}

func hubOffline(w http.ResponseWriter) {
	fail(w, 503, "Notification Hub could not verify these preferences.")
}

func (h *handler) alerts(w http.ResponseWriter, r *http.Request) {
	method, path := http.MethodGet, "/api/v1/notifications/preferences"
	var body io.Reader
	var p preference
	if r.Method == "PUT" {
		if !read(http.MaxBytesReader(w, r.Body, 4096), &p) || !p.validChange() {
			fail(w, 400, "Choose a Channel Manager category and urgency.")
			return
		}
		method = http.MethodPut
		p.Source = source
		raw, _ := json.Marshal(p)
		body = bytes.NewReader(raw)
	} else {
		path += "?source_scenario=" + source
	}
	base, err := h.resolve(r.Context(), "notification-hub")
	if err != nil || !hubOrigin(base) {
		hubOffline(w)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), method, strings.TrimSuffix(base, "/")+path, body)
	if err != nil {
		hubOffline(w)
		return
	}
	forwardRecipient(req, r)
	resp, err := h.client.Do(req)
	if err != nil {
		hubOffline(w)
		return
	}
	defer resp.Body.Close()
	sendHubPreferences(w, resp, r.Method, p)
}

func forwardRecipient(req, r *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	for _, key := range []string{"Authorization", "X-Vrooli-Device-Id", "Cf-Access-Jwt-Assertion"} {
		if value := r.Header.Get(key); value != "" {
			req.Header.Set(key, value)
		}
	}
	// Only the Hub’s own same-host session cookie belongs to this request.
	if cookie, err := r.Cookie("notification_hub_owner_token"); err == nil {
		req.AddCookie(cookie)
	}
}

func sendHubPreferences(w http.ResponseWriter, resp *http.Response, method string, p preference) {
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		fail(w, resp.StatusCode, "Open Notification Hub as the verified recipient.")
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		hubOffline(w)
		return
	}
	if method == "PUT" {
		send(w, p)
		return
	}
	var result struct {
		Preferences []preference `json:"preferences"`
	}
	if !read(resp.Body, &result) || result.Preferences == nil {
		hubOffline(w)
		return
	}
	result.Preferences = slices.DeleteFunc(result.Preferences, unrelatedPreference)
	send(w, result)
}

func unrelatedPreference(p preference) bool {
	return p.Source != source || p.Scope != "" || p.Enabled == nil || (p.Category != "" && !slices.Contains(categories, p.Category))
}
