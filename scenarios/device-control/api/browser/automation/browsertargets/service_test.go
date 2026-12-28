package browsertargets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

var ownerA = strings.Repeat("a", 64)
var ownerB = strings.Repeat("b", 64)

type simulatedBrowser struct {
	id, execution, lease string
	url                  string
	storage              json.RawMessage
	reused, missing      bool
	releaseErr           error
	navigateErr          error
	releases, inputs     int
	navigations          []string
	viewportPage         string
	viewportRequests     []ViewportSize
	viewportReceipt      *driver.UpdateViewportResponse
}

func (b *simulatedBrowser) FirstPartyExtensions() map[string]string { return nil }
func (b *simulatedBrowser) ID() string                              { return b.id }
func (b *simulatedBrowser) OwnerIdentity() (string, string)         { return b.execution, b.lease }
func (b *simulatedBrowser) InitialDriverPageID() string             { return "page" }
func (b *simulatedBrowser) ReusedOnAdmission() bool                 { return b.reused }

func (b *simulatedBrowser) GetFrame(context.Context, string) (*driver.GetFrameResponse, error) {
	if b.missing {
		return nil, &driver.Error{Status: http.StatusNotFound}
	}
	return &driver.GetFrameResponse{
		Source: &driver.FrameSource{SessionID: b.id, ExecutionID: b.execution, LeaseID: b.lease, PageID: b.InitialDriverPageID()},
		Mime:   "image/jpeg", Image: "data:image/jpeg;base64,/9j/2Q==", Width: 1280, Height: 720, PageURL: b.url,
		ContentHash: "0189bd10972299c37e1a104a42a44ece",
	}, nil
}

func (b *simulatedBrowser) GetNavigationState(context.Context, string) (*driver.NavigationStateResponse, error) {
	if b.missing {
		return nil, &driver.Error{Status: http.StatusNotFound}
	}
	return &driver.NavigationStateResponse{SessionID: b.id, URL: b.url}, nil
}

func (b *simulatedBrowser) GetStorageState(context.Context) (json.RawMessage, error) {
	return b.storage, nil
}

func (b *simulatedBrowser) Navigate(_ context.Context, address string, _ ...session.NavigateOption) (*driver.NavigateResponse, error) {
	if b.navigateErr != nil {
		return nil, b.navigateErr
	}
	b.url = address
	b.navigations = append(b.navigations, address)
	return &driver.NavigateResponse{SessionID: b.id, DriverPageID: b.InitialDriverPageID(), URL: b.url}, nil
}

func (b *simulatedBrowser) UpdateViewport(_ context.Context, width, height int, pageID string) (*driver.UpdateViewportResponse, error) {
	b.viewportPage = pageID
	b.viewportRequests = append(b.viewportRequests, ViewportSize{width, height})
	if b.viewportReceipt != nil {
		return b.viewportReceipt, nil
	}
	return &driver.UpdateViewportResponse{SessionID: b.id, DriverPageID: pageID, Width: width, Height: height}, nil
}

func (b *simulatedBrowser) ForwardInput(context.Context, []byte) (*driver.ForwardInputResponse, error) {
	b.inputs++
	return &driver.ForwardInputResponse{Status: "ok", AppliedSequence: uint64(b.inputs)}, nil
}

func (b *simulatedBrowser) ReleaseInput(context.Context) error {
	b.releases++
	return b.releaseErr
}

func (b *simulatedBrowser) Close(context.Context) error { b.missing = true; return nil }

func newTestService(t *testing.T, root string) (*Service, *[]*simulatedBrowser) {
	t.Helper()
	all := new([]*simulatedBrowser)
	var mu sync.Mutex
	logger := logrus.New()
	repo := func(owner string) *profiles.FileRepository {
		return profiles.NewFileRepositoryWithConfig(filepath.Join(root, owner), logger,
			profiles.FileRepositoryConfig{Authority: testutil.ProfileCredentialAuthority})
	}
	historyCtx, cancelHistory := context.WithCancel(context.Background())
	svc := &Service{
		historyCtx: historyCtx, cancelHistory: cancelHistory,
		repository: func(owner string) profiles.Repository {
			return repo(owner)
		},
		start: func(_ context.Context, spec session.Spec) (browser, error) {
			mu.Lock()
			defer mu.Unlock()
			b := &simulatedBrowser{id: uuid.NewString(), execution: spec.ExecutionID.String(), lease: uuid.NewString(), url: "about:blank", storage: spec.StorageState}
			if len(b.storage) == 0 {
				b.storage = json.RawMessage(`{"cookies":[],"origins":[]}`)
			}
			*all = append(*all, b)
			return b, nil
		},
		now: time.Now, log: logger, targets: make(map[uuid.UUID]*runtimeTarget),
		history: historyRepository{root: root, profile: repo},
	}
	t.Cleanup(svc.stopHistory)
	return svc, all
}

