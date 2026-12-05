package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"device-control/strategy"

	"github.com/google/uuid"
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
	attacher, ok := strat.(strategy.WebViewAttacher)
	if !ok {
		return WebViewAttachment{}, fmt.Errorf("strategy %q does not support WebView attach", strat.ID())
	}
	detacher, ok := strat.(strategy.WebViewDetacher)
	if !ok {
		return WebViewAttachment{}, fmt.Errorf("strategy %q cannot release a WebView attachment", strat.ID())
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
	opCtx, finish, err := s.registerSessionOperation(ctx, session, deviceID, 30*time.Second)
	if err != nil {
		return WebViewAttachment{}, err
	}
	defer finish()
	if transactional, ok := attacher.(strategy.WebViewTransactionalAttacher); ok {
		if s.db == nil {
			return WebViewAttachment{}, fmt.Errorf("transactional WebView attach requires a durable cleanup journal")
		}
		return s.attachTransactionalWebView(ctx, opCtx, transactional, strat, detacher, deviceID, actor, session, transport, packageName)
	}
	if s.db != nil {
		return WebViewAttachment{}, fmt.Errorf("strategy %q supports WebView attach without crash-safe journal phases", strat.ID())
	}
	startedAt := time.Now()
	attachAttempts := 1
	relaunchFailed := false
	endpoint, err := attacher.AttachWebView(opCtx, packageName)
	if err != nil {
		// A device may have been locked or backgrounded between the native
		// launch verb and this attach request. Re-launch inside the same
		// lease-scoped device-control operation, then retry the attach before
		// returning a typed failure to BAS.
		if actuator, canActuate := strat.(interface {
			Actuate(context.Context, strategy.Actuation) error
		}); canActuate {
			if launchErr := actuator.Actuate(opCtx, strategy.Actuation{Action: "launch", Package: packageName}); launchErr == nil {
				attachAttempts++
				endpoint, err = attacher.AttachWebView(opCtx, packageName)
			} else {
				relaunchFailed = true
				err = errors.Join(err, fmt.Errorf("relaunch before WebView attach retry: %w", launchErr))
			}
		}
	}
	outcome := "success"
	details := map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "attach_attempts": fmt.Sprint(attachAttempts)}
	if err != nil {
		outcome = "failure"
		var attachFailure *strategy.WebViewAttachFailure
		if errors.As(err, &attachFailure) && attachFailure.Stage != "" {
			details["failure_stage"] = attachFailure.Stage
		} else {
			details["failure_stage"] = "unknown"
		}
		if relaunchFailed {
			details["relaunch_failed"] = "true"
		}
	}
	s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", outcome, details)
	if err != nil {
		return WebViewAttachment{}, err
	}
	strategyID, serial := strat.ID(), ""
	if record, found := s.devices.Get(deviceID); found {
		if record.Serial != "" {
			serial = record.Serial
		}
		if record.StrategyID != "" && strings.EqualFold(transport, record.Transport) {
			strategyID = record.StrategyID
		}
	}
	owned := ownedWebViewAttachment{endpoint: endpoint, detacher: detacher, deviceID: deviceID, actor: actor, leaseID: session.ID, transport: transport, strategyID: strategyID, serial: serial}
	endpoint, err = s.registerWebViewAttachment(ctx, owned)
	if err != nil {
		// Never return an attachment the owner cannot later clean up.
		cleanupErr := detacher.DetachWebView(context.Background(), endpoint)
		return WebViewAttachment{}, errors.Join(fmt.Errorf("persist owner-bound WebView attachment: %w", err), cleanupErr)
	}
	return endpoint, nil
}

type WebViewAttachmentRecoveryError struct {
	AttachmentID string
	Err          error
}

func (e *WebViewAttachmentRecoveryError) Error() string {
	return fmt.Sprintf("WebView attach failed and cleanup remains pending for attachment %s: %v", e.AttachmentID, e.Err)
}

func (e *WebViewAttachmentRecoveryError) Unwrap() error { return e.Err }

