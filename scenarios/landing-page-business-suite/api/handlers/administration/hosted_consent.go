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
	"time"

	"landing-page-business-suite-api/internal/nativegrants"
)

type hostedConsentStore interface {
	ReviewHosted(context.Context, string) (nativegrants.HostedRequest, error)
	DecideHosted(context.Context, nativegrants.HostedRequest, string, string, bool) error
}

type hostedReview struct {
	Client       string    `json:"client"`
	Tenant       string    `json:"tenant"`
	Installation string    `json:"installation"`
	Principal    string    `json:"principal"`
	Workspace    string    `json:"workspace"`
	Scope        string    `json:"scope"`
	Account      string    `json:"account"`
	ExpiresAt    time.Time `json:"expires_at"`
	Revision     string    `json:"revision"`
}

// HostedConsent receives identity only from recent website authentication.
// The revision detects stale consent after an account switch or changed scope.
// It is not an authorization credential.
func HostedConsent(deps UserAuthDependencies, store hostedConsentStore, email func(context.Context) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		user, session, account := deps.UserID(ctx), deps.SessionID(ctx), email(ctx)
		if user == "" || session == "" || account == "" {
			deps.WriteError(w, 401, "Sign in again to continue", "unauthorized")
			return
		}
		var input struct {
			ID       string `json:"request_id"`
			Action   string `json:"action"`
			Revision string `json:"revision"`
		}
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		if r.Method != http.MethodPost || media != "application/json" || dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || len(input.ID) != 43 || (input.Action != "review" && input.Action != "approve" && input.Action != "deny") {
			deps.WriteError(w, 400, "Invalid approval request", "validation")
			return
		}
		fail := func(err error) {
			if errors.Is(err, nativegrants.ErrRejected) {
				deps.WriteError(w, 409, "This request is no longer available. Start again in the requesting app.", "conflict")
				return
			}
			deps.WriteError(w, 503, "Account approval is temporarily unavailable", "server_error")
		}
		req, err := store.ReviewHosted(ctx, input.ID)
		if err != nil {
			fail(err)
			return
		}
		view := hostedReview{Client: req.Client, Tenant: req.Tenant, Installation: req.Installation, Principal: req.Principal, Workspace: req.Workspace, Scope: req.Scope, Account: account, ExpiresAt: req.ExpiresAt.UTC()}
		data, err := json.Marshal([]any{req.ID, user, session, view})
		if err != nil {
			fail(err)
			return
		}
		digest := sha256.Sum256(data)
		view.Revision = base64.RawURLEncoding.EncodeToString(digest[:])
		if input.Action == "review" {
			writeJSON(w, view, deps, "hosted_review_encode_failed")
			return
		}
		if subtle.ConstantTimeCompare([]byte(input.Revision), []byte(view.Revision)) != 1 {
			fail(nativegrants.ErrRejected)
			return
		}
		if err := store.DecideHosted(ctx, req, user, session, input.Action == "approve"); err != nil {
			fail(err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
