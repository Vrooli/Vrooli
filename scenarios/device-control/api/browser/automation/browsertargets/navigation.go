package browsertargets

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

// Commit alone can acknowledge navigation before the first click has a
// document to land on. Wait for the main document and its deferred scripts.
// Images and child frames must not delay control of the main page.
const interactiveDocument = "domcontentloaded"

type historyBrowser interface {
	NavigateHistory(context.Context, driver.HistoryNavigation, *driver.HistoryNavigationRequest) (*driver.HistoryNavigationResponse, error)
}

func (s *Service) NavigateHistory(ctx context.Context, owner string, id uuid.UUID, token string, operation driver.HistoryNavigation) (string, error) {
	return s.navigateHistory(ctx, owner, id, token, operation, "")
}

func (s *Service) NavigationHistory(ctx context.Context, owner string, id uuid.UUID, token string) (*driver.NavigationHistory, error) {
	var history *driver.NavigationHistory
	err := s.withControl(ctx, owner, id, token, func(state *runtimeTarget) error {
		reader, ok := state.browser.(interface {
			GetNavigationStack(context.Context, string) (*driver.NavigationStackResponse, error)
		})
		page := state.browser.InitialDriverPageID()
		if !ok || page == "" {
			return ErrUnavailable
		}
		stack, err := reader.GetNavigationStack(ctx, page)
		if err != nil {
			return state.providerError(ctx, err)
		}
		if stack == nil || stack.SessionID != state.browser.ID() {
			return ErrUnavailable
		}
		history, err = stack.NavigationHistory()
		return err
	})
	return history, err
}

func (s *Service) TraverseHistory(ctx context.Context, owner string, id uuid.UUID, token, entryID string) (string, error) {
	return s.navigateHistory(ctx, owner, id, token, driver.HistoryTraverse, entryID)
}

func (s *Service) navigateHistory(ctx context.Context, owner string, id uuid.UUID, token string, operation driver.HistoryNavigation, entryID string) (string, error) {
	switch operation {
	case driver.HistoryTraverse:
		if entryID == "" {
			return "", ErrInvalid
		}
	case driver.HistoryBack, driver.HistoryForward, driver.HistoryReload:
	default:
		return "", ErrInvalid
	}
	var current string
	err := s.withControl(ctx, owner, id, token, func(state *runtimeTarget) error {
		navigator, ok := state.browser.(historyBrowser)
		page := state.browser.InitialDriverPageID()
		if !ok || page == "" {
			return ErrUnavailable
		}
		result, err := navigator.NavigateHistory(ctx, operation, &driver.HistoryNavigationRequest{
			EntryID: entryID, ExpectedPageID: page, WaitUntil: interactiveDocument, TimeoutMs: 15_000,
		})
		if err != nil {
			if errors.Is(err, driver.ErrNavigationUnavailable) {
				return err
			}
			return state.providerError(ctx, err)
		}
		if result == nil || result.SessionID != state.browser.ID() || result.DriverPageID != page {
			return ErrUnavailable
		}
		current = result.URL
		state.restoreFailed = false
		state.observeURL(current, time.Now())
		return nil
	})
	return current, err
}
