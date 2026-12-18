// Responsibility: lease the in-app browser pane to one run and verify its return receipt.
package orchestration

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
)

const (
	BrowserPaneControlLeaseTTL  = 5 * time.Minute
	maxBrowserPaneControlLeases = 1024
)

// BrowserPaneControlBinding is the full server-side identity for one human
// control yield. Device Control separately binds the stream receipt to its immutable lease.
type BrowserPaneControlBinding struct {
	RunID               uuid.UUID
	AttachedLeaseID     string
	OwnerSubject        string
	WebConsoleSessionID string
	ThreadID            string
	BrowserSessionID    string
	GrantReceipt        string
	ProfileID           string
}

type BrowserPaneControlYield struct {
	Reused    bool
	Receipt   string
	ExpiresAt time.Time
}

type browserPaneControlLease struct {
	binding                BrowserPaneControlBinding
	tokenHash              [sha256.Size]byte
	token                  string
	awaitKey               string
	expires                time.Time
	confirmed              bool
	closedAt               time.Time
	parkedLifecycleVersion int64
}

// BrowserPaneParked identifies the one parked state that still has an
// active human browser session. Other waiters must stay out of discovery.
func BrowserPaneParked(run *domain.Run, now time.Time) bool {
	return run != nil && run.Status == domain.RunStatusParked && run.ExecutionMode.Normalized() == domain.ExecutionModeInteractive &&
		run.AwaitHandle != nil && run.AwaitHandle.Producer == ProducerBrowserPaneControl &&
		run.AwaitHandle.Deadline != nil && run.AwaitHandle.Deadline.After(now)
}

func (o *Orchestrator) hasParkedBrowserPane(run *domain.Run) bool {
	if !BrowserPaneParked(run, o.now()) {
		return false
	}
	o.browserPaneControlMu.Lock()
	defer o.browserPaneControlMu.Unlock()
	lease := o.browserPaneControls[run.ID]
	return lease != nil && lease.confirmed && lease.awaitKey == run.AwaitHandle.Key && lease.closedAt.IsZero() && lease.expires.After(o.now())
}

// CurrentBrowserPaneControl is a read-only check. A reconnect may resume the
// exact confirmed lease, never acquire or lengthen one on a user's behalf.
func (o *Orchestrator) CurrentBrowserPaneControl(binding BrowserPaneControlBinding) (BrowserPaneControlYield, bool) {
	if o == nil || validateBrowserPaneControlBinding(binding) != nil {
		return BrowserPaneControlYield{}, false
	}
	o.browserPaneControlMu.Lock()
	defer o.browserPaneControlMu.Unlock()
	current := o.browserPaneControls[binding.RunID]
	if current == nil || !current.closedAt.IsZero() || !current.expires.After(o.now()) ||
		!sameBrowserPaneControlBinding(current.binding, binding) ||
		!current.confirmed {
		return BrowserPaneControlYield{}, false
	}
	return BrowserPaneControlYield{Reused: true, Receipt: current.token, ExpiresAt: current.expires}, true
}

