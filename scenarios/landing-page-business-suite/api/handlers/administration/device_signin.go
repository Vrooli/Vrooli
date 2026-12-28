package administration

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	admin "landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/nativegrants"
)

var (
	deviceStarts = admin.ThrottleRule{Limit: 20, Window: time.Hour}
	// deviceCodeTries bounds guessing at other people's codes. Reviewing and
	// answering one code uses two.
	deviceCodeTries = admin.ThrottleRule{Limit: 12, Window: 15 * time.Minute}
)

type deviceStore interface {
	BeginDevice(context.Context, string, string, string) (nativegrants.DeviceStart, error)
	PollDevice(context.Context, string) (nativegrants.HostedSession, error)
	ReviewDevice(context.Context, string) (nativegrants.DeviceRequest, error)
	DecideDevice(context.Context, string, string, string, bool) error
}

// readDeviceRequest accepts one small JSON object and nothing else.
func readDeviceRequest(w http.ResponseWriter, r *http.Request, into any) bool {
	w.Header().Set("Cache-Control", "no-store")
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	return r.Method == http.MethodPost && media == "application/json" && dec.Decode(into) == nil && dec.Decode(new(any)) == io.EOF
}

// deviceError answers in the words of RFC 8628 section 3.5.
func deviceError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

// countryHeader is set by the edge in front of the site, when it knows.
func countryHeader(r *http.Request) string {
	country := strings.ToUpper(strings.TrimSpace(r.Header.Get("CF-IPCountry")))
	if len(country) != 2 || country == "XX" || strings.Trim(country, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
		return ""
	}
	return country
}

// StartDeviceSignIn gives a computer its two codes. The page where the person
// types the short one carries nothing in its address.
func StartDeviceSignIn(deps UserAuthDependencies, store deviceStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Computer string `json:"computer"`
		}
		if !readDeviceRequest(w, r, &input) {
			deviceError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		if !allowThrottle(r.Context(), deps, admin.ThrottleBucket("device-start-ip", deps.ClientIP(r)), deviceStarts) {
			deviceError(w, http.StatusTooManyRequests, "slow_down")
			return
		}
		start, err := store.BeginDevice(r.Context(), input.Computer, deps.ClientIP(r), countryHeader(r))
		if err != nil {
			deviceError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
			return
		}
		writeJSON(w, map[string]any{
			"device_code": start.Secret, "user_code": start.Code,
			"expires_in": int(nativegrants.DeviceLifetime.Seconds()), "interval": int(nativegrants.DeviceInterval.Seconds()),
		}, deps, "device_start_encode_failed")
	}
}

// PollDeviceSignIn hands the approved computer its refresh token, once.
func PollDeviceSignIn(deps UserAuthDependencies, store deviceStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Secret string `json:"device_code"`
		}
		if !readDeviceRequest(w, r, &input) {
			deviceError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		session, err := store.PollDevice(r.Context(), input.Secret)
		switch {
		case errors.Is(err, nativegrants.ErrPending):
			deviceError(w, http.StatusBadRequest, "authorization_pending")
		case errors.Is(err, nativegrants.ErrPollTooSoon):
			deviceError(w, http.StatusBadRequest, "slow_down")
		case errors.Is(err, nativegrants.ErrDenied):
			deviceError(w, http.StatusBadRequest, "access_denied")
		case errors.Is(err, nativegrants.ErrRejected):
			deviceError(w, http.StatusBadRequest, "expired_token")
		case err != nil:
			deviceError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		default:
			writeJSON(w, map[string]string{"refresh_token": session.RefreshToken}, deps, "device_token_encode_failed")
		}
	}
}

type deviceReview struct {
	Computer  string    `json:"computer"`
	Address   string    `json:"address"`
	Country   string    `json:"country"`
	Account   string    `json:"account"`
	ExpiresAt time.Time `json:"expires_at"`
	Revision  string    `json:"revision"`
}

// DeviceConsent shows a signed-in person which computer holds a code and keeps
// their answer. The revision stops an answer given to what another account, or
// another code, showed.
func DeviceConsent(deps UserAuthDependencies, store deviceStore, email func(context.Context) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Code     string `json:"user_code"`
			Action   string `json:"action"`
			Revision string `json:"revision"`
		}
		valid := readDeviceRequest(w, r, &input)
		ctx := r.Context()
		user, session, account := deps.UserID(ctx), deps.SessionID(ctx), email(ctx)
		if user == "" || session == "" || account == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Sign in again to continue", "unauthorized")
			return
		}
		if !valid || (input.Action != "review" && input.Action != "approve" && input.Action != "deny") {
			deps.WriteError(w, http.StatusBadRequest, "Invalid approval request", "validation")
			return
		}
		if !allowThrottle(ctx, deps, admin.ThrottleBucket("device-code-user", user), deviceCodeTries) ||
			!allowThrottle(ctx, deps, admin.ThrottleBucket("device-code-ip", deps.ClientIP(r)), deviceCodeTries) {
			writeAuthError(w, http.StatusTooManyRequests, "Too many codes. Try again in a few minutes.", "rate_limited", reasonRateLimited, deviceCodeTries.Window)
			return
		}
		fail := func(err error) {
			if errors.Is(err, nativegrants.ErrRejected) {
				deps.WriteError(w, http.StatusConflict, "That code is not waiting. Check it, or start again on the computer.", "conflict")
				return
			}
			deps.WriteError(w, http.StatusServiceUnavailable, "Sign-in approval is temporarily unavailable", "server_error")
		}
		req, err := store.ReviewDevice(ctx, input.Code)
		if err != nil {
			fail(err)
			return
		}
		view := deviceReview{Computer: req.Computer, Address: req.Address, Country: req.Country, Account: account, ExpiresAt: req.ExpiresAt.UTC()}
		data, err := json.Marshal([]any{input.Code, user, session, view})
		if err != nil {
			fail(err)
			return
		}
		digest := sha256.Sum256(data)
		view.Revision = base64.RawURLEncoding.EncodeToString(digest[:])
		if input.Action == "review" {
			writeJSON(w, view, deps, "device_review_encode_failed")
			return
		}
		if subtle.ConstantTimeCompare([]byte(input.Revision), []byte(view.Revision)) != 1 {
			fail(nativegrants.ErrRejected)
			return
		}
		if err := store.DecideDevice(ctx, input.Code, user, session, input.Action == "approve"); err != nil {
			fail(err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
