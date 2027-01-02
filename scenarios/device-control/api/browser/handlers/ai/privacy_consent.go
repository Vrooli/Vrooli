package ai

import (
	"context"
	"net/http"
	"regexp"
	"time"

	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

type permission struct {
	ID      string     `json:"id"`
	Source  string     `json:"source"`
	Expires time.Time  `json:"expires_at"`
	Revoked *time.Time `json:"revoked_at,omitempty"`
}

var grantID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func (p permission) active(now time.Time) bool {
	return grantID.MatchString(p.ID) && (p.Source == "own-key" || p.Source == "vrooli-credits") && p.Expires.After(now) && p.Revoked == nil
}

func (a Account) consent(ctx context.Context, method, path string, in, out any) int {
	token := monetization.AccessTokenFromContext(ctx)
	if token == "" || monetization.UserIdentityFromContext(ctx) == "" {
		return 403
	}
	base, err := a.gateway(ctx)
	if err != nil {
		return 503
	}
	status, _, _ := accountCall(ctx, base, consentPath+path, method, token, in, out)
	return status
}

func (a Account) list(ctx context.Context) ([]permission, bool) {
	var data struct {
		Grants []permission `json:"grants"`
	}
	if a.consent(ctx, http.MethodGet, "", nil, &data) != 200 {
		return nil, false
	}
	now := time.Now()
	grants := make([]permission, 0, len(data.Grants))
	for _, p := range data.Grants {
		if p.active(now) {
			grants = append(grants, p)
		}
	}
	return grants, true
}

func (a Account) grant(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Source string `json:"source"`
		Days   int    `json:"lifetime_days"`
		Payer  string `json:"expected_payer,omitempty"`
		Issuer string `json:"expected_issuer,omitempty"`
	}
	if !accountInput(w, r, &input) {
		return
	}
	if input.Days != 1 || (input.Source != "own-key" && input.Source != "vrooli-credits") {
		accountError(w, 400, "invalid_request")
		return
	}
	if !a.matchesPayer(r.Context(), analysisRequest{Payer: input.Payer, Issuer: input.Issuer, Source: input.Source}) {
		accountError(w, 403, "payer_changed")
		return
	}
	if (input.Source == "own-key" && !a.ownKey(r.Context())) || (input.Source == "vrooli-credits" && !CanUseBrowserCredits(r.Context())) {
		accountError(w, 403, "access_denied")
		return
	}
	var result struct {
		Grant   permission `json:"grant"`
		Receipt string     `json:"receipt"`
	}
	// Payer and issuer belong to this owner check. The Gateway receives
	// only its declared source and lifetime consent contract.
	status := a.consent(r.Context(), http.MethodPost, "", map[string]any{"source": input.Source, "lifetime_days": input.Days}, &result)
	if status == 401 || status == 403 {
		accountError(w, status, "access_denied")
		return
	}
	now := time.Now()
	if status != 201 || result.Receipt == "" || len(result.Receipt) > 4096 || !result.Grant.active(now) || result.Grant.Source != input.Source || result.Grant.Expires.After(now.Add(24*time.Hour+time.Minute)) {
		accountError(w, 503, "unavailable")
		return
	}
	accountJSON(w, 201, result)
}

func (a Account) revoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !grantID.MatchString(id) {
		accountError(w, 400, "invalid_request")
		return
	}
	status := a.consent(r.Context(), http.MethodDelete, "/"+id, nil, nil)
	if status == 401 || status == 403 {
		accountError(w, status, "access_denied")
		return
	}
	if status != 200 && status != 204 {
		accountError(w, 503, "unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
