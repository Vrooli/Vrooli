// Package socialsignin exposes the provider-agnostic social sign-in flow as
// browser routes: a JSON provider list, an authorize redirect, and a callback.
package socialsignin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	adminhttp "landing-page-business-suite-api/handlers/administration"
	security "landing-page-business-suite-api/internal/accountsecurity"

	"github.com/gorilla/mux"
)

// Dependencies composes the flow at the root boundary. Identity always comes
// from the authenticated request context, never from a callback.
type Dependencies struct {
	Social                 *security.SocialSignIn
	UserID                 func(context.Context) string
	UserEmail              func(context.Context) string
	SessionID              func(context.Context) string
	ClientIP               func(*http.Request) string
	UserAgent              func(*http.Request) string
	SecureCookies          func() bool
	PublicBaseURL          func() string
	ResolveBusinessAccount func(ctx context.Context, userID, email, requestedID string) (string, error)
	Now                    func() time.Time
	// Throttle optionally wraps the authorize redirect so a public navigation
	// cannot be used to spam provider requests.
	Throttle func(http.HandlerFunc) http.HandlerFunc
	// OptionalUserAuth attaches customer claims when a session cookie is
	// present, so a signed-in visitor links instead of signs in.
	OptionalUserAuth func(http.HandlerFunc) http.HandlerFunc
}

type Handler struct{ deps Dependencies }

const (
	attemptCookie       = "lpbs_social_attempt"
	secureAttemptCookie = "__Host-lpbs_social_attempt"
	// defaultSuccessPath is where a completed sign-in lands when the flow did
	// not carry an explicit return path.
	defaultSuccessPath = "/account"
	defaultLinkPath    = "/account/security"
	// errorPath renders the human-readable outcome; it never dead-ends.
	errorPath = "/auth/login"
)

func attemptCookieName(secure bool) string {
	if secure {
		return secureAttemptCookie
	}
	return attemptCookie
}

func (h Handler) secure() bool { return h.deps.SecureCookies != nil && h.deps.SecureCookies() }

func (h Handler) now() time.Time {
	if h.deps.Now != nil {
		return h.deps.Now().UTC()
	}
	return time.Now().UTC()
}

func (h Handler) baseURL() string {
	if h.deps.PublicBaseURL == nil {
		return ""
	}
	return strings.TrimRight(h.deps.PublicBaseURL(), "/")
}

// Providers lists the declared providers and whether each is configured. The
// UI shows a provider only when configured.
func (h Handler) Providers(w http.ResponseWriter, r *http.Request) {
	statuses := h.deps.Social.Providers(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"providers": statuses})
}

// Start begins an attempt and redirects the browser to the provider. When the
// caller already has a session the flow links; otherwise it signs in.
func (h Handler) Start(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(strings.TrimSpace(mux.Vars(r)["provider"]))
	returnPath := safeReturnPath(r.URL.Query().Get("next"), defaultSuccessPath)

	var link *security.LinkTarget
	if h.deps.UserID != nil {
		if userID := h.deps.UserID(r.Context()); userID != "" {
			accountID, err := h.resolveAccount(r, userID)
			if err != nil {
				writeError(w, http.StatusForbidden, "Business account access is not available", "forbidden")
				return
			}
			link = &security.LinkTarget{UserID: userID, SessionID: h.deps.SessionID(r.Context()), AccountID: accountID}
			returnPath = safeReturnPath(r.URL.Query().Get("next"), defaultLinkPath)
		}
	}

	started, err := h.deps.Social.Start(r.Context(), provider, returnPath, link)
	switch {
	case errors.Is(err, security.ErrProviderUnconfigured):
		writeError(w, http.StatusConflict, "That sign-in provider is not configured.", "validation")
		return
	case errors.Is(err, security.ErrReauthRequired):
		w.Header().Set("X-Lpbs-Auth-Reason", "reauthentication_required")
		writeError(w, http.StatusForbidden, "Recent reauthentication is required", "forbidden")
		return
	case err != nil:
		writeError(w, http.StatusServiceUnavailable, "Sign-in provider is unavailable.", "server_error")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     attemptCookieName(h.secure()),
		Value:    started.State,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secure(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})
	w.Header().Set("Cache-Control", "no-store")
	// A fetch from the account page reads the URL and navigates itself, so it
	// can handle a "verify your identity first" response in place.
	if r.Method == http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"authorize_url": started.AuthorizeURL})
		return
	}
	http.Redirect(w, r, started.AuthorizeURL, http.StatusFound)
}

