// Package recording owns committed browser observations.
package recording

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/domain"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recording/persistence"
	recordings "github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"google.golang.org/protobuf/proto"
)

var ErrRepositoryUnavailable = errors.New("recording journal unavailable")

// SessionConfig configures a new recording session.
type SessionConfig struct {
	// ProfileID optionally links this session to a SessionProfile.
	ProfileID string

	// ViewportWidth is the browser viewport width in pixels.
	ViewportWidth int

	// ViewportHeight is the browser viewport height in pixels.
	ViewportHeight int
}

// Service uses the repository as the sole history and sequence authority.
type Service struct {
	repo     persistence.Repository
	clock    schedule.Clock
	notifyMu sync.RWMutex
	onAction func(string, *persistence.UnifiedTimelineEntry)
}

type ServiceConfig struct {
	// OnAction receives only committed entries, once per newly appended identity.
	OnAction func(string, *persistence.UnifiedTimelineEntry)
	Clock    schedule.Clock
}

func NewService(repo persistence.Repository, config ServiceConfig) *Service {
	clk := config.Clock
	if clk == nil {
		clk = schedule.System()
	}
	return &Service{repo: repo, clock: clk, onAction: config.OnAction}
}

func (s *Service) CreateSession(ctx context.Context, cfg SessionConfig) (*domain.RecordingSession, error) {
	session := s.newSession(uuid.NewString(), cfg)
	if s.repo == nil {
		return nil, ErrRepositoryUnavailable
	}
	if err := s.repo.CreateSession(ctx, session); err != nil {
		return nil, err
	}
	return session, nil
}

func (s *Service) newSession(id string, cfg SessionConfig) *domain.RecordingSession {
	return &domain.RecordingSession{
		ID: id, ProfileID: cfg.ProfileID, Status: domain.SessionStatusActive,
		ViewportWidth: cfg.ViewportWidth, ViewportHeight: cfg.ViewportHeight,
		CreatedAt: s.clock.Now(),
	}
}

func (s *Service) RegisterSession(ctx context.Context, id string, cfg SessionConfig) error {
	if s.repo == nil {
		return ErrRepositoryUnavailable
	}
	return s.repo.CreateSession(ctx, s.newSession(id, cfg))
}

// RecordTimelineEntry acknowledges only durable writes and assigns the journal sequence.
func (s *Service) RecordTimelineEntry(ctx context.Context, sessionID string, observed *bastimeline.TimelineEntry, pageID uuid.UUID) error {
	canonical := proto.CloneOf(observed)
	if err := driver.PrepareRecordedEntry(canonical, sessionID); err != nil {
		return err
	}
	entryID, err := uuid.Parse(canonical.GetId())
	if err != nil {
		return errors.New("invalid recording entry ID")
	}
	err = s.append(ctx, &persistence.UnifiedTimelineEntry{
		ID: entryID, Type: persistence.TimelineEntryTypeAction, Timestamp: canonical.Timestamp.AsTime(),
		SessionID: sessionID, PageID: pageID, Sequence: int(canonical.GetSequenceNum()), Entry: canonical,
	})
	if err == nil {
		observed.SequenceNum = canonical.GetSequenceNum()
	}
	return err
}

func (s *Service) RecordPageEvent(ctx context.Context, id string, event *domain.PageEvent) error {
	if event == nil || event.ID == uuid.Nil {
		return errors.New("recording page event requires identity")
	}
	return s.append(ctx, &persistence.UnifiedTimelineEntry{
		ID: event.ID, Type: persistence.TimelineEntryTypePageEvent, Timestamp: event.Timestamp,
		SessionID: id, PageID: event.PageID, PageEvent: PublicPageEvent(event),
	})
}