func (s *Service) attachTransactionalWebView(ctx, opCtx context.Context, attacher strategy.WebViewTransactionalAttacher, strat strategy.Strategy, detacher strategy.WebViewDetacher, deviceID, actor string, session Session, transport, packageName string) (WebViewAttachment, error) {
	startedAt := time.Now()
	prepared, err := attacher.PrepareWebViewAttach(opCtx, packageName)
	attachAttempts := 1
	relaunchFailed := false
	if err != nil {
		if actuator, canActuate := strat.(interface {
			Actuate(context.Context, strategy.Actuation) error
		}); canActuate {
			if launchErr := actuator.Actuate(opCtx, strategy.Actuation{Action: "launch", Package: packageName}); launchErr == nil {
				attachAttempts++
				prepared, err = attacher.PrepareWebViewAttach(opCtx, packageName)
			} else {
				relaunchFailed = true
				err = errors.Join(err, fmt.Errorf("relaunch before WebView attach retry: %w", launchErr))
			}
		}
	}
	if err != nil {
		details := map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "attach_attempts": fmt.Sprint(attachAttempts), "failure_stage": webViewFailureStage(err)}
		if relaunchFailed {
			details["relaunch_failed"] = "true"
		}
		s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", details)
		return WebViewAttachment{}, err
	}
	strategyID, serial := strat.ID(), ""
	if record, found := s.devices.Get(deviceID); found {
		serial = record.Serial
		if record.StrategyID != "" && strings.EqualFold(transport, record.Transport) {
			strategyID = record.StrategyID
		}
	}
	owned := ownedWebViewAttachment{endpoint: prepared, detacher: detacher, deviceID: deviceID, actor: actor, leaseID: session.ID, transport: transport, strategyID: strategyID, serial: serial, phase: "prepared"}
	endpoint, err := s.registerWebViewAttachment(ctx, owned)
	if err != nil {
		// No forward exists before the durable prepare record is committed.
		s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "attach_attempts": fmt.Sprint(attachAttempts), "failure_stage": "journal_prepare"})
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
	completed, activateErr := attacher.ActivateWebViewAttach(opCtx, endpoint)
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
			s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "attach_attempts": fmt.Sprint(attachAttempts), "failure_stage": webViewFailureStage(activateErr), "cleanup_pending": fmt.Sprint(discardErr != nil)})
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
			s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "attach_attempts": fmt.Sprint(attachAttempts), "failure_stage": webViewFailureStage(activateErr), "cleanup_pending": "true"})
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
		s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "failure", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "attach_attempts": fmt.Sprint(attachAttempts), "failure_stage": webViewFailureStage(activateErr), "cleanup_pending": fmt.Sprint(cleanupErr != nil)})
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
	s.recordWebViewAudit(ctx, actor, deviceID, transport, session.ID, "webview-attach", "success", map[string]string{"duration_ms": fmt.Sprint(time.Since(startedAt).Milliseconds()), "attach_attempts": fmt.Sprint(attachAttempts)})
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
	s.mu.Lock()
	defer s.mu.Unlock()
	record := Audit{ID: uuid.NewString(), Actor: actor, DeviceID: deviceID, Transport: transport, LeaseID: leaseID, Verb: verb, Outcome: outcome, CreatedAt: time.Now().UTC(), RedactionVerified: true, EvidenceBacked: false, Details: details}
	if s.db != nil {
		encodedDetails, _ := json.Marshal(record.Details)
		_, _ = s.db.ExecContext(ctx, `INSERT INTO device_control_audits (id, actor, device_id, transport, lease_id, verb, outcome, created_at, redaction_verified, redaction_opted_out, details_json, evidence_backed) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, record.ID, record.Actor, record.DeviceID, record.Transport, record.LeaseID, record.Verb, record.Outcome, record.CreatedAt.Format(time.RFC3339Nano), 1, 0, string(encodedDetails), 0)
	}
	s.audits = append(s.audits, record)
}
