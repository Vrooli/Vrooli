package control

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type ownedWebViewAttachment struct {
	endpoint   strategy.WebViewEndpoint
	detacher   strategy.WebViewDetacher
	deviceID   string
	actor      string
	leaseID    string
	transport  string
	strategyID string
	serial     string
	detachMu   *sync.Mutex
	phase      string
	inFlight   bool
	consumed   bool
	expiry     *time.Timer
}

type WebViewDetachResult struct {
	Detached bool `json:"detached"`
}

// DetachWebView releases a host-side ADB forward using the server-issued
// attachment ID. This cleanup remains available after its originating lease
// ends, but the ID stays bound to the original actor and device.
func (s *Service) DetachWebView(ctx context.Context, deviceID, actor, attachmentID string) (WebViewDetachResult, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return WebViewDetachResult{}, fmt.Errorf("WebView detach requires device, actor and attachment ID")
	}
	unlock, err := s.lockWebViewAttach(ctx, deviceID)
	if err != nil {
		return WebViewDetachResult{}, err
	}
	defer unlock()
	record, err := s.readWebViewBrokerRecord(deviceID)
	if err != nil {
		return WebViewDetachResult{}, err
	}
	if record != nil {
		if record.AttachmentID != attachmentID {
			return WebViewDetachResult{}, fmt.Errorf("device %q has a different brokered WebView attachment awaiting recovery", deviceID)
		}
		if err := s.installWebViewBrokerRecord(record); err != nil {
			return WebViewDetachResult{}, err
		}
	} else {
		// Upgrade a local v1/v2 active row into the shared owner ledger while
		// holding the cross-variant lock. New variants then see it before they
		// can start another forward.
		s.mu.Lock()
		legacy, found := s.webViewAttachments[attachmentID]
		s.mu.Unlock()
		if found && legacy.deviceID == deviceID && legacy.actor == strings.TrimSpace(actor) && legacy.phase == "active" {
			if err := s.writeWebViewBrokerRecord(legacy); err != nil {
				return WebViewDetachResult{}, fmt.Errorf("adopt legacy WebView owner record: %w", err)
			}
		}
	}
	return s.detachWebViewWithDeviceLock(ctx, deviceID, actor, attachmentID)
}

