package control

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

var errWebViewStale = errors.New("WebView no longer matches the approved app, renderer or device lease")

// SetWebViewEngine is called before publishing the host or guest controller.
func (s *Service) SetWebViewEngine(owner *engine.AndroidWebViewEngine) { s.webViews = owner }

// ClaimWebView consumes the attachment from a delivery workflow. The public
// lease ID is a correlation field, never authorization on its own.
func (s *Service) ClaimWebView(ctx context.Context, target driver.AppTarget, v driver.ValidationContext) (engine.WebViewLease, error) {
	return s.claimWebView(ctx, target, v, nil)
}

// Only a typed native step may reuse its enclosing, already registered
// operation. Concurrent workflow sessions must acquire their own fence.
func (s *Service) claimWebView(ctx context.Context, target driver.AppTarget, v driver.ValidationContext, parent *Session) (engine.WebViewLease, error) {
	var empty engine.WebViewLease
	s.mu.Lock()
	a, ok := s.webViewAttachments[target.TargetID]
	s.mu.Unlock()
	if !ok || a.phase != "active" || a.inFlight || a.consumed || a.leaseID != v.IsolationLeaseID || target.TargetID != v.TargetID || a.endpoint.RendererID == "" || target.RendererID != a.endpoint.RendererID || a.endpoint.RendererURL == "" || target.RendererURL != a.endpoint.RendererURL || target.CDPEndpoint != "" {
		return empty, errWebViewStale
	}
	checker, ok := a.detacher.(strategy.WebViewValidator)
	if !ok {
		return empty, errWebViewStale
	}
	s.sessionMu.Lock()
	held, ok := s.sessions[a.leaseID]
	_, _, active := s.operationLeaseLocked(ctx, held, a.deviceID)
	busy := s.activeCancels[a.leaseID] != nil
	s.sessionMu.Unlock()
	if !ok || !active || held.ObservationOnly || held.Actor != a.actor || isDeviceTargetActor(held.Actor) || parent != nil && (!busy || parent.ID != held.ID || parent.Verifier != held.Verifier) {
		return empty, errWebViewStale
	}
	finish := func() {}
	if parent == nil {
		var err error
		ctx, finish, err = s.registerSessionOperation(ctx, held, a.deviceID, 5*time.Minute)
		if err != nil {
			return empty, err
		}
	}
	unlock, err := s.lockWebViewAttach(ctx, a.deviceID)
	if err != nil {
		finish()
		return empty, err
	}
	s.mu.Lock()
	item, ok := s.webViewAttachments[target.TargetID]
	if !ok || item.phase != "active" || item.inFlight || item.consumed || item.endpoint != a.endpoint {
		s.mu.Unlock()
		unlock()
		finish()
		return empty, errWebViewStale
	}
	if item.expiry != nil {
		item.expiry.Stop()
		item.expiry = nil
	}
	item.inFlight, item.consumed = true, true
	s.webViewAttachments[target.TargetID] = item
	s.mu.Unlock()
	unlock()
	live, cancel := context.WithCancel(ctx)
	var once sync.Once
	var releaseErr error
	release := func(cleanup context.Context) error {
		once.Do(func() {
			cancel()
			defer finish()
			s.setWebViewAttachmentInFlight(target.TargetID, false)
			_, releaseErr = s.DetachWebView(cleanup, a.deviceID, a.actor, target.TargetID)
		})
		return releaseErr
	}
	check := func(call context.Context) error {
		if err := live.Err(); err != nil {
			return err
		}
		if err := call.Err(); err != nil {
			return err
		}
		s.sessionMu.Lock()
		_, _, heldNow := s.operationLeaseLocked(live, held, a.deviceID)
		s.sessionMu.Unlock()
		if !heldNow {
			return errWebViewStale
		}
		if err := s.checkLeaseAttachment(call, held); err != nil {
			return err
		}
		if err := checker.ValidateWebView(call, a.endpoint); err != nil {
			return errWebViewStale
		}
		return live.Err()
	}
	return engine.WebViewLease{Context: live, Endpoint: a.endpoint.CDPEndpoint, Check: check, Release: release}, nil
}

// retirePendingWebView only owns the hand-off gap between attachment and
// claiming. Active execution drains under its registered operation instead.
func (s *Service) retirePendingWebView(ctx context.Context, leaseID string) {
	s.mu.Lock()
	var pending ownedWebViewAttachment
	for id, a := range s.webViewAttachments {
		if a.leaseID == leaseID && a.phase == "active" && !a.inFlight && !a.consumed {
			a.consumed = true
			s.webViewAttachments[id] = a
			pending = a
			break
		}
	}
	s.mu.Unlock()
	if pending.endpoint.AttachmentID == "" {
		return
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = s.DetachWebView(cleanup, pending.deviceID, pending.actor, pending.endpoint.AttachmentID)
}
