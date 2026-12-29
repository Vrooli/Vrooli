package settings

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/packages/monetization-go/accountview"
)

var client = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func readHealth(ctx context.Context, address string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errors.New("owner unavailable")
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

func (s service) accounts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	view, err := s.accountSession(ctx)
	if err != nil {
		failure(w, 503, "Account information unavailable. Check your customer sign-in in Vrooli Onboarding.")
		return
	}
	id := r.URL.Query().Get("business_account_id")
	var result any
	switch {
	case strings.HasSuffix(r.URL.Path, "/accounts"):
		result = map[string]any{"accounts": view.Accounts()}
	case strings.HasSuffix(r.URL.Path, "/entitlement"):
		result, err = view.ComputeAllowance(ctx, id)
	default:
		result, err = view.Usage(ctx, id)
	}
	switch err {
	case nil:
		_ = json.NewEncoder(w).Encode(result)
	case accountview.ErrUnlinked:
		failure(w, 403, "Select a linked account.")
	case accountview.ErrIdentity:
		failure(w, 503, "Could not verify the signed-in customer.")
	case accountview.ErrGrant:
		failure(w, 403, "No verified compute allowance for this account.")
	default:
		failure(w, 502, "Usage could not be verified for this account.")
	}
}

func integration(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	switch id {
	case "device-control", "secrets-manager", "ai-gateway", "web-search", "content-desk", "compute-manager", "vrooli-onboarding", "system-monitor", "vrooli-bridge", "document-manager":
	default:
		failure(w, 400, "Unknown integration.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	base, err := discovery.ResolveScenarioURLDefault(ctx, id)
	var info struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if err == nil {
		err = readHealth(ctx, strings.TrimRight(base, "/")+"/health", &info)
	}
	address, _ := discovery.ResolveExternalURL(ctx, id, discovery.ExternalHost(r))
	if u, e := url.Parse(address); e != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		address = ""
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "url": address, "version": info.Version, "online": err == nil && (info.Status == "healthy" || info.Status == "ok"), "status": info.Status})
}