// detachWebViewWithDeviceLock is shared with transactional attach recovery,
// whose caller already holds the per-device broker lock. This serializes all
// Device Control attach/detach operations for one device across the adapter
// boundary; it cannot serialize independent adb clients.
func (s *Service) detachWebViewWithDeviceLock(ctx context.Context, deviceID, actor, attachmentID string) (WebViewDetachResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	deviceID = strings.TrimSpace(deviceID)
	actor = strings.TrimSpace(actor)
	attachmentID = strings.TrimSpace(attachmentID)
	if deviceID == "" || actor == "" || attachmentID == "" {
		return WebViewDetachResult{}, fmt.Errorf("WebView detach requires device, actor and attachment ID")
	}
	s.mu.Lock()
	attachment, ok := s.webViewAttachments[attachmentID]
	if ok && attachment.detachMu == nil {
		attachment.detachMu = &sync.Mutex{}
		s.webViewAttachments[attachmentID] = attachment
	}
	s.mu.Unlock()
	if !ok || attachment.deviceID != deviceID || attachment.actor != actor {
		return WebViewDetachResult{}, fmt.Errorf("WebView attachment is unknown or not owned by this actor and device")
	}
	if attachment.inFlight {
		return WebViewDetachResult{}, fmt.Errorf("WebView attach operation is still in progress; cleanup is not yet admitted")
	}
	if attachment.phase == "prepared" {
		// The durable phase transition to activating commits before the adapter
		// is called, so a recovered prepared row has no external forward effect.
		if s.db != nil {
			if _, err := s.db.ExecContext(ctx, `DELETE FROM device_control_webview_attachments WHERE attachment_id = ? AND phase = ?`, attachmentID, "prepared"); err != nil {
				return WebViewDetachResult{}, fmt.Errorf("delete side-effect-free prepared WebView journal: %w", err)
			}
		}
		if err := s.clearWebViewBrokerRecord(deviceID, attachmentID); err != nil {
			return WebViewDetachResult{}, err
		}
		s.mu.Lock()
		delete(s.webViewAttachments, attachmentID)
		s.mu.Unlock()
		return WebViewDetachResult{Detached: true}, nil
	}
	if attachment.phase == "ownership_conflict" {
		return WebViewDetachResult{}, fmt.Errorf("WebView attachment journal was retained after a preflight ownership conflict; refusing to remove an unowned forward")
	}
	attachment.detachMu.Lock()
	defer attachment.detachMu.Unlock()
	s.mu.Lock()
	attachment, ok = s.webViewAttachments[attachmentID]
	s.mu.Unlock()
	if !ok || attachment.deviceID != deviceID || attachment.actor != actor {
		return WebViewDetachResult{}, fmt.Errorf("WebView attachment is unknown or not owned by this actor and device")
	}
	if attachment.inFlight {
		return WebViewDetachResult{}, fmt.Errorf("WebView attach operation is still in progress; cleanup is not yet admitted")
	}
	if attachment.detacher == nil {
		attachment.detacher = s.webViewDetacherForAttachment(attachment)
		if attachment.detacher == nil {
			return WebViewDetachResult{}, fmt.Errorf("WebView attachment cleanup route %q is unavailable; durable cleanup record retained", attachment.strategyID)
		}
	}
	if attachment.phase == "activating" {
		inspector, ok := attachment.detacher.(strategy.WebViewForwardInspector)
		if ok {
			state, err := inspector.InspectWebViewForward(ctx, attachment.endpoint)
			if err != nil {
				return WebViewDetachResult{}, fmt.Errorf("inspect uncertain WebView activation: %w", err)
			}
			if state == strategy.WebViewForwardAbsent {
				if s.db != nil {
					if _, err := s.db.ExecContext(ctx, `DELETE FROM device_control_webview_attachments WHERE attachment_id = ? AND phase = ?`, attachmentID, "activating"); err != nil {
						return WebViewDetachResult{}, fmt.Errorf("delete absent WebView activation journal: %w", err)
					}
				}
				if err := s.clearWebViewBrokerRecord(deviceID, attachmentID); err != nil {
					return WebViewDetachResult{}, err
				}
				s.mu.Lock()
				delete(s.webViewAttachments, attachmentID)
				s.mu.Unlock()
				return WebViewDetachResult{Detached: true}, nil
			}
		}
		return WebViewDetachResult{}, fmt.Errorf("WebView activation outcome is uncertain; readback cannot prove ownership, refusing automatic cleanup")
	}
	if err := attachment.detacher.DetachWebView(ctx, attachment.endpoint); err != nil {
		s.recordWebViewDetachAudit(ctx, attachment, "failure")
		return WebViewDetachResult{}, err
	}
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM device_control_webview_attachments WHERE attachment_id = ?`, attachmentID); err != nil {
			s.recordWebViewDetachAudit(ctx, attachment, "failure")
			return WebViewDetachResult{}, fmt.Errorf("delete durable WebView cleanup record: %w", err)
		}
	}
	if err := s.clearWebViewBrokerRecord(deviceID, attachmentID); err != nil {
		s.recordWebViewDetachAudit(ctx, attachment, "failure")
		return WebViewDetachResult{}, fmt.Errorf("delete durable cross-variant WebView owner record: %w", err)
	}
	if attachment.expiry != nil {
		attachment.expiry.Stop()
	}
	s.mu.Lock()
	delete(s.webViewAttachments, attachmentID)
	s.mu.Unlock()
	s.recordWebViewDetachAudit(ctx, attachment, "success")
	return WebViewDetachResult{Detached: true}, nil
}

func (s *Service) recordWebViewDetachAudit(ctx context.Context, attachment ownedWebViewAttachment, outcome string) {
	s.recordWebViewAudit(ctx, attachment.actor, attachment.deviceID, attachment.transport, attachment.leaseID, "webview-detach", outcome, map[string]string{
		"attachment_cleanup": "true",
		"lease_active":       fmt.Sprint(s.webViewLeaseActive(attachment.leaseID)),
	})
}

func (s *Service) webViewLeaseActive(leaseID string) bool {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	session, ok := s.sessions[leaseID]
	return ok && session.State == "held" && time.Now().Before(session.ExpiresAt)
}

func (s *Service) hasWebViewAttachment(deviceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, attachment := range s.webViewAttachments {
		if attachment.deviceID == deviceID {
			return true
		}
	}
	return false
}

func (s *Service) registerWebViewAttachment(ctx context.Context, attachment ownedWebViewAttachment) (strategy.WebViewEndpoint, error) {
	attachment.endpoint.AttachmentID = uuid.NewString()
	attachment.detachMu = &sync.Mutex{}
	if attachment.phase == "" {
		attachment.phase = "active"
	}
	attachment.inFlight = attachment.phase == "prepared"
	if s.db != nil {
		encoded, err := json.Marshal(attachment.endpoint)
		if err != nil {
			return strategy.WebViewEndpoint{}, err
		}
		_, err = s.db.ExecContext(ctx, `INSERT INTO device_control_webview_attachments (attachment_id, device_id, actor, lease_id, transport, strategy_id, serial, phase, endpoint_json, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, attachment.endpoint.AttachmentID, attachment.deviceID, attachment.actor, attachment.leaseID, attachment.transport, attachment.strategyID, attachment.serial, attachment.phase, string(encoded), time.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return strategy.WebViewEndpoint{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.webViewAttachments == nil {
		s.webViewAttachments = make(map[string]ownedWebViewAttachment)
	}
	s.webViewAttachments[attachment.endpoint.AttachmentID] = attachment
	return attachment.endpoint, nil
}

func (s *Service) updateWebViewAttachment(ctx context.Context, attachment ownedWebViewAttachment) error {
	attachment.phase = "active"
	attachment.inFlight = false
	if s.db != nil {
		encoded, err := json.Marshal(attachment.endpoint)
		if err != nil {
			return err
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE device_control_webview_attachments SET phase = ?, endpoint_json = ? WHERE attachment_id = ?`, attachment.phase, string(encoded), attachment.endpoint.AttachmentID); err != nil {
			return fmt.Errorf("persist active WebView attachment: %w", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.webViewAttachments[attachment.endpoint.AttachmentID] = attachment
	return nil
}

// markWebViewAttachmentActivating commits the uncertain side-effect boundary
// before the strategy can create a host forward. A restart can therefore
// distinguish a side-effect-free prepared row from an activation whose exact
// outcome may need owner reconciliation.
func (s *Service) markWebViewAttachmentActivating(ctx context.Context, attachmentID string) error {
	s.mu.Lock()
	attachment, ok := s.webViewAttachments[attachmentID]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("prepared WebView attachment disappeared before activation")
	}
	attachment.phase = "activating"
	s.webViewAttachments[attachmentID] = attachment
	s.mu.Unlock()
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE device_control_webview_attachments SET phase = ? WHERE attachment_id = ? AND phase = ?`, "activating", attachmentID, "prepared"); err != nil {
			return fmt.Errorf("persist WebView activation boundary: %w", err)
		}
	}
	return nil
}

func (s *Service) setWebViewAttachmentPhaseInMemory(attachmentID, phase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	attachment, ok := s.webViewAttachments[attachmentID]
	if !ok {
		return
	}
	attachment.phase = phase
	s.webViewAttachments[attachmentID] = attachment
}

// discardWebViewAttachmentBeforeForward marks an intent as conflicted before
// deleting it. If deletion fails, a later process still refuses to remove a
// mapping that preflight showed was already owned by another operation.
func (s *Service) discardWebViewAttachmentBeforeForward(ctx context.Context, attachmentID string) error {
	s.mu.Lock()
	attachment, ok := s.webViewAttachments[attachmentID]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	attachment.phase = "ownership_conflict"
	attachment.inFlight = false
	s.mu.Lock()
	s.webViewAttachments[attachmentID] = attachment
	s.mu.Unlock()
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE device_control_webview_attachments SET phase = ? WHERE attachment_id = ?`, attachment.phase, attachmentID); err != nil {
			return fmt.Errorf("mark conflicting WebView journal before deleting: %w", err)
		}
	}
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM device_control_webview_attachments WHERE attachment_id = ?`, attachmentID); err != nil {
			return fmt.Errorf("delete conflicting WebView journal: %w", err)
		}
	}
	s.mu.Lock()
	delete(s.webViewAttachments, attachmentID)
	s.mu.Unlock()
	return nil
}

