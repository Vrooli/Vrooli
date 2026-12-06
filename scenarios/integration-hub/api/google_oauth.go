package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

// googleOAuth wires only a pending account candidate; selection, binding and
// mailbox capture are separate operations with their own authority.
type googleOAuth struct {
	db          *database.RoutedDB
	store       *Store
	credentials CredentialStore
	authority   func() (*credentialauthority.Authority, error)
	verifiers   *googleauth.GoogleVerifierFactory
	transport   http.RoundTripper
	now         func() time.Time
}

func (g *googleOAuth) manager() (googleauth.AttemptManager, googleCredentials, error) {
	if g == nil || g.db == nil || g.store == nil || g.credentials == nil || g.authority == nil || g.now == nil {
		return googleauth.AttemptManager{}, googleCredentials{}, googleauth.ErrAttemptUnavailable
	}
	authority, err := g.authority()
	if err != nil || authority == nil || authority.Availability() != nil {
		return googleauth.AttemptManager{}, googleCredentials{}, googleauth.ErrAttemptUnavailable
	}
	vault := googleCredentials{authority: authority}
	return googleauth.AttemptManager{Attempts: googleauth.NewSQLiteAttempts(g.db), Vault: vault, Profiles: googleProfiles{store: g.store, credentials: g.credentials}, Now: g.now}, vault, nil
}
func (g *googleOAuth) Start(ctx context.Context, owner, profileID string) (googleauth.StartResult, error) {
	manager, vault, err := g.manager()
	if err != nil {
		return googleauth.StartResult{}, err
	}
	if _, err = googleauth.CleanupExpired(ctx, googleauth.NewSQLiteAttempts(g.db), vault, g.now(), 20); err != nil {
		return googleauth.StartResult{}, err
	}
	return manager.Start(ctx, owner, profileID)
}

// StartWithSend is available only through the independently authenticated
// owner's explicit send-consent request. It does not bind an account or send.
func (g *googleOAuth) StartWithSend(ctx context.Context, owner, profileID string) (googleauth.StartResult, error) {
	manager, vault, err := g.manager()
	if err != nil {
		return googleauth.StartResult{}, err
	}
	if _, err = googleauth.CleanupExpired(ctx, googleauth.NewSQLiteAttempts(g.db), vault, g.now(), 20); err != nil {
		return googleauth.StartResult{}, err
	}
	return manager.StartWithSend(ctx, owner, profileID)
}

func (g *googleOAuth) Reauthorize(ctx context.Context, owner, profileID string, allowSend bool) (googleauth.StartResult, error) {
	manager, vault, err := g.manager()
	if err != nil {
		return googleauth.StartResult{}, err
	}
	if _, err = googleauth.CleanupExpired(ctx, googleauth.NewSQLiteAttempts(g.db), vault, g.now(), 20); err != nil {
		return googleauth.StartResult{}, err
	}
	return manager.Reauthorize(ctx, owner, profileID, allowSend)
}

