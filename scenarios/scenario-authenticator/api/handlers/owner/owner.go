// Package owner serves what an app's sign-in needs to never leave a person
// stuck: whether there is an account yet, and a new password for the owner who
// forgot the old one.
package owner

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"scenario-authenticator/internal/accounts"

	"github.com/vrooli/api-core/authn"
)

// Path is where the handler is mounted; the password route is below it.
const Path = "/api/v1/owner"

type Accounts interface {
	HasAccounts(context.Context) (bool, error)
	ResetOwnerPassword(context.Context, string, accounts.RequestMeta) (string, error)
}

// Handler accepts as proof only what another computer's program cannot make: a
// Cloudflare Access identity bound to the owner, or the packaged app's session.
// Where a request comes from proves nothing.
type Handler struct {
	Accounts Accounts
	Proofs   []authn.Config
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == Path && r.Method == http.MethodGet:
		has, err := h.Accounts.HasAccounts(r.Context())
		if err != nil {
			answer(w, http.StatusServiceUnavailable, map[string]any{"error": "accounts cannot be read"})
			return
		}
		answer(w, http.StatusOK, map[string]any{"has_account": has})
	case r.URL.Path == Path+"/password" && r.Method == http.MethodPost:
		h.password(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h Handler) password(w http.ResponseWriter, r *http.Request) {
	// A JSON body cannot be sent from another site without its permission.
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || !h.proven(r) {
		answer(w, http.StatusForbidden, map[string]any{"error": "prove you are the owner through your tunnel address or the desktop app"})
		return
	}
	var sent struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&sent); err != nil {
		answer(w, http.StatusBadRequest, map[string]any{"error": "send a password"})
		return
	}
	email, err := h.Accounts.ResetOwnerPassword(r.Context(), sent.Password, accounts.RequestMeta{UserAgent: r.UserAgent()})
	var invalid accounts.InvalidInputError
	switch {
	case errors.As(err, &invalid):
		answer(w, http.StatusBadRequest, map[string]any{"error": invalid.Msg})
	case errors.Is(err, accounts.ErrNoOwnerAccount):
		answer(w, http.StatusConflict, map[string]any{"error": err.Error()})
	case err != nil:
		answer(w, http.StatusInternalServerError, map[string]any{"error": "the password was not changed"})
	default:
		answer(w, http.StatusOK, map[string]any{"email": email})
	}
}

// Presence tells the account service when a request carried that proof, which
// the first account and the first link need.
func (h Handler) Presence(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.proven(r) {
			r = r.WithContext(accounts.WithOwnerPresent(r.Context()))
		}
		next.ServeHTTP(w, r)
	})
}

func (h Handler) proven(r *http.Request) bool {
	if len(r.Header.Values("X-Agent-Identity-Token")) != 0 || len(r.Header.Values("Authorization")) != 0 {
		return false
	}
	for _, proof := range h.Proofs {
		if p, err := proof.Authenticate(r.Context(), r); err == nil && authn.ProvenOwner(p, "scenario-authenticator:write") {
			return true
		}
	}
	return false
}

func answer(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
