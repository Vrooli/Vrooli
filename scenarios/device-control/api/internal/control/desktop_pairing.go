package control

import (
	"context"
	"os/exec"
	"regexp"
	"time"

	"github.com/vrooli/api-core/owneridentity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
)

func (a *LocalDesktopAdmission) pinned(subject string) bool {
	a.pairingMu.Lock()
	defer a.pairingMu.Unlock()
	return subject != "" && a.webSubject == subject
}

func (a *LocalDesktopAdmission) acceptOperator(ctx context.Context, id owneridentity.Identity, canPair bool) bool {
	a.pairingMu.Lock()
	defer a.pairingMu.Unlock()
	if a.webSubject != "" {
		return a.webSubject == id.Subject
	}
	if !canPair || a.pair == nil || time.Now().Before(a.retryPairAfter) || !desktopIdentityAllows(id, true, time.Now()) {
		return false
	}
	if !a.pair(ctx, id) {
		a.retryPairAfter = time.Now().Add(30 * time.Second)
		return false
	}
	a.webSubject = id.Subject
	a.pair = nil
	return desktopIdentityAllows(id, true, time.Now()) && ctx.Err() == nil
}

// Restrict the native prompt to plain, single-line labels from the identity owner.
var desktopLabel = regexp.MustCompile("^[!-~]{1,256}$")

func confirmDesktopOperator(path string, cfg desktophelper.OwnerBootstrap) func(context.Context, owneridentity.Identity) bool {
	return func(ctx context.Context, id owneridentity.Identity) bool {
		if !desktopLabel.MatchString(id.Email) || !desktopLabel.MatchString(id.Subject) {
			return false
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		login, err := wayland.NewForSession(ctx, cfg.Helper.WaylandBackend, cfg.Helper.SessionID)
		if err != nil {
			return false
		}
		defer login.Close()
		if desktophelper.InteractiveDesktopConsent(environment.OSReader{}) {
			message := "Link this desktop to " + id.Email + "?\n\nAccount " + id.Subject + "\n\nThis account can request screen viewing and input control during this desktop login. Allow only if you just signed in to Portal and recognize this account."
			cmd := exec.CommandContext(ctx, "/usr/bin/zenity", "--question", "--no-markup", "--default-cancel", "--title=Vrooli desktop access", "--ok-label=Link desktop", "--cancel-label=Decline", "--text="+message)
			if cmd.Run() != nil {
				return false
			}
		}
		// Consent that is disabled still requires a live login and an identity
		// that satisfies its own policy; only the dialog is skipped.
		if login.CheckSession(ctx) != nil || ctx.Err() != nil || !desktopIdentityAllows(id, true, time.Now()) {
			return false
		}
		return desktophelper.PinPortalOperator(path, cfg, id.Subject) == nil
	}
}
