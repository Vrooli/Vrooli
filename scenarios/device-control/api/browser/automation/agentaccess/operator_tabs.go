package agentaccess

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

const operatorControlLease = 90 * time.Second

// IsPermissionDenied reports whether a broker action was refused by the
// current permission profile or consent owner.
func IsPermissionDenied(err error) bool {
	return errors.Is(err, sessionpermission.ErrDenied)
}

// IsCredentialRejected reports whether Agent Manager rejected the run
// credential that authorized this browser session.
func IsCredentialRejected(err error) bool {
	return errors.Is(err, ErrBrowserCredentialRejected)
}

// OperatorTab is the operator-facing projection of a live selected-tab broker
// session. It deliberately excludes lease tokens, consent receipts and page
// content. The owning human operator can view and control the tab through the
// same Device Control surface contract as any other browser.
type OperatorTab struct {
	SessionID     string
	URL           string
	Title         string
	RunID         string
	Dedicated     bool
	Ready         bool
	CanControl    bool
	HumanControl  bool
	ControlID     string
	LeaseID       string
	LeaseExpires  time.Time
	Width         int
	Height        int
	InputRevision string
}

// OperatorTabFrame is one fresh JPEG of the tab plus the exact input revision
// needed for the next input event.
type OperatorTabFrame struct {
	JPEG     []byte
	Width    int
	Height   int
	Revision string
	URL      string
}

func (b *Broker) operatorEntry(owner, id string) (*entry, error) {
	if b == nil || owner == "" || id == "" {
		return nil, browsertargets.ErrNotFound
	}
	b.mu.RLock()
	e := b.entries[id]
	owned := e != nil && e.backend == string(sessionpermission.BackendUserAttached) &&
		e.ownerKey != "" && subtleToken(e.ownerKey, owner) && !e.closed && !e.revoking.Load()
	b.mu.RUnlock()
	if !owned {
		return nil, browsertargets.ErrNotFound
	}
	return e, nil
}

func (b *Broker) operatorCanControlLocked(e *entry) bool {
	return e.profile.View && e.profile.Control && e.profile.Effect != sessionpermission.EffectObserve &&
		e.profile.Approval == sessionpermission.ApprovalNone && !e.handedOff
}

func (b *Broker) operatorHoldsLocked(e *entry, token string, now time.Time) bool {
	return e.operatorToken != "" && token != "" && subtleToken(e.operatorToken, token) && now.Before(e.operatorControlUntil)
}

func (b *Broker) operatorSnapshotLocked(e *entry, now time.Time, includeLease bool) OperatorTab {
	if e.operatorControlID == "" {
		e.operatorControlID = uuid.NewString()
	}
	if e.operatorToken != "" && !now.Before(e.operatorControlUntil) {
		deadline := e.operatorControlUntil
		e.operatorToken = ""
		e.operatorControlUntil = time.Time{}
		if e.humanControlUntil.Equal(deadline) || !e.humanControlUntil.After(now) {
			e.humanControlUntil = time.Time{}
		}
		e.operatorControlID = uuid.NewString()
	}
	ready := e.profile.View && activeTabPreview(e)
	held := e.operatorToken != "" && now.Before(e.operatorControlUntil)
	human := now.Before(e.humanControlUntil)
	controlID := ""
	if held {
		controlID = e.operatorControlID
	} else if !human {
		controlID = e.operatorControlID
	}
	tab := OperatorTab{
		SessionID: e.sessionID, URL: e.tabURL, Title: e.tabTitle, RunID: e.runID,
		Dedicated: e.dedicatedAgentTab, Ready: ready, CanControl: b.operatorCanControlLocked(e),
		HumanControl: human, ControlID: controlID,
		Width: e.tabViewportWidth, Height: e.tabViewportHeight, InputRevision: e.tabInputSource,
	}
	if includeLease && held {
		tab.LeaseID = e.operatorToken
		tab.LeaseExpires = e.operatorControlUntil
	}
	return tab
}