// Callback completes the attempt. A provider error, an invalid attempt or an
// unlinked identity redirects back to the app with a clear status instead of a
// dead end.
func (h Handler) Callback(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(strings.TrimSpace(mux.Vars(r)["provider"]))
	query := r.URL.Query()

	// The return path is carried inside the consumed attempt, so it is not
	// trusted from the callback URL. A provider error is handled first.
	if providerError := strings.TrimSpace(query.Get("error")); providerError != "" {
		h.redirect(w, r, errorPath, "cancelled")
		return
	}
	state := strings.TrimSpace(query.Get("state"))
	code := strings.TrimSpace(query.Get("code"))
	binding := ""
	if cookie, err := r.Cookie(attemptCookieName(h.secure())); err == nil {
		binding = cookie.Value
	}
	h.clearAttemptCookie(w)

	completion, err := h.deps.Social.Complete(r.Context(), provider, state, code, binding, h.clientIP(r), h.userAgent(r))
	switch {
	case errors.Is(err, security.ErrProviderNotLinked):
		h.redirect(w, r, errorPath, "not_linked")
		return
	case errors.Is(err, security.ErrProviderUnconfigured):
		h.redirect(w, r, errorPath, "unavailable")
		return
	case errors.Is(err, security.ErrAttemptInvalid):
		h.redirect(w, r, errorPath, "expired")
		return
	case errors.Is(err, security.ErrProviderUnavailable):
		h.redirect(w, r, errorPath, "unavailable")
		return
	case err != nil:
		h.redirect(w, r, errorPath, "failed")
		return
	}

	returnPath := safeReturnPath(completion.ReturnPath, defaultSuccessPath)
	if completion.Session != nil {
		adminhttp.SetAuthHeaders(w.Header(), completion.Session, h.secure())
	}
	h.redirect(w, r, returnPath, "")
}

func (h Handler) resolveAccount(r *http.Request, userID string) (string, error) {
	if h.deps.ResolveBusinessAccount == nil {
		return "", errors.New("business account resolver is unavailable")
	}
	account, err := h.deps.ResolveBusinessAccount(r.Context(), userID, h.deps.UserEmail(r.Context()), "")
	if err != nil || strings.TrimSpace(account) == "" {
		return "", errors.New("business account access is unavailable")
	}
	return account, nil
}

func (h Handler) redirect(w http.ResponseWriter, r *http.Request, returnPath, status string) {
	target := h.baseURL() + returnPath
	if status != "" {
		separator := "?"
		if strings.Contains(returnPath, "?") {
			separator = "&"
		}
		target += separator + "social_error=" + url.QueryEscape(status)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

func (h Handler) clearAttemptCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     attemptCookieName(h.secure()),
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secure(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (h Handler) clientIP(r *http.Request) string {
	if h.deps.ClientIP != nil {
		return h.deps.ClientIP(r)
	}
	return ""
}

func (h Handler) userAgent(r *http.Request) string {
	if h.deps.UserAgent != nil {
		return h.deps.UserAgent(r)
	}
	return r.Header.Get("User-Agent")
}

// NewHandler builds the flow handler from composed dependencies.
func NewHandler(deps Dependencies) *Handler { return &Handler{deps: deps} }

// StartHandler returns the authorize redirect, wrapped with optional session
// attachment and the caller's throttle.
func (h *Handler) StartHandler() http.HandlerFunc {
	start := http.HandlerFunc(h.Start)
	if h.deps.OptionalUserAuth != nil {
		start = h.deps.OptionalUserAuth(start)
	}
	if h.deps.Throttle != nil {
		start = h.deps.Throttle(start)
	}
	return start
}

// safeReturnPath keeps a redirect inside the application. Anything that is not
// a single-slash absolute path falls back to the default.
func safeReturnPath(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") ||
		strings.ContainsAny(value, "\\\r\n\t") {
		return fallback
	}
	if parsed, err := url.Parse(value); err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return fallback
	}
	return value
}

func writeError(w http.ResponseWriter, status int, message, kind string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": message, "error_type": kind})
}
