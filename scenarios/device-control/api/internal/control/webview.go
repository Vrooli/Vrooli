package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// AttachWebView is the lease-scoped device verb used by Android WebView
// automation. The strategy owns socket discovery and forwarding; the control
// service owns identity, authorization, and auditability.
func (s *Service) AttachWebView(ctx context.Context, deviceID, actor, leaseToken, packageName string, requestedTransport ...string) (WebViewAttachment, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	actor = strings.TrimSpace(actor)
	if strings.TrimSpace(leaseToken) == "" {
		return WebViewAttachment{}, fmt.Errorf("webview attach requires a held device lease")
	}
	session, err := s.sessionForLease(ctx, deviceID, leaseToken)
	if err != nil {
		return WebViewAttachment{}, err
	}
	if session.Actor != strings.TrimSpace(actor) {
		return WebViewAttachment{}, fmt.Errorf("lease is owned by another actor")
	}
	if isDeviceTargetActor(session.Actor) || !androidPackageName.MatchString(packageName) || len(packageName) > 255 {
		return WebViewAttachment{}, errWebViewStale
	}
	transport := ""
	if len(requestedTransport) > 0 {
		transport = strings.TrimSpace(requestedTransport[0])
	}
	if transport == "" {
		if record, found := s.devices.Get(deviceID); found {
			transport = record.Transport
		}
		if transport == "" {
			transport = "usb"
		}
	}
	var routeErr error
	transport, routeErr = s.requireCurrentEffectRoute(deviceID, transport)
	if routeErr != nil {
		return WebViewAttachment{}, routeErr
	}
	strat, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		return WebViewAttachment{}, fmt.Errorf("device %q is unavailable for WebView attach", deviceID)
	}
	controller, ok := strat.(strategy.WebViewController)
	if !ok {
		return WebViewAttachment{}, fmt.Errorf("strategy %q cannot prepare, inspect and release a WebView attachment", strat.ID())
	}
	opCtx, finish, err := s.registerSessionOperation(ctx, session, deviceID, 30*time.Second)
	if err != nil {
		return WebViewAttachment{}, err
	}
	defer finish()
	if reader, ok := controller.(strategy.StateReader); ok {
		state, err := reader.ReadState(opCtx)
		if err != nil || state.LockState != "unlocked" || state.ScreenState != "on" || state.ForegroundPackage != packageName {
			return WebViewAttachment{}, errWebViewStale
		}
	}
	endpoint, err := s.openWebView(opCtx, controller, deviceID, session, transport, packageName)
	if err != nil {
		return endpoint, err
	}
	// The independent workflow must claim this once before the device lease
	// ends. A lost HTTP response must not strand a debug forward.
	s.mu.Lock()
	if a, ok := s.webViewAttachments[endpoint.AttachmentID]; ok && !a.inFlight && !a.consumed {
		a.expiry = time.AfterFunc(time.Until(session.ExpiresAt), func() { s.retirePendingWebView(context.WithoutCancel(ctx), session.ID) })
		s.webViewAttachments[endpoint.AttachmentID] = a
	}
	s.mu.Unlock()
	if opCtx.Err() != nil {
		s.retirePendingWebView(context.WithoutCancel(ctx), session.ID)
		return WebViewAttachment{}, errWebViewStale
	}
	return endpoint, nil
}

// openWebView is shared by the standalone operation and native flows that
// already own an exclusive operation on this lease.
func (s *Service) openWebView(ctx context.Context, controller strategy.WebViewController, deviceID string, session Session, transport, packageName string) (WebViewAttachment, error) {
	if s.db == nil && !s.isolatedAndroid {
		return WebViewAttachment{}, errors.New("WebView attach requires a durable cleanup journal")
	}
	unlockAttach, err := s.lockWebViewAttach(ctx, deviceID)
	if err != nil {
		return WebViewAttachment{}, err
	}
	defer unlockAttach()
	brokerRecord, err := s.readWebViewBrokerRecord(deviceID)
	if err != nil {
		return WebViewAttachment{}, err
	}
	if brokerRecord == nil {
		brokerRecord, err = s.adoptLocalWebViewRecord(deviceID)
		if err != nil {
			return WebViewAttachment{}, err
		}
	}
	if brokerRecord != nil {
		if err := s.installWebViewBrokerRecord(brokerRecord); err != nil {
			return WebViewAttachment{}, err
		}
		return WebViewAttachment{}, fmt.Errorf("device %q has an outstanding brokered WebView attachment %s in phase %s; recover or detach it first", deviceID, brokerRecord.AttachmentID, brokerRecord.Phase)
	}
	if s.hasWebViewAttachment(deviceID) {
		return WebViewAttachment{}, fmt.Errorf("device %q already has an attached WebView awaiting detach", deviceID)
	}
	return s.attachWebView(ctx, controller, deviceID, session, transport, packageName)
}