// ListOperatorTabs returns the live selected-tab sessions owned by one human
// operator. Pending, closed or unowned sessions never appear.
func (b *Broker) ListOperatorTabs(owner string) []OperatorTab {
	if b == nil || owner == "" {
		return nil
	}
	b.mu.RLock()
	candidates := make([]*entry, 0, len(b.entries))
	for _, e := range b.entries {
		if e != nil && e.backend == string(sessionpermission.BackendUserAttached) &&
			e.ownerKey != "" && subtleToken(e.ownerKey, owner) && e.attachedTab != nil {
			candidates = append(candidates, e)
		}
	}
	b.mu.RUnlock()
	now := time.Now()
	tabs := make([]OperatorTab, 0, len(candidates))
	for _, e := range candidates {
		if err := b.lockStreamEntry(e); err != nil {
			continue
		}
		snapshot := b.operatorSnapshotLocked(e, now, false)
		e.opMu.Unlock()
		if snapshot.Ready {
			tabs = append(tabs, snapshot)
		}
	}
	return tabs
}

// OperatorTab resolves one live selected-tab session for its human owner.
func (b *Broker) OperatorTab(owner, id string) (OperatorTab, bool) {
	e, err := b.operatorEntry(owner, id)
	if err != nil {
		return OperatorTab{}, false
	}
	if err := b.lockStreamEntry(e); err != nil {
		return OperatorTab{}, false
	}
	snapshot := b.operatorSnapshotLocked(e, time.Now(), false)
	e.opMu.Unlock()
	return snapshot, true
}

// OperatorTabFrame captures a fresh frame of the operator's own selected tab.
// It reuses the broker's consent, URL scope and profile authorization checks.
func (b *Broker) OperatorTabFrame(ctx context.Context, owner, id string) (OperatorTabFrame, error) {
	e, err := b.operatorEntry(owner, id)
	if err != nil {
		return OperatorTabFrame{}, err
	}
	if err := b.lockStreamEntry(e); err != nil {
		if errors.Is(err, ErrSessionNotOwned) {
			return OperatorTabFrame{}, browsertargets.ErrNotFound
		}
		return OperatorTabFrame{}, err
	}
	defer e.opMu.Unlock()
	if !e.profile.View {
		return OperatorTabFrame{}, sessionpermission.ErrDenied
	}
	if !activeTabPreview(e) {
		return OperatorTabFrame{}, browsertargets.ErrOffline
	}
	captureCtx, cancel := context.WithTimeout(WithBrowserAgentCredentials(ctx, e.identityToken, e.grantReceipt), 6*time.Second)
	defer cancel()
	frame, stage := b.captureTabFrame(captureCtx, e)
	if frame == nil {
		if stage == "credential_rejected" {
			return OperatorTabFrame{}, ErrBrowserCredentialRejected
		}
		if stage == "private_content" {
			return OperatorTabFrame{}, sessionpermission.ErrDenied
		}
		if captureCtx.Err() != nil {
			return OperatorTabFrame{}, captureCtx.Err()
		}
		return OperatorTabFrame{}, browsertargets.ErrUnavailable
	}
	if len(frame) < 4 {
		return OperatorTabFrame{}, browsertargets.ErrUnavailable
	}
	headerLength := int(binary.BigEndian.Uint32(frame[:4]))
	if headerLength <= 0 || 4+headerLength > len(frame) {
		return OperatorTabFrame{}, browsertargets.ErrUnavailable
	}
	var header struct {
		InputSource string `json:"input_source"`
		Width       int    `json:"viewport_width"`
		Height      int    `json:"viewport_height"`
	}
	decoder := json.NewDecoder(bytes.NewReader(frame[4 : 4+headerLength]))
	if decoder.Decode(&header) != nil || header.InputSource == "" || header.Width <= 0 || header.Height <= 0 {
		return OperatorTabFrame{}, browsertargets.ErrUnavailable
	}
	pixels := frame[4+headerLength:]
	b.addEvidenceBytes(e, len(pixels))
	return OperatorTabFrame{JPEG: pixels, Width: header.Width, Height: header.Height, Revision: header.InputSource, URL: e.tabURL}, nil
}

