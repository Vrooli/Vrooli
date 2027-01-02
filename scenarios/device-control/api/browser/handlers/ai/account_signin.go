package ai

import (
	"crypto/rand"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

func (a Account) canConnect(w http.ResponseWriter, r *http.Request) bool {
	configured, err := a.Session.Configured(r.Context())
	if err != nil || a.issuer() == "" {
		accountError(w, 503, "storage_unavailable")
		return false
	}
	if configured {
		accountError(w, 409, "already_connected")
		return false
	}
	return true
}

func cleanEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || len(s) > 320 {
		return ""
	}
	return s
}

func (a Account) postAuth(w http.ResponseWriter, r *http.Request, path string, in, out any) bool {
	code, reason, retry := accountCall(r.Context(), a.issuer(), "/api/v1/auth/"+path, http.MethodPost, "", in, out)
	if reason == "" {
		return true
	}
	if retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
	}
	accountError(w, code, reason)
	return false
}

func (a Account) signIn(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
	}
	if !accountInput(w, r, &input) {
		return
	}
	email := cleanEmail(input.Email)
	if email == "" {
		accountError(w, 400, "invalid_request")
		return
	}
	if !a.canConnect(w, r) {
		return
	}
	// LPBS binds the code to both the email and this random challenge and
	// enforces expiry, attempt limits and single use. The UI holds it in RAM.
	binding := rand.Text()
	var sent struct {
		Expires time.Time `json:"expires_at"`
	}
	if !a.postAuth(w, r, "magic-link", map[string]string{"email": email, "browser_binding": binding}, &sent) {
		return
	}
	if !sent.Expires.After(time.Now()) {
		accountError(w, 503, "unavailable")
		return
	}
	accountJSON(w, 200, map[string]any{"request_id": binding, "expires_at": sent.Expires})
}

var signInCode = regexp.MustCompile(`^[0-9]{6}$`)
var signInBinding = regexp.MustCompile(`^[A-Z2-7]{26,128}$`)

func (a Account) confirm(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email   string `json:"email"`
		Code    string `json:"code"`
		Request string `json:"request_id"`
	}
	if !accountInput(w, r, &input) {
		return
	}
	email := cleanEmail(input.Email)
	if email == "" || !signInCode.MatchString(input.Code) || !signInBinding.MatchString(input.Request) {
		accountError(w, 400, "invalid_request")
		return
	}
	if !a.canConnect(w, r) {
		return
	}
	var result struct {
		Same    bool   `json:"same_browser"`
		Refresh string `json:"refresh_token"`
		User    struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	if !a.postAuth(w, r, "verify-code", map[string]string{"email": email, "code": input.Code, "browser_binding": input.Request}, &result) {
		return
	}
	if !result.Same || result.Refresh == "" || cleanEmail(result.User.Email) != email {
		accountError(w, 401, "token_invalid")
		return
	}
	if err := a.Session.Connect(r.Context(), result.Refresh); err != nil {
		if errors.Is(err, monetization.ErrSessionConfigured) {
			accountError(w, 409, "already_connected")
		} else {
			accountError(w, 503, "storage_unavailable")
		}
		return
	}
	accountJSON(w, 200, map[string]bool{"configured": true})
}