func TestDefaultAndNewBrowserHaveIndependentDurableProfiles(t *testing.T) {
	root := t.TempDir()
	svc, browsers := newTestService(t, root)
	ctx := t.Context()
	one, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	require.Equal(t, "ready", one.Availability)
	require.Equal(t, "idle", one.Driver)
	require.Empty(t, one.LeaseID)

	two, err := svc.Create(ctx, ownerA, "Research", "request-1")
	require.NoError(t, err)
	require.NotEqual(t, one.ID, two.ID)
	repeated, err := svc.Create(ctx, ownerA, "Research", "request-1")
	require.NoError(t, err)
	require.Equal(t, two.ID, repeated.ID)
	require.Len(t, *browsers, 2)
	require.NotEqual(t, (*browsers)[0].execution, (*browsers)[1].execution)
	require.ErrorIs(t, func() error { _, err := svc.Open(ctx, ownerB, one.ID); return err }(), ErrNotFound)
	foreign, err := svc.List(ownerB)
	require.NoError(t, err)
	require.Empty(t, foreign)

	claimed, err := svc.Claim(ctx, ownerA, one.ID, "")
	require.NoError(t, err)
	_, err = svc.Navigate(ctx, ownerA, one.ID, claimed.LeaseID, "https://example.test/working")
	require.NoError(t, err)
	(*browsers)[0].storage = json.RawMessage(`{"cookies":[{"name":"example","value":"state"}],"origins":[]}`)
	svc.Flush(ctx)
	require.True(t, (*browsers)[0].missing)
	require.True(t, (*browsers)[1].missing)

	restarted, restored := newTestService(t, root)
	roster, err := restarted.List(ownerA)
	require.NoError(t, err)
	require.Len(t, roster, 2)
	require.Equal(t, "offline", roster[0].Availability)
	after, err := restarted.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	require.Equal(t, one.ID, after.ID)
	require.Equal(t, "https://example.test/working", after.URL)
	require.Equal(t, (*browsers)[0].execution, (*restored)[0].execution)
	require.JSONEq(t, string((*browsers)[0].storage), string((*restored)[0].storage))
	other, err := restarted.Open(ctx, ownerA, two.ID)
	require.NoError(t, err)
	require.Equal(t, "about:blank", other.URL)
	require.ErrorIs(t, restarted.Release(ctx, ownerA, after.ID, claimed.LeaseID), ErrLease)
}

func TestListPrunesAbandonedUntitledProfilesAndKeepsNamedAndDefault(t *testing.T) {
	root := t.TempDir()
	svc, _ := newTestService(t, root)
	ctx := t.Context()
	now := time.Now()
	svc.now = func() time.Time { return now }
	defaultTarget, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	untitled, err := svc.Create(ctx, ownerA, "New browser", "untitled-1")
	require.NoError(t, err)
	named, err := svc.Create(ctx, ownerA, "Research", "named-1")
	require.NoError(t, err)

	// While live, and while newly created, an untitled quick browser is listed.
	live, err := svc.List(ownerA)
	require.NoError(t, err)
	require.Len(t, live, 3)

	svc.Flush(ctx)
	roster, err := svc.List(ownerA)
	require.NoError(t, err)
	require.Len(t, roster, 3) // within the grace period
	now = now.Add(abandonedProfileGrace + time.Second)
	roster, err = svc.List(ownerA)
	require.NoError(t, err)
	require.Len(t, roster, 2)
	ids := []uuid.UUID{roster[0].ID, roster[1].ID}
	require.Contains(t, ids, defaultTarget.ID)
	require.Contains(t, ids, named.ID)
	require.NotContains(t, ids, untitled.ID)

	// The abandoned profile and its history are removed from disk.
	removed, err := svc.repository(ownerA).Get(profiles.ProfileID(untitled.ID.String()))
	require.NoError(t, err)
	require.Nil(t, removed)
	_, err = os.Stat(filepath.Join(root, ownerA, "history", untitled.ID.String()))
	require.True(t, errors.Is(err, os.ErrNotExist))
}