// ClaimOperatorTab acquires or renews a short human control lease. It never
// steals a turn already controlled by another viewer.
func (b *Broker) ClaimOperatorTab(owner, id, token string) (OperatorTab, error) {
	e, err := b.operatorEntry(owner, id)
	if err != nil {
		return OperatorTab{}, err
	}
	if err := b.lockStreamEntry(e); err != nil {
		if errors.Is(err, ErrSessionNotOwned) {
			return OperatorTab{}, browsertargets.ErrNotFound
		}
		return OperatorTab{}, err
	}
	defer e.opMu.Unlock()
	now := time.Now()
	if !activeTabPreview(e) {
		return OperatorTab{}, browsertargets.ErrOffline
	}
	if !b.operatorCanControlLocked(e) {
		return OperatorTab{}, sessionpermission.ErrDenied
	}
	if e.operatorToken != "" && now.Before(e.operatorControlUntil) {
		if token == "" || !subtleToken(e.operatorToken, token) {
			return OperatorTab{}, browsertargets.ErrClaimed
		}
		expiry := now.Add(operatorControlLease)
		e.operatorControlUntil = expiry
		e.humanControlUntil = expiry
		return b.operatorSnapshotLocked(e, now, true), nil
	}
	e.operatorToken, e.operatorControlUntil = "", time.Time{}
	if now.Before(e.humanControlUntil) {
		return OperatorTab{}, browsertargets.ErrClaimed
	}
	if token != "" {
		return OperatorTab{}, browsertargets.ErrLease
	}
	e.operatorControlID = uuid.NewString()
	e.operatorActivity.Reset()
	e.operatorToken = uuid.NewString()
	e.operatorControlUntil = now.Add(operatorControlLease)
	e.humanControlUntil = e.operatorControlUntil
	return b.operatorSnapshotLocked(e, now, true), nil
}

// TakeOperatorTab interrupts the observed agent turn after confirming the
// exact operator-visible control identifier.
func (b *Broker) TakeOperatorTab(owner, id, expectedControlID string) (OperatorTab, error) {
	e, err := b.operatorEntry(owner, id)
	if err != nil {
		return OperatorTab{}, err
	}
	if err := b.lockStreamEntry(e); err != nil {
		if errors.Is(err, ErrSessionNotOwned) {
			return OperatorTab{}, browsertargets.ErrNotFound
		}
		return OperatorTab{}, err
	}
	defer e.opMu.Unlock()
	now := time.Now()
	if !activeTabPreview(e) {
		return OperatorTab{}, browsertargets.ErrOffline
	}
	if !b.operatorCanControlLocked(e) {
		return OperatorTab{}, sessionpermission.ErrDenied
	}
	if expectedControlID == "" || e.operatorControlID == "" || !subtleToken(e.operatorControlID, expectedControlID) {
		return OperatorTab{}, browsertargets.ErrLease
	}
	if (e.operatorToken != "" && now.Before(e.operatorControlUntil)) || now.Before(e.humanControlUntil) {
		return OperatorTab{}, browsertargets.ErrClaimed
	}
	e.operatorControlID = uuid.NewString()
	e.operatorActivity.Reset()
	e.operatorToken = uuid.NewString()
	e.operatorControlUntil = now.Add(operatorControlLease)
	e.humanControlUntil = e.operatorControlUntil
	return b.operatorSnapshotLocked(e, now, true), nil
}

// ReleaseOperatorTab ends only the caller's matching human control lease.
func (b *Broker) ReleaseOperatorTab(owner, id, token string) error {
	e, err := b.operatorEntry(owner, id)
	if err != nil {
		return err
	}
	if err := b.lockStreamEntry(e); err != nil {
		if errors.Is(err, ErrSessionNotOwned) {
			return browsertargets.ErrNotFound
		}
		return err
	}
	defer e.opMu.Unlock()
	now := time.Now()
	if !b.operatorHoldsLocked(e, token, now) {
		return browsertargets.ErrLease
	}
	deadline := e.operatorControlUntil
	e.operatorToken = ""
	e.operatorControlUntil = time.Time{}
	e.operatorControlID = uuid.NewString()
	if e.humanControlUntil.Equal(deadline) || !e.humanControlUntil.After(now) {
		e.humanControlUntil = time.Time{}
	}
	return nil
}