type WebViewAttachmentRecoveryError struct {
	AttachmentID string
	Err          error
}

func (e *WebViewAttachmentRecoveryError) Error() string {
	return fmt.Sprintf("WebView attach failed and cleanup remains pending for attachment %s: %v", e.AttachmentID, e.Err)
}

func (e *WebViewAttachmentRecoveryError) Unwrap() error { return e.Err }

func (s *Service) attachWebView(ctx context.Context, controller strategy.WebViewController, deviceID string, session Session, transport, packageName string) (WebViewAttachment, error) {
	actor := session.Actor
	startedAt := time.Now()
	// Attaching never launches or foregrounds an app. An explicit native
	// launch step must precede this operation when the app is not running.
	prepared, err := controller.PrepareWebViewAttach(ctx, packageName)
	if err != nil {
		details := map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "failure_stage": webViewFailureStage(err)}
		s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", details)
		return WebViewAttachment{}, err
	}
	strategyID, serial := controller.ID(), ""
	if record, found := s.devices.Get(deviceID); found {
		serial = record.Serial
		if record.StrategyID != "" && strings.EqualFold(transport, record.Transport) {
			strategyID = record.StrategyID
		}
	}
	owned := ownedWebViewAttachment{endpoint: prepared, detacher: controller, deviceID: deviceID, actor: actor, leaseID: session.ID, transport: transport, strategyID: strategyID, serial: serial, phase: "prepared"}
	endpoint, err := s.registerWebViewAttachment(ctx, owned)
	if err != nil {
		// No forward exists before the durable prepare record is committed.
		s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "failure_stage": "journal_prepare"})
		return WebViewAttachment{}, fmt.Errorf("persist prepared WebView cleanup record: %w", err)
	}
	owned.endpoint = endpoint
	if err := s.writeWebViewBrokerRecord(owned); err != nil {
		cleanupErr := s.discardWebViewAttachmentBeforeForward(context.Background(), endpoint.AttachmentID)
		clearErr := s.clearWebViewBrokerRecord(deviceID, endpoint.AttachmentID)
		joined := errors.Join(fmt.Errorf("persist cross-variant WebView owner record: %w", err), cleanupErr, clearErr)
		return WebViewAttachment{}, joined
	}
	owned.phase = "activating"
	if err := s.writeWebViewBrokerRecord(owned); err != nil {
		cleanupErr := s.discardWebViewAttachmentBeforeForward(context.Background(), endpoint.AttachmentID)
		clearErr := s.clearWebViewBrokerRecord(deviceID, endpoint.AttachmentID)
		joined := errors.Join(fmt.Errorf("persist cross-variant WebView activation boundary: %w", err), cleanupErr, clearErr)
		return WebViewAttachment{}, joined
	}
	if err := s.markWebViewAttachmentActivating(ctx, endpoint.AttachmentID); err != nil {
		cleanupErr := s.discardWebViewAttachmentBeforeForward(context.Background(), endpoint.AttachmentID)
		clearErr := s.clearWebViewBrokerRecord(deviceID, endpoint.AttachmentID)
		joined := errors.Join(fmt.Errorf("persist WebView activation boundary: %w", err), cleanupErr, clearErr)
		s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"failure_stage": "activation_journal", "cleanup_pending": fmt.Sprint(cleanupErr != nil)})
		if cleanupErr != nil {
			return endpoint, &WebViewAttachmentRecoveryError{AttachmentID: endpoint.AttachmentID, Err: joined}
		}
		return WebViewAttachment{}, joined
	}
	completed, activateErr := controller.ActivateWebViewAttach(ctx, endpoint)
	if activateErr == nil && (completed.Package != endpoint.Package || completed.Socket != endpoint.Socket || completed.CDPEndpoint != endpoint.CDPEndpoint || completed.Transport != endpoint.Transport) {
		activateErr = fmt.Errorf("WebView activation changed its journaled package/socket/endpoint identity")
	}
	if activateErr != nil {
		if webViewFailureStage(activateErr) == strategy.WebViewStageForwardPreflight {
			owned.phase = "ownership_conflict"
			brokerErr := s.writeWebViewBrokerRecord(owned)
			discardErr := s.discardWebViewAttachmentBeforeForward(ctx, endpoint.AttachmentID)
			if discardErr == nil {
				brokerErr = errors.Join(brokerErr, s.clearWebViewBrokerRecord(deviceID, endpoint.AttachmentID))
			}
			joined := errors.Join(activateErr, brokerErr, discardErr)
			s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "failure_stage": webViewFailureStage(activateErr), "cleanup_pending": fmt.Sprint(discardErr != nil)})
			if discardErr != nil {
				return endpoint, &WebViewAttachmentRecoveryError{AttachmentID: endpoint.AttachmentID, Err: joined}
			}
			return WebViewAttachment{}, activateErr
		}
		if webViewFailureStage(activateErr) == strategy.WebViewStageForwardReadback {
			// Readback cannot prove whether a mapping observed after a failed
			// command was created by this operation or raced in from another ADB
			// client. Retain the activating journal and require owner reconciliation.
			s.setWebViewAttachmentInFlight(endpoint.AttachmentID, false)
			s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "failure_stage": webViewFailureStage(activateErr), "cleanup_pending": "true"})
			return endpoint, &WebViewAttachmentRecoveryError{AttachmentID: endpoint.AttachmentID, Err: activateErr}
		}
		s.setWebViewAttachmentPhaseInMemory(endpoint.AttachmentID, "active")
		s.setWebViewAttachmentInFlight(endpoint.AttachmentID, false)
		owned.phase = "active"
		brokerErr := s.writeWebViewBrokerRecord(owned)
		if brokerErr != nil {
			joined := errors.Join(activateErr, fmt.Errorf("retain uncertain cross-variant WebView owner record: %w", brokerErr))
			return endpoint, &WebViewAttachmentRecoveryError{AttachmentID: endpoint.AttachmentID, Err: joined}
		}
		_, cleanupErr := s.detachWebViewWithDeviceLock(context.Background(), deviceID, actor, endpoint.AttachmentID)
		joined := errors.Join(activateErr, cleanupErr)
		s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "failure_stage": webViewFailureStage(activateErr), "cleanup_pending": fmt.Sprint(cleanupErr != nil)})
		if cleanupErr != nil {
			return endpoint, &WebViewAttachmentRecoveryError{AttachmentID: endpoint.AttachmentID, Err: joined}
		}
		return WebViewAttachment{}, activateErr
	}
	completed.AttachmentID = endpoint.AttachmentID
	owned.endpoint = completed
	owned.phase = "active"
	if err := s.updateWebViewAttachment(ctx, owned); err != nil {
		s.setWebViewAttachmentInFlight(endpoint.AttachmentID, false)
		return endpoint, &WebViewAttachmentRecoveryError{AttachmentID: endpoint.AttachmentID, Err: fmt.Errorf("persist active WebView attachment state; owner record remains fenced: %w", err)}
	}
	if err := s.writeWebViewBrokerRecord(owned); err != nil {
		s.setWebViewAttachmentPhaseInMemory(endpoint.AttachmentID, "activating")
		s.setWebViewAttachmentInFlight(endpoint.AttachmentID, false)
		return endpoint, &WebViewAttachmentRecoveryError{AttachmentID: endpoint.AttachmentID, Err: fmt.Errorf("persist active cross-variant WebView owner record; preserve activation fence: %w", err)}
	}
	s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "success", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds())})
	return completed, nil
}

func webViewFailureStage(err error) string {
	var failure *strategy.WebViewAttachFailure
	if errors.As(err, &failure) && failure.Stage != "" {
		return failure.Stage
	}
	return "unknown"
}

func (s *Service) recordWebViewAudit(ctx context.Context, actor, deviceID, transport, leaseID, verb, outcome string, details map[string]string) {

	record := Audit{ID: uuid.NewString(), Actor: actor, DeviceID: deviceID, Transport: transport, LeaseID: leaseID, Verb: verb, Outcome: outcome, CreatedAt: time.Now().UTC(), RedactionVerified: true, EvidenceBacked: false, Details: details}
	s.journal.Append(ctx, record)
}