func (o *Orchestrator) YieldBrowserPaneControl(ctx context.Context, binding BrowserPaneControlBinding) (BrowserPaneControlYield, error) {
	if o == nil || o.runs == nil {
		return BrowserPaneControlYield{}, errors.New("Agent Manager browser control owner unavailable")
	}
	if err := validateBrowserPaneControlBinding(binding); err != nil {
		return BrowserPaneControlYield{}, err
	}
	o.browserPaneControlMu.Lock()
	defer o.browserPaneControlMu.Unlock()
	o.pruneBrowserPaneControlsLocked()
	if binding.AttachedLeaseID != "" {
		return o.yieldAttachedBrowserLocked(ctx, binding)
	}
	if current := o.browserPaneControls[binding.RunID]; current != nil {
		if !sameBrowserPaneControlBinding(current.binding, binding) {
			return BrowserPaneControlYield{}, errors.New("another browser pane controls this run")
		}
		run, err := o.runs.Get(ctx, binding.RunID)
		if err != nil || run == nil {
			return BrowserPaneControlYield{}, errors.New("browser control run is unavailable")
		}
		if current.closedAt.IsZero() && current.expires.After(o.now()) && run.Status == domain.RunStatusParked && run.AwaitHandle != nil && run.AwaitHandle.Producer == ProducerBrowserPaneControl && run.AwaitHandle.Key == current.awaitKey {
			return BrowserPaneControlYield{Reused: true, Receipt: current.token, ExpiresAt: current.expires}, nil
		}
		if current.closedAt.IsZero() {
			return BrowserPaneControlYield{}, errors.New("browser pane control yield expired or changed; wait for Agent Manager to recover the run")
		}
		if run.Status == domain.RunStatusRunning && run.SessionID == binding.ThreadID {
			delete(o.browserPaneControls, binding.RunID)
		} else {
			return BrowserPaneControlYield{}, errors.New("prior browser control yield has not returned to the same active run")
		}
	}
	if len(o.browserPaneControls) >= maxBrowserPaneControlLeases {
		return BrowserPaneControlYield{}, errors.New("browser control lease capacity reached")
	}
	run, err := o.GetRun(ctx, binding.RunID)
	if err != nil || run == nil || run.ID != binding.RunID || run.Status != domain.RunStatusRunning || run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive ||
		run.OwnerSubject != binding.OwnerSubject || run.WebConsoleSessionID != binding.WebConsoleSessionID || run.SessionID != binding.ThreadID || run.ResolvedConfig == nil || run.ResolvedConfig.Features.BrowserCapability == nil {
		return BrowserPaneControlYield{}, errors.New("active interactive run does not match the human browser control binding")
	}
	capability := run.ResolvedConfig.Features.BrowserCapability
	if !capability.Enabled || !capability.Permissions.View || !capability.Permissions.Control ||
		strings.TrimSpace(capability.Permissions.ProfileID) != binding.ProfileID ||
		subtle.ConstantTimeCompare([]byte(capability.GrantReceipt), []byte(binding.GrantReceipt)) != 1 ||
		(run.ApprovalState != "" && run.ApprovalState != domain.ApprovalStateNone) {
		return BrowserPaneControlYield{}, errors.New("persisted browser permission or approval state refuses control")
	}
	if o.awaitRegistry == nil || !o.awaitRegistry.SupportsProducer(ProducerBrowserPaneControl) {
		return BrowserPaneControlYield{}, errors.New("browser pane control recovery waiter unavailable")
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return BrowserPaneControlYield{}, fmt.Errorf("create browser pane control receipt: %w", err)
	}
	key := uuid.NewString()
	deadline := o.now().Add(BrowserPaneControlLeaseTTL)
	barrier, err := o.prepareParkedTurnEnd(run)
	if err != nil {
		return BrowserPaneControlYield{}, err
	}
	parked, err := o.parkRun(ctx, ParkRunInput{RunID: binding.RunID, Producer: ProducerBrowserPaneControl, Key: key, Deadline: &deadline}, false)
	if err != nil && (parked == nil || parked.Status != domain.RunStatusParked || parked.AwaitHandle == nil || parked.AwaitHandle.Producer != ProducerBrowserPaneControl || parked.AwaitHandle.Key != key) {
		o.failParkedTurnEnd(binding.RunID, barrier, err)
		return BrowserPaneControlYield{}, err
	}
	if parked == nil || parked.Status != domain.RunStatusParked || parked.AwaitHandle == nil || parked.AwaitHandle.Key != key {
		o.failParkedTurnEnd(binding.RunID, barrier, errors.New("park transition did not persist the browser control handle"))
		return BrowserPaneControlYield{}, errors.New("browser control run yield failed")
	}
	o.endParkedTurn(parked, barrier)
	if o.awaitRegistry != nil {
		o.awaitRegistry.Register(parked.ID, parked.AwaitHandle)
	}
	if err := o.awaitParkedTurnEnd(ctx, binding.RunID); err != nil {
		return BrowserPaneControlYield{}, fmt.Errorf("Agent Manager could not confirm the agent turn stopped before browser control: %w", err)
	}
	return o.recordBrowserLeaseLocked(binding, secret, key, deadline, parked.LifecycleVersion), err
}

