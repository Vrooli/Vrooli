package storepackage

import (
	"context"
	"deployment-manager/codesigning"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/storepackage"
	"deployment-manager/shared"
	"net/http"
	"net/mail"
	"strings"
	"unicode"
)

type linuxSigning interface {
	Get(context.Context, string) (*codesigning.SigningConfig, error)
	EnsureLinuxKey(ctx context.Context, profile, app, name, email string) error
}

func (h *Handler) WithLinuxSigning(repo codesigning.Repository) *Handler {
	h.linux, _ = repo.(linuxSigning)
	return h
}

func (h *Handler) linuxSigner(w http.ResponseWriter, r *http.Request, target storepackage.Target) {
	ctx := r.Context()
	creating := r.Method == http.MethodPut
	if authz.RequireRead(ctx) != nil || (creating && authz.HumanReporter(ctx) == "") {
		shared.JSONError(w, "Sign in with permission to manage release signing.", 403)
		return
	}
	if err := h.store.VerifyLinuxProfile(ctx, target); err != nil {
		if err == storepackage.ErrTarget {
			shared.JSONError(w, err.Error(), 400)
		} else {
			shared.JSONError(w, "Cannot check the deployment profile.", 503)
		}
		return
	}
	if h.linux == nil {
		shared.JSONError(w, "Desktop signing is unavailable.", 503)
		return
	}
	config, err := h.linux.Get(ctx, target.Profile)
	if err != nil {
		shared.JSONError(w, "Couldn’t check the desktop signing service.", 503)
		return
	}
	if creating {
		h.createLinuxSigner(w, r, target, config)
		return
	}
	linuxSignerResult(w, config)
}

type linuxKeyRequest struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Confirm bool   `json:"confirm_managed_key"`
}

func (e linuxKeyRequest) confirmedName() bool {
	return e.Confirm && strings.TrimSpace(e.Name) != "" && len(e.Name) <= 150 && strings.IndexFunc(e.Name, unicode.IsControl) < 0 && !strings.ContainsAny(e.Name, "<>")
}

func (e linuxKeyRequest) validEmail() bool {
	addr, err := mail.ParseAddress(e.Email)
	return err == nil && addr.Address == e.Email && len(e.Email) <= 254
}

// A first-time setup may add Linux to enabled signing. It must never
// replace an existing identity or re-enable a disabled configuration.
func permitsLinuxSetup(config *codesigning.SigningConfig) bool {
	return config == nil || (config.Enabled && config.Linux == nil)
}

func (h *Handler) createLinuxSigner(w http.ResponseWriter, r *http.Request, target storepackage.Target, config *codesigning.SigningConfig) {
	ctx := r.Context()
	var edit linuxKeyRequest
	if !decodeSignerEdit(w, r, 1024, &edit) || !edit.confirmedName() {
		shared.JSONError(w, "Confirm the public signing name and email.", 400)
		return
	}
	if !edit.validEmail() {
		shared.JSONError(w, "Enter the public signing email.", 400)
		return
	}
	if !permitsLinuxSetup(config) {
		shared.JSONError(w, "This app already has signing settings. Check them before making changes.", 409)
		return
	}
	if err := h.linux.EnsureLinuxKey(ctx, target.Profile, target.App, edit.Name, edit.Email); err != nil {
		shared.JSONError(w, "Couldn’t confirm the managed key. Refresh signing before trying again.", 503)
		return
	}
	refreshed, err := h.linux.Get(ctx, target.Profile)
	if err != nil || refreshed == nil || refreshed.Linux == nil {
		shared.JSONError(w, "Check signing again to confirm the new identity.", 503)
		return
	}
	linuxSignerResult(w, refreshed)
}

func linuxSignerResult(w http.ResponseWriter, config *codesigning.SigningConfig) {
	if config == nil || config.Linux == nil {
		if config != nil && !config.Enabled {
			shared.JSONError(w, "Signing is disabled for this app in Scenario to Desktop.", 409)
			return
		}
		shared.JSONOK(w, storepackage.Signer{})
		return
	}
	fingerprint, err := codesigning.ManagedLinuxFingerprint(config)
	if err != nil {
		shared.JSONError(w, err.Error(), 409)
		return
	}
	shared.JSONOK(w, storepackage.Signer{Fingerprint: fingerprint})
}