func (b *Broker) applyOperatorTabAction(ctx context.Context, e *entry, in TabInput, deadline time.Time) (string, error) {
	action, err := in.action(&e.tabViewport, e.profile.AllowsURL)
	if err != nil {
		var driverErr *driver.Error
		if errors.As(err, &driverErr) {
			return "", browsertargets.ErrViewportChanged
		}
		return "", err
	}
	actCtx, cancel := context.WithDeadline(WithBrowserAgentCredentials(ctx, e.identityToken, e.grantReceipt), deadline)
	defer cancel()
	actCtx, stop := context.WithTimeout(actCtx, 8*time.Second)
	defer stop()
	url, err := e.attachedTab.CurrentURL(actCtx)
	if err != nil || url != e.tabInputURL || !e.profile.AllowsURL(url) {
		return "", browsertargets.ErrViewportChanged
	}
	kind := "input"
	if action.Type == "navigate" || action.Type == "history" {
		kind = "navigate"
	}
	if err := b.authorize(actCtx, e, sessionpermission.ActionRequest{Kind: kind, CurrentURL: url, TargetURL: action.URL}); err != nil {
		return "", err
	}
	if !activeTabPreview(e) || actCtx.Err() != nil {
		return "", sessionpermission.ErrDenied
	}
	if err := e.attachedTab.Act(actCtx, action); err != nil {
		return "", err
	}
	category := "type"
	switch in.Type {
	case "navigate", "history":
		category = "navigate"
	case "pointer":
		if in.Action == "click" || in.Action == "drag" {
			category = "click"
		}
	case "wheel":
		category = "scroll"
	}
	b.addEvidenceBytes(e, 0)
	_ = b.recordActionEvidence(actCtx, e, category, "completed")
	if action.Type == "navigate" {
		e.tabURL = action.URL
		return action.URL, nil
	}
	if action.Type == "history" {
		e.tabInputSource = ""
		if next, err := e.attachedTab.CurrentURL(actCtx); err == nil && next != "" {
			e.tabURL = next
			return next, nil
		}
		return e.tabURL, nil
	}
	return url, nil
}

// OperatorTabInput applies one typed input event under the operator's lease.
func (b *Broker) OperatorTabInput(ctx context.Context, owner, id, token string, in TabInput) error {
	e, err := b.operatorEntry(owner, id)
	if err != nil {
		return err
	}
	e.inputPending.Add(1)
	defer e.inputPending.Add(-1)
	if err := b.lockStreamEntry(e); err != nil {
		if errors.Is(err, ErrSessionNotOwned) {
			return browsertargets.ErrNotFound
		}
		return err
	}
	defer e.opMu.Unlock()
	now := time.Now()
	if !b.operatorHoldsLocked(e, token, now) {
		return browsertargets.ErrLease
	}
	if !b.operatorCanControlLocked(e) {
		return sessionpermission.ErrDenied
	}
	if !activeTabPreview(e) {
		return browsertargets.ErrOffline
	}
	_, err = b.applyOperatorTabAction(ctx, e, in, e.operatorControlUntil)
	return err
}

// NavigateOperatorTab changes the selected tab address or history under the
// operator's lease without requiring the caller to know the current revision.
func (b *Broker) NavigateOperatorTab(ctx context.Context, owner, id, token, address string, operation driver.HistoryNavigation, entryID string) (string, error) {
	var current string
	err := b.withOperatorNavigation(owner, id, token, func(e *entry) error {
		in := TabInput{Source: e.tabInputSource, EntryID: entryID}
		if operation != "" {
			in.Type, in.Operation = "history", string(operation)
		} else {
			in.Type, in.URL = "navigate", address
		}
		var err error
		current, err = b.applyOperatorTabAction(ctx, e, in, e.operatorControlUntil)
		return err
	})
	return current, err
}

func (b *Broker) withOperatorNavigation(owner, id, token string, run func(*entry) error) error {
	e, err := b.operatorEntry(owner, id)
	if err != nil {
		return err
	}
	e.inputPending.Add(1)
	defer e.inputPending.Add(-1)
	if err := b.lockStreamEntry(e); err != nil {
		if errors.Is(err, ErrSessionNotOwned) {
			return browsertargets.ErrNotFound
		}
		return err
	}
	defer e.opMu.Unlock()
	now := time.Now()
	if !b.operatorHoldsLocked(e, token, now) {
		return browsertargets.ErrLease
	}
	if !b.operatorCanControlLocked(e) {
		return sessionpermission.ErrDenied
	}
	if !activeTabPreview(e) {
		return browsertargets.ErrOffline
	}
	if e.tabInputSource == "" {
		return browsertargets.ErrViewportChanged
	}
	return run(e)
}

// CloseOperatorTab ends the operator's tab session. A dedicated agent tab is
// also closed in Chrome; a person's own selected tab only stops sharing.
// Ending a local share is always safe for its human owner and does not depend
// on the agent run still being active.
func (b *Broker) CloseOperatorTab(ctx context.Context, owner, id string) error {
	e, err := b.operatorEntry(owner, id)
	if err != nil {
		return err
	}
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return b.closeSelectedTabEntry(closeCtx, e, false)
}
