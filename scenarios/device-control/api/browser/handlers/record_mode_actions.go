package handlers

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	autosession "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/domain"
	recording "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recording"
	recordings "github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ReceiveRecordingAction is the recording-action ingress. It owns decoding,
// page attribution, timeline persistence, and the typed WebSocket projection.
func (h *Handler) ReceiveRecordingAction(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionId")
	if sessionID == "" {
		h.respondError(w, ErrMissingRequiredField.WithDetails(map[string]string{"field": "sessionId"}))
		return
	}

	correlationID := h.generateCorrelationID(sessionID)
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		h.respondError(w, ErrInvalidRequest.WithDetails(map[string]string{"error": "Failed to read request body: " + err.Error()}))
		return
	}

	var entry bastimeline.TimelineEntry
	if err := protojson.Unmarshal(body, &entry); err != nil || driver.PrepareRecordedEntry(&entry, sessionID) != nil {
		h.respondError(w, ErrInvalidRequest.WithDetails(map[string]string{"error": "Invalid TimelineEntry JSON"}))
		return
	}
	if err := h.commitRecordingEntry(r.Context(), sessionID, &entry); err != nil {
		h.respondError(w, err)
		return
	}
	broadcast := h.wsHub.BroadcastTimelineEntry(sessionID, &entry)
	h.log.WithFields(map[string]interface{}{
		"correlation_id": correlationID, "session_id": sessionID, "action_type": entry.GetAction().GetType().String(),
		"action_id": entry.GetId(), "sequence_num": entry.GetSequenceNum(), "persisted": true,
		"broadcast_sent": broadcast.SentCount > 0, "subscriber_count": broadcast.SubscriberCount,
		"sent_count": broadcast.SentCount, "dropped_count": broadcast.DroppedCount,
	}).Debug("Action recorded")
	h.respondSuccess(w, http.StatusOK, map[string]string{"status": "ok", "entry_id": entry.GetId()})
}

func (h *Handler) commitRecordingEntry(ctx context.Context, sessionID string, entry *bastimeline.TimelineEntry) *APIError {
	if entry == nil {
		return ErrInvalidRequest.WithMessage("Recording page identity is missing")
	}
	session, ok := h.recordModeService.GetSession(sessionID)
	if !ok || session == nil {
		return ErrExecutionNotFound.WithMessage("Session not found")
	}
	pages := session.Pages()
	if pages == nil {
		return ErrServiceUnavailable.WithMessage("Recording page tracking unavailable")
	}
	var pageID uuid.UUID
	if driverPageID := entry.GetTelemetry().GetDriverPageId(); driverPageID != "" {
		resolved := pages.GetPageIDByDriverID(driverPageID)
		if resolved == nil {
			return ErrInvalidRequest.WithMessage("Recording page is not registered")
		}
		pageID = *resolved
	} else {
		pageID = pages.GetActivePageID()
	}
	if _, ok := pages.GetPage(pageID); !ok {
		return ErrInvalidRequest.WithMessage("Recording page is not registered")
	}
	if err := h.recordModeService.AddTimelineEntry(ctx, sessionID, entry, pageID); err != nil {
		return ErrServiceUnavailable.WithMessage("Recording entry was not committed").WithDetails(map[string]string{"error": err.Error()})
	}
	return nil
}

// navigationResultPage resolves a completed effect on its original Session/page.
// A concurrent tab switch cannot turn this receipt into an active-page guess.
func (h *Handler) navigationResultPage(owner *autosession.Session, driverPageID string) (*autosession.PageTracker, uuid.UUID, *APIError) {
	current, ok := h.recordModeService.GetSession(owner.ID())
	if !ok || current != owner {
		return nil, uuid.Nil, ErrServiceUnavailable.WithMessage("Browser change occurred but recording ownership changed")
	}
	pages := owner.Pages()
	if pages == nil {
		return nil, uuid.Nil, ErrServiceUnavailable.WithMessage("Browser change occurred but recording page tracking is unavailable")
	}
	pageID := pages.GetPageIDByDriverID(driverPageID)
	if pageID == nil {
		return nil, uuid.Nil, ErrServiceUnavailable.WithMessage("Browser change occurred on an unregistered recording page")
	}
	if _, ok := pages.GetPage(*pageID); !ok {
		return nil, uuid.Nil, ErrServiceUnavailable.WithMessage("Browser change occurred on an unavailable recording page")
	}
	return pages, *pageID, nil
}

// recordCompletedNavigation commits the common outcome of reload/back/forward
// before publishing page metadata into the in-memory tracker.
func (h *Handler) recordCompletedNavigation(ctx context.Context, owner *autosession.Session, actionType string, receipt *driver.HistoryNavigationResponse) *APIError {
	url, title := receipt.URL, receipt.Title
	pages, pageID, apiErr := h.navigationResultPage(owner, receipt.DriverPageID)
	if apiErr != nil {
		return apiErr
	}
	sessionID := owner.ID()
	now := time.Now()
	event := recordings.NavigationEvent(url)
	entry := &bastimeline.TimelineEntry{
		Id: uuid.NewString(), Timestamp: timestamppb.New(now),
		Context:   &basbase.EventContext{Origin: &basbase.EventContext_SessionId{SessionId: sessionID}, Source: basbase.RecordingSource_RECORDING_SOURCE_MANUAL.Enum(), NeedsConfirmation: proto.Bool(event.Redacted)},
		Action:    &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: event.URL}}},
		Telemetry: &basdomain.ActionTelemetry{Url: event.URL, DriverPageId: proto.String(receipt.DriverPageID)},
	}
	if err := h.recordModeService.AddTimelineEntry(ctx, sessionID, entry, pageID); err != nil {
		return ErrServiceUnavailable.WithMessage("Browser change occurred but recording was not committed")
	}
	current, ok := h.recordModeService.GetSession(sessionID)
	if !ok || current != owner {
		return ErrServiceUnavailable.WithMessage("Browser change was committed but recording ownership changed before publication")
	}
	if err := pages.UpdatePageInfoAt(pageID, url, title, receipt.FaviconURL, now, func(event *domain.PageEvent) error {
		return h.recordModeService.AddTimelinePageEvent(ctx, sessionID, event)
	}); err != nil {
		return ErrServiceUnavailable.WithMessage("Browser change was recorded but page metadata was not committed").WithDetails(map[string]string{"error": err.Error()})
	}
	broadcast := h.wsHub.BroadcastTimelineEntry(sessionID, entry)
	h.wsHub.BroadcastPageEvent(sessionID, recording.PublicPageEvent(&domain.PageEvent{
		ID: domain.StablePageEventID(pageID, domain.PageEventNavigated, now), Type: domain.PageEventNavigated,
		PageID: pageID, DriverPageID: pages.GetDriverPageID(pageID), ActivePageID: pages.GetActivePageID(), URL: url, Title: title, FaviconURL: receipt.FaviconURL, Timestamp: now,
	}))
	h.log.WithFields(map[string]interface{}{
		"correlation_id": h.generateCorrelationID(sessionID),
		"session_id":     sessionID, "action_type": actionType, "action_id": entry.Id,
		"persisted":      true,
		"broadcast_sent": broadcast.SentCount > 0, "subscriber_count": broadcast.SubscriberCount,
	}).Debug("Navigation action recorded")
	return nil
}
