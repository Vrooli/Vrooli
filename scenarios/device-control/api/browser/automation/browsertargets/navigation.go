package browsertargets

import (
	"context"
	"errors"
	"net/http"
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
	switch operation {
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
			ExpectedPageID: page, WaitUntil: interactiveDocument, TimeoutMs: 15_000,
		})
		if err != nil {
			var failure *driver.Error
			if errors.As(err, &failure) && failure.Status == http.StatusBadRequest && operation != driver.HistoryReload {
				// The driver confirms an empty history as a bad request. Return
				// the current address, since there was no mutation to report.
				current = state.currentURL
				return nil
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
