package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

const (
	studioAccount = "/api/v1/studio/account"
	consentPath   = "/api/v1/ai/privacy-consent"
)

// Account exposes only the local operator's subscription and consent controls.
// The shared resolver holds the access token. The credential authority rotates
// the durable refresh credential. Neither token belongs in a browser response.
type Account struct {
	Session *monetization.SessionModule
	gateway func(context.Context) (string, error)
}

func (a Account) Mount(mux *http.ServeMux, owner, authenticated func(http.Handler) http.Handler) {
	if a.gateway == nil {
		a.gateway = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "ai-gateway")
		}
	}
	bind := func(pattern string, h http.Handler) {
		mux.Handle(pattern, owner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			// This surface describes the linked device. A caller-supplied
			// identity must never replace it, including at disconnect.
			if len(r.Header.Values("Authorization")) != 0 {
				accountError(w, 403, "access_denied")
				return
			}
			h.ServeHTTP(w, r)
		})))
	}
	bind("GET "+studioAccount, authenticated(http.HandlerFunc(a.status)))
	bind("POST "+studioAccount+"/sign-in", http.HandlerFunc(a.signIn))
	bind("POST "+studioAccount+"/confirm", http.HandlerFunc(a.confirm))
	bind("DELETE /api/v1/auth/subscription/session", http.HandlerFunc(a.disconnect))
	bind("POST "+consentPath, authenticated(http.HandlerFunc(a.grant)))
	bind("DELETE "+consentPath+"/{id}", authenticated(http.HandlerFunc(a.revoke)))
}

type accountView struct {
	Status       string       `json:"status"`
	Identity     string       `json:"identity,omitempty"`
	Plan         string       `json:"plan,omitempty"`
	Credits      *int64       `json:"credits_remaining,omitempty"`
	Configured   bool         `json:"session_configured"`
	SignIn       bool         `json:"sign_in_available"`
	CreditAccess bool         `json:"credit_access"`
	OwnKey       bool         `json:"own_key_configured"`
	Consent      bool         `json:"consent_available"`
	Grants       []permission `json:"grants"`
}

func (a Account) issuer() string {
	if a.Session == nil || a.Session.Resolver == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(a.Session.Resolver.LPBSBaseURL), "/")
}

func (a Account) ownKey(ctx context.Context) bool {
	if a.Session == nil || a.Session.Client == nil {
		return false
	}
	status, err := a.Session.Client.Status(ctx, "vrooli/openrouter", "api-key")
	return err == nil && status.Configured
}

func (a Account) status(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	configured, err := a.Session.Configured(ctx)
	out := accountView{Status: "unavailable", Configured: configured, OwnKey: a.ownKey(ctx), Grants: []permission{}}
	switch {
	case err != nil:
	case !configured:
		out.Status = "signed_out"
		out.SignIn = credentialclient.ValidateSubscriptionAuthority(a.issuer()) == nil
	case monetization.AccessTokenFromContext(ctx) != "" && monetization.UserIdentityFromContext(ctx) != "":
		out.Status = "connected"
		out.Identity = monetization.UserIdentityFromContext(ctx)
		if snapshot := monetization.SnapshotFromContext(ctx); snapshot != nil && snapshot.UserIdentity == out.Identity {
			out.Plan = snapshot.Tier
			out.CreditAccess = CanUseBrowserCredits(ctx)
			if snapshot.HasCreditBalance {
				out.Credits = &snapshot.Credits
			}
		}
		if grants, ok := a.list(ctx); ok {
			out.Consent = true
			out.Grants = grants
		}
	}
	accountJSON(w, 200, out)
}

func (a Account) disconnect(w http.ResponseWriter, r *http.Request) {
	if err := a.Session.Remove(r.Context()); err != nil {
		accountError(w, 503, "storage_unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Only typed request fields and explicit authorization travel to the owner.
// Never relay response headers, provider error messages or unrelated cookies.
func accountCall(ctx context.Context, base, path, method, token string, input, output any) (int, string, int) {
	if credentialclient.ValidateSubscriptionAuthority(base) != nil {
		return 503, "unavailable", 0
	}
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return 400, "invalid_request", 0
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, body)
	if err != nil {
		return 503, "unavailable", 0
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return 503, "unavailable", 0
	}
	defer res.Body.Close()
	const maxBody = 128 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(data) > maxBody {
		return 503, "unavailable", 0
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if output != nil && json.Unmarshal(data, output) != nil {
			return 503, "unavailable", 0
		}
		return res.StatusCode, "", 0
	}
	var detail struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(data, &detail)
	switch res.StatusCode {
	case 400:
		return 400, "invalid_request", 0
	case 401:
		switch detail.Reason {
		case "token_invalid", "token_used", "token_expired", "code_invalid":
			return 401, detail.Reason, 0
		}
		return 401, "access_denied", 0
	case 403:
		return 403, "access_denied", 0
	case 429:
		seconds, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return 429, "rate_limited", min(max(seconds, 1), 86400)
	case 503:
		if detail.Reason == "delivery_unavailable" {
			return 503, detail.Reason, 0
		}
	}
	return 503, "unavailable", 0
}

func accountInput(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		accountError(w, 400, "invalid_request")
		return false
	}
	return true
}

func accountJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func accountError(w http.ResponseWriter, status int, reason string) {
	accountJSON(w, status, map[string]string{"reason": reason, "error": http.StatusText(status)})
}