func (s *Service) append(ctx context.Context, entry *persistence.UnifiedTimelineEntry) error {
	if s.repo == nil {
		return ErrRepositoryUnavailable
	}
	inserted, err := s.repo.AppendTimelineEntry(ctx, entry)
	if err != nil {
		return err
	}
	if entry.Entry != nil {
		entry.Entry.SequenceNum = int32(entry.Sequence)
	}
	s.notifyMu.RLock()
	notify := s.onAction
	s.notifyMu.RUnlock()
	if inserted && notify != nil {
		notify(entry.SessionID, entry)
	}
	return nil
}

// CommittedEntry reloads an acknowledged observation for explicit editing.
// Foreign journal IDs are indistinguishable from missing ones.
func (s *Service) CommittedEntry(ctx context.Context, sessionID string, id uuid.UUID) (*bastimeline.TimelineEntry, error) {
	if s.repo == nil {
		return nil, ErrRepositoryUnavailable
	}
	row, err := s.repo.GetTimelineEntry(ctx, id)
	if err != nil {
		return nil, errors.New("recording entry could not be loaded")
	}
	if row == nil || row.SessionID != sessionID || row.Type != persistence.TimelineEntryTypeAction || row.Entry == nil {
		return nil, nil
	}
	entry := proto.CloneOf(row.Entry)
	if err := driver.PrepareRecordedEntry(entry, sessionID); err != nil {
		return nil, err
	}
	return entry, nil
}

func (s *Service) GetTimeline(ctx context.Context, q persistence.TimelineQuery) (*persistence.TimelineResponse, error) {
	if s.repo == nil {
		return nil, ErrRepositoryUnavailable
	}
	q.ApplyDefaults()
	response, err := s.repo.GetTimeline(ctx, q)
	if err != nil {
		return nil, err
	}
	for i := range response.Entries {
		row := &response.Entries[i]
		if row.Entry != nil {
			if err := driver.PrepareRecordedEntry(row.Entry, row.SessionID); err != nil {
				return nil, err
			}
		}
		if row.PageEvent != nil {
			row.PageEvent = PublicPageEvent(row.PageEvent)
		}
	}
	return response, nil
}

func (s *Service) GetTimelineForPage(ctx context.Context, id string, page uuid.UUID, limit int) ([]persistence.UnifiedTimelineEntry, error) {
	result, err := s.GetTimeline(ctx, persistence.TimelineQuery{SessionID: id, PageID: &page, Limit: limit})
	if err != nil {
		return nil, err
	}
	return result.Entries, nil
}

func (s *Service) CloseSession(ctx context.Context, id string) error {
	if s.repo == nil {
		return ErrRepositoryUnavailable
	}
	return s.repo.CloseSession(ctx, id, s.clock.Now())
}

func (s *Service) GetSession(ctx context.Context, id string) (*domain.RecordingSession, error) {
	if s.repo == nil {
		return nil, ErrRepositoryUnavailable
	}
	return s.repo.GetSession(ctx, id)
}

// ListSessions returns durable recordings for one profile in repository order.
func (s *Service) ListSessions(ctx context.Context, profileID *string, limit, offset int) ([]*domain.RecordingSession, error) {
	if s.repo == nil {
		return nil, ErrRepositoryUnavailable
	}
	return s.repo.ListSessions(ctx, profileID, limit, offset)
}

func (s *Service) SetOnAction(callback func(string, *persistence.UnifiedTimelineEntry)) {
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	s.onAction = callback
}

// PublicPageEvent keeps the session's live browsing state separate from
// the journal and its WebSocket projection.
func PublicPageEvent(event *domain.PageEvent) *domain.PageEvent {
	copy := *event
	if copy.URL != "" && copy.URL != "about:blank" {
		clean := recordings.NavigationEvent(copy.URL)
		copy.URL = clean.URL
		if clean.Redacted {
			copy.Title = ""
		}
	}
	if copy.FaviconURL != nil {
		copy.FaviconURL = proto.String(recordings.NavigationEvent(*copy.FaviconURL).URL)
	}
	return &copy
}