// Attached processes keep running. Device Control excludes agent commands while the
// human holds the stream. Revalidate the process lease even on exact retries.
func (o *Orchestrator) verifyAttachedBrowser(ctx context.Context, b BrowserPaneControlBinding) error {
	run, err := o.GetBrowserRun(ctx, b.RunID)
	if err != nil || run == nil || run.ID != b.RunID || run.ExecutionMode != domain.ExecutionModeAttached || run.Status != domain.RunStatusRunning ||
		run.HarnessSessionID != b.AttachedLeaseID || run.WebConsoleSessionID != b.WebConsoleSessionID || (run.OwnerSubject != "" && run.OwnerSubject != b.OwnerSubject) ||
		run.ResolvedConfig == nil || (run.ApprovalState != "" && run.ApprovalState != domain.ApprovalStateNone) {
		return errors.New("attached browser lease changed")
	}
	cap := run.ResolvedConfig.Features.BrowserCapability
	if cap == nil || !cap.Enabled || !cap.Permissions.View || !cap.Permissions.Control || cap.Permissions.ProfileID != b.ProfileID || subtle.ConstantTimeCompare([]byte(cap.GrantReceipt), []byte(b.GrantReceipt)) != 1 {
		return errors.New("attached browser grant changed")
	}
	return nil
}

// ConfirmBrowserPaneControl pins the yield to the first Device Control stream deadline.
// A concurrent retry must never deliver a stream that outlives that deadline.
func (o *Orchestrator) ConfirmBrowserPaneControl(b BrowserPaneControlBinding, receipt string, expires time.Time) error {
	o.browserPaneControlMu.Lock()
	defer o.browserPaneControlMu.Unlock()
	lease := o.browserPaneControls[b.RunID]
	if lease == nil || !lease.closedAt.IsZero() ||
		!sameBrowserPaneControlBinding(lease.binding, b) || !validBrowserPaneControlReceipt(lease, receipt) ||
		!expires.After(o.now()) || expires.After(lease.expires) {
		return errors.New("browser control receipt no longer matches yield")
	}
	if lease.confirmed && !lease.expires.Equal(expires) {
		return errors.New("browser control reconnect changed the original deadline")
	}
	if !lease.confirmed {
		lease.expires = expires
		lease.confirmed = true
	}
	return nil
}

func (o *Orchestrator) yieldAttachedBrowserLocked(ctx context.Context, b BrowserPaneControlBinding) (BrowserPaneControlYield, error) {
	if err := o.verifyAttachedBrowser(ctx, b); err != nil {
		return BrowserPaneControlYield{}, err
	}
	if current := o.browserPaneControls[b.RunID]; current != nil {
		if current.closedAt.IsZero() {
			if !current.confirmed || !sameBrowserPaneControlBinding(current.binding, b) || !current.expires.After(o.now()) {
				return BrowserPaneControlYield{}, errors.New("another browser pane controls this run")
			}
			return BrowserPaneControlYield{Reused: true, Receipt: current.token, ExpiresAt: current.expires}, nil
		}
	} else if len(o.browserPaneControls) >= maxBrowserPaneControlLeases {
		return BrowserPaneControlYield{}, errors.New("browser control lease capacity reached")
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return BrowserPaneControlYield{}, err
	}
	return o.recordBrowserLeaseLocked(b, secret, "", o.now().Add(BrowserPaneControlLeaseTTL), 0), nil
}

func (o *Orchestrator) recordBrowserLeaseLocked(binding BrowserPaneControlBinding, secret []byte, key string, deadline time.Time, version int64) BrowserPaneControlYield {
	hash := sha256.Sum256(secret)
	if o.browserPaneControls == nil {
		o.browserPaneControls = make(map[uuid.UUID]*browserPaneControlLease)
	}
	lease := &browserPaneControlLease{binding: binding, tokenHash: hash, token: base64.RawURLEncoding.EncodeToString(secret), awaitKey: key, expires: deadline, parkedLifecycleVersion: version}
	o.browserPaneControls[binding.RunID] = lease
	return BrowserPaneControlYield{Receipt: lease.token, ExpiresAt: deadline}
}

