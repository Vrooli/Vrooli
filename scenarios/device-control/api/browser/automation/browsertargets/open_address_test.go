package browsertargets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
)

func TestOpenAddressFencesControlAndIssuesLeaseAfterNavigation(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	target, err := svc.OpenDefault(t.Context(), ownerA)
	require.NoError(t, err)
	browser := (*browsers)[0]
	handler := PrivateHandler(svc, nil)
	send := func(owner, lease, epoch string, size *ViewportSize, status int) openAddressResponse {
		t.Helper()
		body, err := json.Marshal(openAddressRequest{
			URL: "https://example.test/path", ControlID: epoch, Viewport: size,
		})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/targets/"+target.ID.String()+"/open-address", bytes.NewReader(body))
		req.Header.Set(OwnerHeader, owner)
		req.Header.Set(LeaseHeader, lease)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		var result openAddressResponse
		if status == http.StatusOK {
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
		} else {
			require.NotContains(t, res.Body.String(), "lease_id")
		}
		return result
	}

	phone := &ViewportSize{Width: 390, Height: 844}
	send(ownerB, "", target.ControlID, phone, http.StatusNotFound)
	send(ownerA, "", "stale-epoch", phone, http.StatusConflict)
	send(ownerA, "old-lease", target.ControlID, phone, http.StatusConflict)
	send(ownerA, "", target.ControlID, &ViewportSize{Width: 0, Height: 844}, http.StatusBadRequest)
	require.Empty(t, browser.navigations)
	require.Empty(t, browser.viewportRequests)

	browser.navigateErr = errors.New("no committed document")
	send(ownerA, "", target.ControlID, phone, http.StatusServiceUnavailable)
	stillIdle, err := svc.Open(t.Context(), ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "idle", stillIdle.Driver)
	require.Equal(t, target.ControlID, stillIdle.ControlID)
	browser.navigateErr = nil

	result := send(ownerA, "", target.ControlID, phone, http.StatusOK)
	require.Equal(t, "human", result.Driver)
	require.Equal(t, "https://example.test/path", result.URL)
	require.Equal(t, phone, result.Viewport)
	require.Equal(t, browser.InitialDriverPageID(), browser.viewportPage)
	require.NotEqual(t, target.ControlID, result.ControlID)
	require.NotEmpty(t, result.LeaseID)
	require.NotNil(t, result.LeaseExpires)
	send(ownerA, "", target.ControlID, phone, http.StatusConflict)
	send(ownerA, "wrong-lease", result.ControlID, phone, http.StatusConflict)
	reused := send(ownerA, result.LeaseID, result.ControlID, nil, http.StatusOK)
	require.Equal(t, result.LeaseID, reused.LeaseID)
	require.Equal(t, result.ControlID, reused.ControlID)
	require.Nil(t, reused.Viewport)

	agent, err := svc.Share(t.Context(), testRunBinding(target.ID, time.Now().Add(time.Minute)), result.LeaseID, result.ControlID)
	require.NoError(t, err)
	send(ownerA, "", agent.ControlID, phone, http.StatusConflict)
	send(ownerA, result.LeaseID, agent.ControlID, phone, http.StatusConflict)
	require.Len(t, browser.navigations, 2)
	require.Len(t, browser.viewportRequests, 2)
}

type pendingAddressBrowser struct {
	browser
	entered chan struct{}
	resume  chan struct{}
}

func (b pendingAddressBrowser) Navigate(ctx context.Context, url string, options ...session.NavigateOption) (*driver.NavigateResponse, error) {
	close(b.entered)
	<-b.resume
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return b.browser.Navigate(ctx, url, options...)
}

func TestOpenAddressCanceledDuringCommitDoesNotLeaveAClaim(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	target, err := svc.OpenDefault(t.Context(), ownerA)
	require.NoError(t, err)
	runtime := svc.lookup(ownerA, target.ID)
	browser := pendingAddressBrowser{browser: runtime.browser, entered: make(chan struct{}), resume: make(chan struct{})}
	runtime.browser = browser
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := svc.openAddress(ctx, ownerA, target.ID, "", openAddressRequest{
			URL: "https://example.test/address", ControlID: target.ControlID,
		})
		result <- err
	}()
	<-browser.entered
	cancel()
	close(browser.resume)
	require.ErrorIs(t, <-result, context.Canceled)
	require.Equal(t, []string{"https://example.test/address"}, (*browsers)[0].navigations)
	next, err := svc.Open(t.Context(), ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "idle", next.Driver)
	require.Equal(t, target.ControlID, next.ControlID)
}