func (s *Service) loadWebViewAttachments() error {
	if s.db == nil {
		return nil
	}
	rows, err := s.db.QueryContext(context.Background(), `SELECT attachment_id, device_id, actor, lease_id, transport, strategy_id, serial, phase, endpoint_json FROM device_control_webview_attachments`)
	if err != nil {
		return fmt.Errorf("load durable WebView cleanup records: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item ownedWebViewAttachment
		var raw string
		if err := rows.Scan(&item.endpoint.AttachmentID, &item.deviceID, &item.actor, &item.leaseID, &item.transport, &item.strategyID, &item.serial, &item.phase, &raw); err != nil {
			return fmt.Errorf("read durable WebView cleanup record: %w", err)
		}
		if err := json.Unmarshal([]byte(raw), &item.endpoint); err != nil {
			return fmt.Errorf("decode durable WebView cleanup record %q: %w", item.endpoint.AttachmentID, err)
		}
		if item.endpoint.AttachmentID == "" || item.endpoint.AttachmentID != strings.TrimSpace(item.endpoint.AttachmentID) || item.deviceID == "" || item.actor == "" || item.strategyID == "" {
			return fmt.Errorf("invalid durable WebView cleanup record")
		}
		// A restart restores cleanup ownership, never an execution grant.
		item.consumed = true
		item.detachMu = &sync.Mutex{}
		if item.detacher = s.webViewDetacherForAttachment(item); item.detacher == nil {
			// Keep the record available for an owner retry if the route is restored later.
		}
		s.webViewAttachments[item.endpoint.AttachmentID] = item
	}
	return rows.Err()
}

type WebViewAttachmentRecovery struct {
	AttachmentID string `json:"attachment_id"`
	Phase        string `json:"phase"`
}

// ListWebViewAttachmentRecoveries lets the original owner rediscover cleanup
// IDs when an attach response was lost during process failure.
func (s *Service) ListWebViewAttachmentRecoveries(ctx context.Context, deviceID, leaseToken string) ([]WebViewAttachmentRecovery, error) {
	deviceID, leaseToken = strings.TrimSpace(deviceID), strings.TrimSpace(leaseToken)
	session, err := s.sessionForLease(ctx, deviceID, leaseToken)
	if err != nil {
		return nil, err
	}
	// Recovery reconciles the variant-local journal with the shared broker
	// record. Serialize that read/installation with attach and detach so a
	// concurrent phase transition cannot be exposed as a stale recovery view.
	unlock, err := s.lockWebViewAttach(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	record, err := s.readWebViewBrokerRecord(deviceID)
	if err != nil {
		return nil, err
	}
	if record == nil {
		record, err = s.adoptLocalWebViewRecord(deviceID)
		if err != nil {
			return nil, err
		}
	}
	if record != nil {
		if err := s.installWebViewBrokerRecord(record); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]WebViewAttachmentRecovery, 0)
	for id, item := range s.webViewAttachments {
		if item.deviceID == deviceID && item.leaseID == session.ID {
			phase := item.phase
			if item.inFlight {
				phase = "activating"
			}
			if phase == "" {
				phase = "active"
			}
			items = append(items, WebViewAttachmentRecovery{AttachmentID: id, Phase: phase})
		}
	}
	return items, nil
}

// ForgetWebViewOwnershipConflict removes only a durable preflight-conflict
// journal. It never calls the adapter; the original lease proves authority to
// clear the stale record while preserving the already-existing forward.
func (s *Service) ForgetWebViewOwnershipConflict(ctx context.Context, deviceID, leaseToken, attachmentID string) error {
	session, err := s.sessionForLease(ctx, deviceID, leaseToken)
	if err != nil {
		return err
	}
	deviceID, attachmentID = strings.TrimSpace(deviceID), strings.TrimSpace(attachmentID)
	unlock, err := s.lockWebViewAttach(ctx, deviceID)
	if err != nil {
		return err
	}
	defer unlock()
	record, err := s.readWebViewBrokerRecord(deviceID)
	if err != nil {
		return err
	}
	if record != nil {
		if record.AttachmentID != attachmentID || record.LeaseID != session.ID || record.Phase != "ownership_conflict" {
			return fmt.Errorf("WebView broker conflict is unknown or not owned by this lease")
		}
		if err := s.installWebViewBrokerRecord(record); err != nil {
			return err
		}
	}
	s.mu.Lock()
	attachment, ok := s.webViewAttachments[attachmentID]
	s.mu.Unlock()
	if !ok || attachment.deviceID != deviceID || attachment.leaseID != session.ID || attachment.phase != "ownership_conflict" {
		return fmt.Errorf("WebView ownership-conflict journal is unknown or not owned by this lease")
	}
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM device_control_webview_attachments WHERE attachment_id = ?`, attachmentID); err != nil {
			return fmt.Errorf("delete WebView ownership-conflict journal: %w", err)
		}
	}
	if err := s.clearWebViewBrokerRecord(deviceID, attachmentID); err != nil {
		return fmt.Errorf("delete WebView broker ownership conflict: %w", err)
	}
	s.mu.Lock()
	delete(s.webViewAttachments, attachmentID)
	s.mu.Unlock()
	return nil
}

func (s *Service) setWebViewAttachmentInFlight(attachmentID string, inFlight bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.webViewAttachments[attachmentID]
	if ok {
		item.inFlight = inFlight
		s.webViewAttachments[attachmentID] = item
	}
}

func (s *Service) webViewDetacherForAttachment(item ownedWebViewAttachment) strategy.WebViewDetacher {
	var base strategy.Strategy
	if item.transport == "wireless" {
		s.mu.Lock()
		base = s.transportStrategies[item.deviceID]
		s.mu.Unlock()
	}
	if base == nil {
		base, _ = s.registry.Get(item.strategyID)
		if scoped, ok := base.(strategy.DeviceScoped); ok && item.serial != "" {
			base = scoped.ForDevice(item.serial)
		}
	}
	detacher, _ := base.(strategy.WebViewDetacher)
	return detacher
}