func (o *Orchestrator) ReturnBrowserPaneControl(ctx context.Context, binding BrowserPaneControlBinding, receipt string) error {
	if o == nil || o.runs == nil || validateBrowserPaneControlBinding(binding) != nil {
		return errors.New("Agent Manager browser control return binding unavailable")
	}
	o.browserPaneControlMu.Lock()
	defer o.browserPaneControlMu.Unlock()
	lease := o.browserPaneControls[binding.RunID]
	if lease == nil || !sameBrowserPaneControlBinding(lease.binding, binding) || !validBrowserPaneControlReceipt(lease, receipt) {
		return errors.New("browser control return receipt does not match the active human and run binding")
	}
	if binding.AttachedLeaseID != "" {
		if !lease.expires.After(o.now()) {
			return errors.New("attached browser control expired")
		}
		if err := o.verifyAttachedBrowser(ctx, binding); err != nil {
			return err
		}
		if lease.closedAt.IsZero() {
			lease.closedAt = o.now()
		}
		return nil
	}
	run, err := o.runs.Get(ctx, binding.RunID)
	if err != nil || run == nil {
		return errors.New("browser control return run unavailable")
	}
	if !lease.closedAt.IsZero() && run.Status == domain.RunStatusRunning && run.SessionID == binding.ThreadID && run.LifecycleVersion > lease.parkedLifecycleVersion {
		return nil // exact retry after the wake committed but its response was lost
	}
	if !lease.expires.After(o.now()) || run.Status != domain.RunStatusParked || run.AwaitHandle == nil || run.AwaitHandle.Producer != ProducerBrowserPaneControl || run.AwaitHandle.Key != lease.awaitKey ||
		run.OwnerSubject != binding.OwnerSubject || run.WebConsoleSessionID != binding.WebConsoleSessionID || run.SessionID != binding.ThreadID {
		return errors.New("browser control yield expired or no longer owns this parked run")
	}
	var capability *browsercapability.Capability
	if run.ResolvedConfig != nil {
		capability = run.ResolvedConfig.Features.BrowserCapability
	}
	if capability == nil || !capability.Enabled || !capability.Permissions.Control || strings.TrimSpace(capability.Permissions.ProfileID) != binding.ProfileID || subtle.ConstantTimeCompare([]byte(capability.GrantReceipt), []byte(binding.GrantReceipt)) != 1 || (run.ApprovalState != "" && run.ApprovalState != domain.ApprovalStateNone) {
		return errors.New("browser control permission changed before hand-back")
	}
	result := "The human released browser control. Continue the same authorized run and browser session."
	if _, err := o.WakeRun(ctx, WakeRunInput{RunID: binding.RunID, Result: result}); err != nil {
		return fmt.Errorf("resume exact browser run after control release: %w", err)
	}
	lease.closedAt = o.now()
	return nil
}

func (o *Orchestrator) pruneBrowserPaneControlsLocked() {
	if o.browserPaneControls == nil {
		return
	}
	now := o.now()
	for id, lease := range o.browserPaneControls {
		if lease == nil || !lease.expires.After(now) && (lease.closedAt.IsZero() || now.Sub(lease.closedAt) > time.Minute) {
			delete(o.browserPaneControls, id)
		}
	}
}

func validateBrowserPaneControlBinding(b BrowserPaneControlBinding) error {
	if b.RunID == uuid.Nil || strings.TrimSpace(b.OwnerSubject) == "" || strings.TrimSpace(b.WebConsoleSessionID) == "" || strings.TrimSpace(b.ThreadID) == "" || strings.TrimSpace(b.BrowserSessionID) == "" || strings.TrimSpace(b.GrantReceipt) == "" || strings.TrimSpace(b.ProfileID) == "" {
		return errors.New("browser control binding is incomplete")
	}
	return nil
}

func sameBrowserPaneControlBinding(a, b BrowserPaneControlBinding) bool {
	return a.AttachedLeaseID == b.AttachedLeaseID && a.RunID == b.RunID && a.OwnerSubject == b.OwnerSubject && a.WebConsoleSessionID == b.WebConsoleSessionID && a.ThreadID == b.ThreadID && a.BrowserSessionID == b.BrowserSessionID && a.ProfileID == b.ProfileID && subtle.ConstantTimeCompare([]byte(a.GrantReceipt), []byte(b.GrantReceipt)) == 1
}

func validBrowserPaneControlReceipt(lease *browserPaneControlLease, receipt string) bool {
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(receipt))
	if err != nil || len(secret) != 32 {
		return false
	}
	hash := sha256.Sum256(secret)
	return subtle.ConstantTimeCompare(hash[:], lease.tokenHash[:]) == 1
}