// StartWithPermissions requires independently authenticated owner intent for each scope.
func (g *googleOAuth) StartWithPermissions(ctx context.Context, owner, profileID string, send, modify, reauthorize bool) (googleauth.StartResult, error) {
	manager, vault, err := g.manager()
	if err != nil {
		return googleauth.StartResult{}, err
	}
	if _, err = googleauth.CleanupExpired(ctx, googleauth.NewSQLiteAttempts(g.db), vault, g.now(), 20); err != nil {
		return googleauth.StartResult{}, err
	}
	return manager.StartWithPermissions(ctx, owner, profileID, send, modify, reauthorize)
}
func (g *googleOAuth) Complete(ctx context.Context, owner, state, code string) (googleauth.CallbackResult, error) {
	manager, vault, err := g.manager()
	if err != nil {
		return googleauth.CallbackResult{}, err
	}
	h := googleauth.CallbackHandler{Attempts: manager, Secrets: vault, Exchange: googleauth.CodeExchanger{Transport: g.transport}, Verifiers: g.verifiers, Candidates: googleCandidateStager{store: g.store, credentials: g.credentials}}
	return h.Complete(ctx, owner, state, code)
}
func (g *googleOAuth) Cancel(ctx context.Context, owner, state string) error {
	manager, vault, err := g.manager()
	if err != nil {
		return err
	}
	attempt, err := manager.ClaimCallback(ctx, owner, state)
	if err != nil {
		return err
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return vault.Delete(cleanupCtx, attempt.SecretRef)
}

type googleOAuthOperations interface {
	Start(context.Context, string, string) (googleauth.StartResult, error)
	Complete(context.Context, string, string, string) (googleauth.CallbackResult, error)
	Cancel(context.Context, string, string) error
}

func googleOAuthHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
}
func googleStartHandler(oauth googleOAuthOperations) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHeaders(w)
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", 405)
			return
		}
		owner, err := googleProfileOwner(r.Context())
		if err != nil {
			http.Error(w, "verified owner required", 403)
			return
		}
		var request struct {
			ProfileID           string `json:"profile_id"`
			RequestSendAccess   bool   `json:"request_send_access"`
			RequestModifyAccess bool   `json:"request_modify_access"`
			Reauthorize         bool   `json:"reauthorize"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || !validProfileID(request.ProfileID) {
			http.Error(w, "invalid request", 400)
			return
		}
		if request.RequestSendAccess || request.RequestModifyAccess || request.Reauthorize {
			contentType, _, contentErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if contentErr != nil || contentType != "application/json" {
				http.Error(w, "authorization requires a JSON request", http.StatusUnsupportedMediaType)
				return
			}
		}
		if oauth == nil {
			http.Error(w, "Google authorization unavailable", 503)
			return
		}
		var result googleauth.StartResult
		if request.RequestModifyAccess {
			provider, ok := oauth.(interface {
				StartWithPermissions(context.Context, string, string, bool, bool, bool) (googleauth.StartResult, error)
			})
			if !ok {
				http.Error(w, "Google modify authorization unavailable", 503)
				return
			}
			result, err = provider.StartWithPermissions(r.Context(), owner, request.ProfileID, request.RequestSendAccess, true, request.Reauthorize)
		} else if request.Reauthorize {
			provider, ok := oauth.(interface {
				Reauthorize(context.Context, string, string, bool) (googleauth.StartResult, error)
			})
			if !ok {
				http.Error(w, "Google reauthorization unavailable", 503)
				return
			}
			result, err = provider.Reauthorize(r.Context(), owner, request.ProfileID, request.RequestSendAccess)
		} else if request.RequestSendAccess {
			provider, ok := oauth.(interface {
				StartWithSend(context.Context, string, string) (googleauth.StartResult, error)
			})
			if !ok {
				http.Error(w, "Google send authorization unavailable", 503)
				return
			}
			result, err = provider.StartWithSend(r.Context(), owner, request.ProfileID)
		} else {
			result, err = oauth.Start(r.Context(), owner, request.ProfileID)
		}
		if err != nil {
			http.Error(w, "Google authorization unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			AttemptID        string    `json:"attempt_id"`
			AuthorizationURL string    `json:"authorization_url"`
			ExpiresAt        time.Time `json:"expires_at"`
		}{result.AttemptID, result.AuthorizationURL, result.ExpiresAt})
	})
}
func googleCallbackHandler(oauth googleOAuthOperations) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHeaders(w)
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "method not allowed", 405)
			return
		}
		owner, err := googleProfileOwner(r.Context())
		if err != nil {
			http.Error(w, "verified owner required", 403)
			return
		}
		q := r.URL.Query()
		if len(q["state"]) != 1 || (len(q["code"]) == 1) == (len(q["error"]) == 1) || len(q["code"]) > 1 || len(q["error"]) > 1 || strings.TrimSpace(q.Get("state")) == "" {
			http.Error(w, "invalid callback", 400)
			return
		}
		if oauth == nil {
			http.Error(w, "Google authorization unavailable", 503)
			return
		}
		if len(q["error"]) == 1 {
			if err = oauth.Cancel(r.Context(), owner, q.Get("state")); err != nil {
				http.Error(w, "authorization could not be canceled", 400)
				return
			}
			http.Error(w, "Google authorization was canceled", 400)
			return
		}
		result, err := oauth.Complete(r.Context(), owner, q.Get("state"), q.Get("code"))
		if err != nil {
			if errors.Is(err, googleauth.ErrVerifierCleanup) && result.CandidateID != "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(map[string]any{"candidate_id": result.CandidateID, "cleanup_pending": true})
				return
			}
			http.Error(w, "Google authorization could not be completed", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"candidate_id": result.CandidateID, "selection_required": true})
	})
}
