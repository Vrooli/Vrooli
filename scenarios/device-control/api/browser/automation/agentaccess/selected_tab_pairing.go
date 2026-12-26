package agentaccess

import (
	"context"
	"errors"
	"net/url"
	"strings"

	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

// Pairing creates no access to a tab. The extension must prove continuity
// across two connections after the consent owner verifies the selected tab.
const SelectedTabExtensionOrigin = "chrome-extension://" + browserextension.DeviceControlExtensionID

type selectedTabRequest struct{}
type selectedTabUsage struct{}
type bridgeTransferBudget struct{}

func (bridgeTransferBudget) AuthorizeBrowserBytes(ctx context.Context, req sessionpermission.ActionRequest, limit int64) error {
	e, _ := ctx.Value(selectedTabUsage{}).(*entry)
	if e == nil || e.sessionID != req.SessionID || e.ownerID != req.OwnerID || e.leaseID != req.LeaseID || e.backend != "user_attached" || limit <= 0 {
		return errors.New("selected tab transfer accounting unavailable")
	}
	if e.evidenceBytes >= limit {
		return ErrBrowserTransferBudgetExceeded
	}
	return nil
}

func (b *Broker) canPair(profile sessionpermission.Profile, required []sessionpermission.Capability) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	_, revocable := b.tabConsentIssuer.(TabConsentRevoker)
	if !b.pairingEnabled || !revocable || profile.ProfileMode != "user_attached" || !profile.View || len(unsupportedProfileOperations(profile, sessionpermission.BackendUserAttached)) > 0 {
		return false
	}
	for _, c := range required {
		switch c {
		case sessionpermission.CapabilityObserve, sessionpermission.CapabilityControl, sessionpermission.CapabilityPreserveUserState, sessionpermission.CapabilityReconnect, sessionpermission.CapabilityByteBudget, sessionpermission.CapabilityHandoff:
		default:
			return false
		}
	}
	return true
}

var errReconnect = errors.New("selected tab requires a second connection")

func (b *Broker) confirmDocument(e *entry, tab, document, origin string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries[e.sessionID] != e || e.closed || e.revoking.Load() {
		return ErrSessionNotOwned
	}
	err := e.tabHandshake.confirm(e.tabURL, e.tabID, tab, document, origin)
	if errors.Is(err, errReconnect) {
		e.socketConnected = false
	}
	return err
}

type tabHandshake struct {
	challengeDocument  string
	continuityVerified bool
}

func (e *tabHandshake) confirm(address, expected, tab, document, origin string) error {
	u, err := url.Parse(address)
	if err != nil || tab != expected || document == "" || len(document) > 128 || !strings.EqualFold(origin, u.Scheme+"://"+u.Host) {
		return errors.New("selected tab identity mismatch")
	}
	if e.challengeDocument == "" {
		e.challengeDocument = document
		return errReconnect
	}
	if !e.continuityVerified && e.challengeDocument != document {
		return errors.New("selected document changed during pairing")
	}
	e.continuityVerified = true
	return nil
}

// Shared tabs are scoped to the requesting run and origin. Never navigate
// a personal tab automatically or reuse an ambiguous match.
func (b *Broker) preferredTab(ctx context.Context, trusted TrustedBrowserOpenContext, req OpenRequest) (SessionInfo, bool) {
	if req.Backend != "" || req.PermissionRef != "" || req.AudioMode != "" || req.ViewportWidth != 0 || req.ViewportHeight != 0 || req.ReuseMode == "clean" || req.StartURL == "" {
		return SessionInfo{}, false
	}
	origin := safeOrigin(req.StartURL)
	if origin == "" {
		return SessionInfo{}, false
	}
	b.mu.RLock()
	var match *entry
	for _, e := range b.entries {
		if e.backend == "user_attached" && e.runID == trusted.RunID && e.callerID == trusted.CallerID && e.grantReceipt == trusted.GrantReceipt && e.attachedTab != nil && !e.closed && safeOrigin(e.tabURL) == origin {
			if match != nil {
				b.mu.RUnlock()
				return SessionInfo{}, false
			}
			match = e
		}
	}
	b.mu.RUnlock()
	if match == nil || b.lockEntry(ctx, match) != nil {
		return SessionInfo{}, false
	}
	defer match.opMu.Unlock()
	if match.handedOff || ensureAttachedTabActive(match) != nil || b.verifySelectedTabObservationResult(ctx, match, match.tabURL) != nil {
		return SessionInfo{}, false
	}
	return b.info(match), true
}