func TestTargetLeasesFenceOtherViewersAndInterruptedRelease(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	now := time.Now()
	svc.now = func() time.Time { return now }
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	first, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	require.NotEmpty(t, first.LeaseID)
	_, err = svc.Claim(ctx, ownerA, target.ID, "")
	require.ErrorIs(t, err, ErrClaimed)
	view, err := svc.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "human", view.Driver)
	require.Empty(t, view.LeaseID)
	frame, err := svc.Frame(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, 1280, frame.Width)

	now = now.Add(claimTTL / 2)
	renewed, err := svc.Claim(ctx, ownerA, target.ID, first.LeaseID)
	require.NoError(t, err)
	require.Equal(t, first.LeaseID, renewed.LeaseID)
	require.True(t, renewed.LeaseExpires.After(*first.LeaseExpires))
	_, err = svc.Input(ctx, ownerB, target.ID, first.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.ErrorIs(t, err, ErrOffline)
	_, err = svc.Input(ctx, ownerA, target.ID, uuid.NewString(), InputEvent{Type: "keyboard", Key: "Enter"})
	require.ErrorIs(t, err, ErrLease)

	(*browsers)[0].releaseErr = context.Canceled
	require.ErrorIs(t, svc.Release(ctx, ownerA, target.ID, first.LeaseID), ErrUnavailable)
	_, err = svc.Input(ctx, ownerA, target.ID, first.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.ErrorIs(t, err, ErrLease)
	_, err = svc.Claim(ctx, ownerA, target.ID, "")
	require.ErrorIs(t, err, ErrUnavailable)
	(*browsers)[0].releaseErr = nil
	require.NoError(t, svc.Release(ctx, ownerA, target.ID, first.LeaseID))

	second, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	require.NotEqual(t, first.LeaseID, second.LeaseID)
	_, err = svc.Input(ctx, ownerA, target.ID, first.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.ErrorIs(t, err, ErrLease)
	_, err = svc.Input(ctx, ownerA, target.ID, second.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.NoError(t, err)
	now = now.Add(claimTTL)
	_, err = svc.Input(ctx, ownerA, target.ID, second.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.ErrorIs(t, err, ErrLease)
	_, err = svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	require.Equal(t, 1, (*browsers)[0].inputs)
}

func TestConcurrentDefaultOpenAndControlClaim(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	ctx := t.Context()
	const contenders = 8
	results := make(chan Target, contenders)
	failures := make(chan error, contenders)
	var group sync.WaitGroup
	for range contenders {
		group.Go(func() {
			target, err := svc.OpenDefault(ctx, ownerA)
			results <- target
			failures <- err
		})
	}
	group.Wait()
	for range contenders {
		require.NoError(t, <-failures)
		require.Equal(t, defaultID(ownerA), (<-results).ID)
	}
	require.Len(t, *browsers, 1)
	for range contenders {
		group.Go(func() {
			_, err := svc.Claim(ctx, ownerA, defaultID(ownerA), "")
			failures <- err
		})
	}
	group.Wait()
	var winners int
	for range contenders {
		if err := <-failures; errors.Is(err, ErrClaimed) {
			continue
		} else {
			require.NoError(t, err)
			winners++
		}
	}
	require.Equal(t, 1, winners)
}

func TestReattachRetainsSurvivingBrowserAndClearsOldInput(t *testing.T) {
	root := t.TempDir()
	svc, browsers := newTestService(t, root)
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	previous, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	_, err = svc.Navigate(ctx, ownerA, target.ID, previous.LeaseID, "https://example.test/saved")
	require.NoError(t, err)
	svc.maintain(ctx, false)
	current := (*browsers)[0]
	current.url = "https://example.test/still-open"
	current.reused = true
	current.releaseErr = context.DeadlineExceeded

	restarted, _ := newTestService(t, root)
	restarted.start = func(context.Context, session.Spec) (browser, error) { return current, nil }
	_, err = restarted.OpenDefault(ctx, ownerA)
	require.ErrorIs(t, err, ErrUnavailable)
	_, err = restarted.Claim(ctx, ownerA, target.ID, "")
	require.ErrorIs(t, err, ErrOffline)
	current.releaseErr = nil
	reopened, err := restarted.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	require.Equal(t, "https://example.test/still-open", reopened.URL)
	require.Equal(t, []string{"https://example.test/saved"}, current.navigations)
	require.Equal(t, 2, current.releases)

	current.missing = true
	_, err = restarted.Frame(ctx, ownerA, target.ID)
	require.ErrorIs(t, err, ErrOffline)
	list, err := restarted.List(ownerA)
	require.NoError(t, err)
	require.Equal(t, "offline", list[0].Availability)
}

func TestReopenWhenSavedPageDisappearedKeepsLastGoodAddress(t *testing.T) {
	const address = "https://example.test/preserved"
	ctx, root := t.Context(), t.TempDir()
	original, _ := newTestService(t, root)
	target, err := original.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	claim, err := original.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	_, err = original.Navigate(ctx, ownerA, target.ID, claim.LeaseID, address)
	require.NoError(t, err)
	original.Flush(ctx)

	reopening, browsers := newTestService(t, root)
	start := reopening.start
	reopening.start = func(ctx context.Context, spec session.Spec) (browser, error) {
		page, err := start(ctx, spec)
		page.(*simulatedBrowser).navigateErr = errors.New("saved page no longer available")
		return page, err
	}
	restored, err := reopening.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	require.Equal(t, "ready", restored.Availability)
	require.True(t, restored.RestoreFailed)
	reopening.Flush(ctx)
	require.True(t, (*browsers)[0].missing)

	backOnline, _ := newTestService(t, root)
	defer backOnline.Flush(ctx)
	restored, err = backOnline.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	require.False(t, restored.RestoreFailed)
	require.Equal(t, address, restored.URL)
}

func TestRetainWorkspaceAcrossOvernightHandoffWithoutRetainingInput(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	ctx := t.Context()
	now := time.Now().UTC()
	svc.now = func() time.Time { return now }
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	first, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	_, err = svc.Navigate(ctx, ownerA, target.ID, first.LeaseID, "https://example.test/waiting")
	require.NoError(t, err)
	// Idle through maintenance, exactly as when a phone goes to sleep.
	now = now.Add(8*time.Hour + time.Minute)
	svc.maintain(ctx, false)
	require.ErrorIs(t, svc.Release(ctx, ownerA, target.ID, first.LeaseID), ErrLease)
	reopened, err := svc.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, target.ID, reopened.ID)
	require.Equal(t, "idle", reopened.Driver)
	require.Len(t, *browsers, 1, "a viewer disconnect must not recreate a tab")
	require.Equal(t, "https://example.test/waiting", reopened.URL)
	now = now.Add(12*time.Hour + time.Second)
	svc.maintain(ctx, false)
	resumed, err := svc.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Len(t, *browsers, 2, "expired idle target should have been checkpointed and closed")
	require.Equal(t, reopened.ID, resumed.ID)
	require.Equal(t, reopened.URL, resumed.URL)
}

func TestWorkspaceLifetimeBounds(t *testing.T) {
	for _, raw := range []string{"", "forever", "0", "-1m", "25h"} {
		require.Equal(t, 12*time.Hour, workspaceIdleTimeout(raw, nil))
	}
	require.Equal(t, 15*time.Minute, workspaceIdleTimeout("15m", nil))
}

func TestRemoveRetiresOnlyIdleManagedTargets(t *testing.T) {
	root := t.TempDir()
	svc, browsers := newTestService(t, root)
	ctx := t.Context()
	target, err := svc.Create(ctx, ownerA, "Ephemeral benchmark", "ephemeral-1")
	require.NoError(t, err)
	require.Equal(t, "ready", target.Availability)

	claimed, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	require.ErrorIs(t, svc.Remove(ctx, ownerA, target.ID), ErrClaimed)
	list, err := svc.List(ownerA)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.False(t, (*browsers)[0].missing, "a claimed target must not be closed")

	require.ErrorIs(t, svc.Remove(ctx, ownerB, target.ID), ErrNotFound)
	require.NoError(t, svc.Release(ctx, ownerA, target.ID, claimed.LeaseID))
	historyDir := svc.history.directory(ownerA, target.ID)
	require.NoError(t, os.MkdirAll(historyDir, 0o700))
	require.NoError(t, svc.Remove(ctx, ownerA, target.ID))
	require.True(t, (*browsers)[0].missing)
	require.Nil(t, svc.lookup(ownerA, target.ID))
	list, err = svc.List(ownerA)
	require.NoError(t, err)
	require.Empty(t, list)
	profile, err := svc.repository(ownerA).Get(profiles.ProfileID(target.ID.String()))
	require.NoError(t, err)
	require.Nil(t, profile)
	_, err = os.Stat(historyDir)
	require.True(t, errors.Is(err, os.ErrNotExist))
	require.ErrorIs(t, svc.Remove(ctx, ownerA, target.ID), ErrNotFound)
}

type browserWithExtension struct{ *simulatedBrowser }

func (browserWithExtension) FirstPartyExtensions() map[string]string {
	return map[string]string{"example": "1.2"}
}

func TestManagedExtensionsBelongToReadyRuntimeOnly(t *testing.T) {
	state := runtimeTarget{browser: browserWithExtension{&simulatedBrowser{}}}
	view := state.describe(Target{}, time.Now())
	require.Equal(t, "1.2", view.ManagedExtensions["example"])
	state.browser = &simulatedBrowser{}
	require.Nil(t, state.describe(view, time.Now()).ManagedExtensions)
	state.browser = nil
	require.Nil(t, state.describe(view, time.Now()).ManagedExtensions)
}
