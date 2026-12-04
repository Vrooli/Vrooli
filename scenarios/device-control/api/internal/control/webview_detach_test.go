package control

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	devicedomain "device-control/internal/devices"
	"device-control/strategy"
	"device-control/strategy/fakes"
	strategyregistry "device-control/strategy/registry"
	"github.com/stretchr/testify/require"
	repocontract "github.com/vrooli/repo-contract-go"
	_ "modernc.org/sqlite"
)

type webViewDetachFixture struct {
	*fakes.Strategy
	endpoint  strategy.WebViewEndpoint
	attached  int
	detached  []strategy.WebViewEndpoint
	detachErr error
}

type durableWebViewTrace struct {
	mu                sync.Mutex
	detached          []strategy.WebViewEndpoint
	detachErr         error
	entered           chan struct{}
	release           chan struct{}
	forward           bool
	forwardEndpoint   strategy.WebViewEndpoint
	crashAt           string
	checkJournal      func() bool
	preflightConflict bool
	activationErr     error
	activationEntered chan struct{}
	activationRelease chan struct{}
}

type durableWebViewFixture struct {
	*fakes.Strategy
	endpoint strategy.WebViewEndpoint
	trace    *durableWebViewTrace
}

func (f *durableWebViewFixture) AttachWebView(context.Context, string) (strategy.WebViewEndpoint, error) {
	return f.endpoint, nil
}

func (f *durableWebViewFixture) PrepareWebViewAttach(_ context.Context, packageName string) (strategy.WebViewEndpoint, error) {
	endpoint := f.endpoint
	endpoint.Package = packageName
	endpoint.RendererID, endpoint.RendererURL = "", ""
	return endpoint, nil
}

func (f *durableWebViewFixture) ActivateWebViewAttach(_ context.Context, endpoint strategy.WebViewEndpoint) (strategy.WebViewEndpoint, error) {
	if f.trace.checkJournal != nil && !f.trace.checkJournal() {
		panic("activation occurred before durable journal insert")
	}
	if f.trace.activationEntered != nil {
		f.trace.activationEntered <- struct{}{}
		<-f.trace.activationRelease
	}
	f.trace.mu.Lock()
	if f.trace.preflightConflict {
		f.trace.mu.Unlock()
		return strategy.WebViewEndpoint{}, &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageForwardPreflight, Err: errors.New("synthetic pre-existing mapping")}
	}
	if f.trace.crashAt == "before-forward" {
		f.trace.mu.Unlock()
		panic("synthetic process crash before forward command")
	}
	f.trace.forward = true
	f.trace.forwardEndpoint = endpoint
	if f.trace.crashAt == "after-forward" {
		f.trace.mu.Unlock()
		panic("synthetic process crash after forward creation")
	}
	if f.trace.activationErr != nil {
		err := f.trace.activationErr
		f.trace.mu.Unlock()
		return strategy.WebViewEndpoint{}, err
	}
	f.trace.mu.Unlock()
	endpoint.RendererID = f.endpoint.RendererID
	endpoint.RendererURL = f.endpoint.RendererURL
	return endpoint, nil
}

func (f *durableWebViewFixture) InspectWebViewForward(_ context.Context, endpoint strategy.WebViewEndpoint) (strategy.WebViewForwardInspection, error) {
	f.trace.mu.Lock()
	defer f.trace.mu.Unlock()
	if !f.trace.forward {
		return strategy.WebViewForwardAbsent, nil
	}
	current := f.trace.forwardEndpoint
	if current.Package == endpoint.Package && current.Socket == endpoint.Socket && current.CDPEndpoint == endpoint.CDPEndpoint {
		return strategy.WebViewForwardMatches, nil
	}
	return strategy.WebViewForwardReused, nil
}

func TestWebViewDetachWaitsForTransactionalActivationToFinish(t *testing.T) {
	db, err := sql.Open("sqlite", "file:webview-activation-fence-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", RendererID: "fixture-page", RendererURL: "https://synthetic.test", Transport: "adb-forward"}
	trace := &durableWebViewTrace{activationEntered: make(chan struct{}, 1), activationRelease: make(chan struct{})}
	fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: trace}
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	require.NoError(t, svc.SetWebViewBrokerDirectory(t.TempDir()))
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{ID: "synthetic-phone", StrategyID: fixture.ID(), Serial: "fixture-serial", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: fixture.ID(), Endpoint: "fixture-serial", Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}}}})
	lease, err := svc.Acquire("synthetic-phone", "fixture-owner", time.Minute)
	require.NoError(t, err)
	type attachResult struct {
		endpoint WebViewAttachment
		err      error
	}
	attached := make(chan attachResult, 1)
	go func() {
		value, err := svc.AttachWebView(context.Background(), "synthetic-phone", "fixture-owner", lease.LeaseToken, endpoint.Package, "usb")
		attached <- attachResult{value, err}
	}()
	<-trace.activationEntered
	// Recovery listing now shares the owner-broker lock and intentionally waits
	// for activation to settle. Read the already-journaled ID here so this test
	// can independently prove public detach waits behind the same fence.
	svc.mu.Lock()
	var attachmentID string
	for id, item := range svc.webViewAttachments {
		if item.deviceID == "synthetic-phone" {
			attachmentID = id
		}
	}
	svc.mu.Unlock()
	require.NotEmpty(t, attachmentID)
	detached := make(chan error, 1)
	go func() {
		_, detachErr := svc.DetachWebView(context.Background(), "synthetic-phone", "fixture-owner", attachmentID)
		detached <- detachErr
	}()
	select {
	case detachErr := <-detached:
		t.Fatalf("detach crossed the activation broker fence: %v", detachErr)
	case <-time.After(20 * time.Millisecond):
	}
	trace.mu.Lock()
	require.Empty(t, trace.detached)
	trace.mu.Unlock()
	close(trace.activationRelease)
	result := <-attached
	require.NoError(t, result.err)
	require.Equal(t, attachmentID, result.endpoint.AttachmentID)
	require.NoError(t, <-detached)
	trace.mu.Lock()
	require.False(t, trace.forward)
	require.Len(t, trace.detached, 1)
	trace.mu.Unlock()
}

func TestWebViewPreflightConflictDoesNotDetachExistingExactMapping(t *testing.T) {
	db, err := sql.Open("sqlite", "file:webview-preflight-conflict-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", RendererID: "fixture-page", RendererURL: "https://synthetic.test", Transport: "adb-forward"}
	trace := &durableWebViewTrace{preflightConflict: true, forward: true, forwardEndpoint: endpoint}
	fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: trace}
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	svc.db = failWebViewJournalDeleteDB{routedDB: db}
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{ID: "synthetic-phone", StrategyID: fixture.ID(), Serial: "fixture-serial", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: fixture.ID(), Endpoint: "fixture-serial", Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}}}})
	lease, err := svc.Acquire("synthetic-phone", "fixture-owner", time.Minute)
	require.NoError(t, err)
	returned, err := svc.AttachWebView(context.Background(), "synthetic-phone", "fixture-owner", lease.LeaseToken, endpoint.Package, "usb")
	require.ErrorContains(t, err, "synthetic pre-existing mapping")
	var pending *WebViewAttachmentRecoveryError
	require.ErrorAs(t, err, &pending)
	require.Equal(t, returned.AttachmentID, pending.AttachmentID)
	recoveries, err := svc.ListWebViewAttachmentRecoveries(context.Background(), "synthetic-phone", lease.LeaseToken)
	require.NoError(t, err)
	require.Equal(t, []WebViewAttachmentRecovery{{AttachmentID: pending.AttachmentID, Phase: "ownership_conflict"}}, recoveries)
	_, err = svc.DetachWebView(context.Background(), "synthetic-phone", "fixture-owner", pending.AttachmentID)
	require.ErrorContains(t, err, "refusing to remove an unowned forward")
	trace.mu.Lock()
	require.True(t, trace.forward)
	require.Empty(t, trace.detached)
	trace.mu.Unlock()
	svc.db = db
	require.NoError(t, svc.ForgetWebViewOwnershipConflict(context.Background(), "synthetic-phone", lease.LeaseToken, pending.AttachmentID))
	var retained int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM device_control_webview_attachments`).Scan(&retained))
	require.Zero(t, retained)
}

func TestWebViewPreflightConflictPhaseUpdateFailureStaysFencedAfterRestart(t *testing.T) {
	testDir := t.TempDir()
	dbPath := filepath.Join(testDir, "device-control.sqlite")
	brokerDir := filepath.Join(testDir, "broker")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", RendererID: "fixture-page", RendererURL: "https://synthetic.test", Transport: "adb-forward"}
	trace := &durableWebViewTrace{preflightConflict: true, forward: true, forwardEndpoint: endpoint}
	fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: trace}
	registry := strategyregistry.New(fixture)
	svc, err := NewWithDB(registry, db)
	require.NoError(t, err)
	require.NoError(t, svc.SetWebViewBrokerDirectory(brokerDir))
	svc.db = failWebViewConflictPhaseUpdateDB{routedDB: db}
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{ID: "synthetic-phone", StrategyID: fixture.ID(), Serial: "fixture-serial", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: fixture.ID(), Endpoint: "fixture-serial", Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}}}})
	lease, err := svc.Acquire("synthetic-phone", "fixture-owner", time.Minute)
	require.NoError(t, err)
	returned, err := svc.AttachWebView(context.Background(), "synthetic-phone", "fixture-owner", lease.LeaseToken, endpoint.Package, "usb")
	var pending *WebViewAttachmentRecoveryError
	require.ErrorAs(t, err, &pending)
	require.Equal(t, returned.AttachmentID, pending.AttachmentID)
	require.NoError(t, db.Close())

	db, err = sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()
	restarted, err := NewWithDB(registry, db)
	require.NoError(t, err)
	require.NoError(t, restarted.SetWebViewBrokerDirectory(brokerDir))
	recoveries, err := restarted.ListWebViewAttachmentRecoveries(context.Background(), "synthetic-phone", lease.LeaseToken)
	require.NoError(t, err)
	require.Equal(t, []WebViewAttachmentRecovery{{AttachmentID: pending.AttachmentID, Phase: "ownership_conflict"}}, recoveries)
	_, err = restarted.DetachWebView(context.Background(), "synthetic-phone", "fixture-owner", pending.AttachmentID)
	require.ErrorContains(t, err, "refusing to remove an unowned forward")
	trace.mu.Lock()
	require.True(t, trace.forward, "the pre-existing exact forward remains intact")
	require.Empty(t, trace.detached, "recovery never asks the adapter to remove the ambiguous forward")
	trace.mu.Unlock()
}

func TestWebViewAttachReturnsOwnerRecoveryHandleWhenCleanupFails(t *testing.T) {
	db, err := sql.Open("sqlite", "file:webview-pending-cleanup-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", RendererID: "fixture-page", RendererURL: "https://synthetic.test", Transport: "adb-forward"}
	trace := &durableWebViewTrace{activationErr: errors.New("synthetic renderer read failure"), detachErr: errors.New("synthetic forward cleanup failure")}
	fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: trace}
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{ID: "synthetic-phone", StrategyID: fixture.ID(), Serial: "fixture-serial", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: fixture.ID(), Endpoint: "fixture-serial", Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}}}})
	lease, err := svc.Acquire("synthetic-phone", "fixture-owner", time.Minute)
	require.NoError(t, err)
	returned, err := svc.AttachWebView(context.Background(), "synthetic-phone", "fixture-owner", lease.LeaseToken, endpoint.Package, "usb")
	var pending *WebViewAttachmentRecoveryError
	require.ErrorAs(t, err, &pending)
	require.Equal(t, returned.AttachmentID, pending.AttachmentID)
	require.NotEmpty(t, pending.AttachmentID)
	recoveries, err := svc.ListWebViewAttachmentRecoveries(context.Background(), "synthetic-phone", lease.LeaseToken)
	require.NoError(t, err)
	require.Equal(t, []WebViewAttachmentRecovery{{AttachmentID: pending.AttachmentID, Phase: "active"}}, recoveries)
	trace.mu.Lock()
	trace.detachErr = nil
	trace.mu.Unlock()
	_, err = svc.DetachWebView(context.Background(), "synthetic-phone", "fixture-owner", pending.AttachmentID)
	require.NoError(t, err)
}

func (f *durableWebViewFixture) RestoreWireless(_ string) strategy.Strategy {
	return &durableWebViewFixture{Strategy: fakes.New(f.ID(), strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: f.endpoint, trace: f.trace}
}

func (f *durableWebViewFixture) DetachWebView(_ context.Context, endpoint strategy.WebViewEndpoint) error {
	if f.trace.entered != nil {
		f.trace.entered <- struct{}{}
		<-f.trace.release
	}
	f.trace.mu.Lock()
	defer f.trace.mu.Unlock()
	f.trace.detached = append(f.trace.detached, endpoint)
	if f.trace.detachErr != nil {
		return f.trace.detachErr
	}
	if f.trace.forward && (f.trace.forwardEndpoint.CDPEndpoint != endpoint.CDPEndpoint || f.trace.forwardEndpoint.Socket != endpoint.Socket) {
		return errors.New("synthetic forward is owned by a different mapping")
	}
	if f.trace.forward {
		f.trace.forward = false
	}
	return nil
}

type panicOnWebViewActiveUpdateDB struct{ routedDB }

func (db panicOnWebViewActiveUpdateDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.Contains(query, "UPDATE device_control_webview_attachments SET phase") && len(args) > 0 && args[0] == "active" {
		panic("synthetic process crash before active phase commit")
	}
	return db.routedDB.ExecContext(ctx, query, args...)
}

type failWebViewJournalDeleteDB struct{ routedDB }

func (db failWebViewJournalDeleteDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.Contains(query, "DELETE FROM device_control_webview_attachments") {
		return nil, errors.New("synthetic journal delete failure")
	}
	return db.routedDB.ExecContext(ctx, query, args...)
}

type failWebViewConflictPhaseUpdateDB struct{ routedDB }

func (db failWebViewConflictPhaseUpdateDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.Contains(query, "UPDATE device_control_webview_attachments SET phase") && len(args) > 0 && args[0] == "ownership_conflict" {
		return nil, errors.New("synthetic conflict-phase update failure")
	}
	return db.routedDB.ExecContext(ctx, query, args...)
}

func TestWebViewAttachmentCleanupSurvivesServiceRestart(t *testing.T) {
	testDir := t.TempDir()
	dbPath := filepath.Join(testDir, "device-control.sqlite")
	brokerDir := filepath.Join(testDir, "broker")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	trace := &durableWebViewTrace{}
	fixture := &durableWebViewFixture{
		Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach),
		endpoint: strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", RendererID: "fixture-page", RendererURL: "https://synthetic.test", Transport: "adb-forward"},
		trace:    trace,
	}
	registry := strategyregistry.New(fixture)
	svc, err := NewWithDB(registry, db)
	require.NoError(t, err)
	require.NoError(t, svc.SetWebViewBrokerDirectory(brokerDir))
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{ID: "synthetic-phone", StrategyID: fixture.ID(), Serial: "fixture-serial", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now,
		Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: fixture.ID(), Endpoint: "fixture-serial", Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}}}})
	lease, err := svc.Acquire("synthetic-phone", "fixture-owner", time.Minute)
	require.NoError(t, err)
	attachment, err := svc.AttachWebView(context.Background(), "synthetic-phone", "fixture-owner", lease.LeaseToken, "com.example.synthetic", "usb")
	require.NoError(t, err)
	require.NotEmpty(t, attachment.AttachmentID)
	_, err = svc.Release(lease.ID)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	// A fresh SQLite connection and distinct adapter instance model service reconstruction.
	db, err = sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()
	restartedFixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: fixture.endpoint, trace: trace}
	restarted, err := NewWithDB(strategyregistry.New(restartedFixture), db)
	require.NoError(t, err)
	require.NoError(t, restarted.SetWebViewBrokerDirectory(brokerDir))
	_, err = restarted.DetachWebView(context.Background(), "synthetic-phone", "other-owner", attachment.AttachmentID)
	require.ErrorContains(t, err, "not owned")
	trace.mu.Lock()
	require.Empty(t, trace.detached)
	trace.mu.Unlock()
	trace.mu.Lock()
	trace.detachErr = errors.New("synthetic removal timeout")
	trace.mu.Unlock()
	_, err = restarted.DetachWebView(context.Background(), "synthetic-phone", "fixture-owner", attachment.AttachmentID)
	require.ErrorContains(t, err, "synthetic removal timeout")
	var retained int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM device_control_webview_attachments WHERE attachment_id = ?`, attachment.AttachmentID).Scan(&retained))
	require.Equal(t, 1, retained, "failed cleanup must remain durable for retry")
	trace.mu.Lock()
	trace.detachErr = nil
	trace.entered = make(chan struct{}, 1)
	trace.release = make(chan struct{})
	trace.mu.Unlock()
	first := make(chan error, 1)
	go func() {
		result, err := restarted.DetachWebView(context.Background(), "synthetic-phone", "fixture-owner", attachment.AttachmentID)
		if err == nil && !result.Detached {
			err = errors.New("first concurrent detach did not complete")
		}
		first <- err
	}()
	<-trace.entered
	secondStarted := make(chan struct{})
	second := make(chan error, 1)
	go func() {
		close(secondStarted)
		_, err := restarted.DetachWebView(context.Background(), "synthetic-phone", "fixture-owner", attachment.AttachmentID)
		second <- err
	}()
	<-secondStarted
	close(trace.release)
	require.NoError(t, <-first)
	require.ErrorContains(t, <-second, "unknown or not owned")
	trace.mu.Lock()
	require.Len(t, trace.detached, 2)
	require.Equal(t, "http://127.0.0.1:43124", trace.detached[1].CDPEndpoint)
	trace.mu.Unlock()
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM device_control_webview_attachments WHERE attachment_id = ?`, attachment.AttachmentID).Scan(&retained))
	require.Zero(t, retained)
}

func TestWebViewActivationCrashBoundariesNeverDetachUncertainMappings(t *testing.T) {
	for _, crashAt := range []string{"before-forward", "after-forward", "before-active-commit"} {
		t.Run(crashAt, func(t *testing.T) {
			testDir := t.TempDir()
			dbPath := filepath.Join(testDir, "device-control.sqlite")
			brokerDir := filepath.Join(testDir, "broker")
			db, err := sql.Open("sqlite", dbPath)
			require.NoError(t, err)
			trace := &durableWebViewTrace{crashAt: crashAt}
			fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", RendererID: "fixture-page", RendererURL: "https://synthetic.test", Transport: "adb-forward"}, trace: trace}
			svc, err := NewWithDB(strategyregistry.New(fixture), db)
			require.NoError(t, err)
			require.NoError(t, svc.SetWebViewBrokerDirectory(brokerDir))
			now := time.Now().UTC()
			capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
			svc.devices.Upsert(devicedomain.Record{ID: "synthetic-phone", StrategyID: fixture.ID(), Serial: "fixture-serial", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: fixture.ID(), Endpoint: "fixture-serial", Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}}}})
			lease, err := svc.Acquire("synthetic-phone", "fixture-owner", time.Minute)
			require.NoError(t, err)
			trace.checkJournal = func() bool {
				var count int
				return db.QueryRow(`SELECT COUNT(*) FROM device_control_webview_attachments WHERE device_id = ? AND actor = ? AND phase = 'activating'`, "synthetic-phone", "fixture-owner").Scan(&count) == nil && count == 1
			}
			if crashAt == "before-active-commit" {
				svc.db = panicOnWebViewActiveUpdateDB{routedDB: db}
			}
			func() {
				defer func() { require.NotNil(t, recover(), "the configured crash point must terminate the attach request") }()
				_, _ = svc.AttachWebView(context.Background(), "synthetic-phone", "fixture-owner", lease.LeaseToken, "com.example.synthetic", "usb")
			}()
			require.NoError(t, db.Close())

			db, err = sql.Open("sqlite", dbPath)
			require.NoError(t, err)
			defer db.Close()
			trace.crashAt, trace.checkJournal = "", nil
			restartedFixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: fixture.endpoint, trace: trace}
			restarted, err := NewWithDB(strategyregistry.New(restartedFixture), db)
			require.NoError(t, err)
			require.NoError(t, restarted.SetWebViewBrokerDirectory(brokerDir))
			recoveries, err := restarted.ListWebViewAttachmentRecoveries(context.Background(), "synthetic-phone", lease.LeaseToken)
			require.NoError(t, err)
			require.Len(t, recoveries, 1)
			require.Equal(t, "activating", recoveries[0].Phase)
			_, err = restarted.ListWebViewAttachmentRecoveries(context.Background(), "synthetic-phone", "other-owner")
			require.Error(t, err)
			_, err = restarted.DetachWebView(context.Background(), "synthetic-phone", "fixture-owner", recoveries[0].AttachmentID)
			if crashAt == "before-forward" {
				require.NoError(t, err, "readback proves there is no forward to remove")
			} else {
				require.ErrorContains(t, err, "outcome is uncertain")
			}
			var retained int
			require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM device_control_webview_attachments WHERE attachment_id = ?`, recoveries[0].AttachmentID).Scan(&retained))
			if crashAt == "before-forward" {
				require.Zero(t, retained, "confirmed absent mapping permits removing only its journal")
			} else {
				require.Equal(t, 1, retained, "uncertain mapping must remain available for owner reconciliation")
			}
			trace.mu.Lock()
			require.Equal(t, crashAt != "before-forward", trace.forward)
			require.Empty(t, trace.detached, "uncertain mappings are never removed by automatic recovery")
			trace.mu.Unlock()
		})
	}
}

func TestWebViewCleanupJournalRestoresWirelessAdapterAfterRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "device-control.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	trace := &durableWebViewTrace{forward: true, forwardEndpoint: strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", Transport: "adb-forward"}}
	base := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: trace.forwardEndpoint, trace: trace}
	svc, err := NewWithDB(strategyregistry.New(base), db)
	require.NoError(t, err)
	require.NoError(t, svc.persistTransportState(context.Background(), transportState{DeviceID: "wireless-phone", Serial: "wireless-serial", StrategyID: "android-adb", Transport: "wireless", Endpoint: "192.0.2.10:5555", UpdatedAt: time.Now().UTC()}))
	endpoint, err := svc.registerWebViewAttachment(context.Background(), ownedWebViewAttachment{endpoint: trace.forwardEndpoint, deviceID: "wireless-phone", actor: "fixture-owner", leaseID: "old-lease", transport: "wireless", strategyID: "android-adb", serial: "wireless-serial", phase: "active"})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	db, err = sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()
	restartedBase := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: trace.forwardEndpoint, trace: trace}
	restarted, err := NewWithDB(strategyregistry.New(restartedBase), db)
	require.NoError(t, err)
	result, err := restarted.DetachWebView(context.Background(), "wireless-phone", "fixture-owner", endpoint.AttachmentID)
	require.NoError(t, err)
	require.True(t, result.Detached)
	trace.mu.Lock()
	require.False(t, trace.forward)
	trace.mu.Unlock()
}

func (f *webViewDetachFixture) AttachWebView(context.Context, string) (strategy.WebViewEndpoint, error) {
	f.attached++
	return f.endpoint, nil
}

func (f *webViewDetachFixture) DetachWebView(_ context.Context, endpoint strategy.WebViewEndpoint) error {
	f.detached = append(f.detached, endpoint)
	return f.detachErr
}

func TestWebViewAttachmentHasOwnerBoundDetachAfterLeaseRelease(t *testing.T) {
	fixture := &webViewDetachFixture{
		Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach),
		endpoint: strategy.WebViewEndpoint{Package: "com.example.app", Socket: "webview_devtools_remote_1234", CDPEndpoint: "http://127.0.0.1:43123", RendererID: "renderer-1", RendererURL: "https://example.test", Transport: "adb-forward"},
	}
	svc := New(strategyregistry.New(fixture))
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{
		ID: "phone", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: now, Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: fixture.ID(), Endpoint: "serial-1", Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}}},
	})
	lease, err := svc.Acquire("phone", "operator", time.Minute)
	require.NoError(t, err)

	_, err = svc.AttachWebView(context.Background(), "phone", "other-actor", lease.LeaseToken, "com.example.app", "usb")
	require.ErrorContains(t, err, "owned by another actor")
	require.Zero(t, fixture.attached)

	attachment, err := svc.AttachWebView(context.Background(), "phone", "operator", lease.LeaseToken, "com.example.app", "usb")
	require.NoError(t, err)
	require.NotEmpty(t, attachment.AttachmentID)
	require.Equal(t, "https://example.test", attachment.RendererURL, "renderer metadata exposes origin only")

	_, err = svc.AttachWebView(context.Background(), "phone", "operator", lease.LeaseToken, "com.example.app", "usb")
	require.ErrorContains(t, err, "already has an attached WebView")
	require.Equal(t, 1, fixture.attached)

	_, err = svc.Release(lease.ID)
	require.NoError(t, err)
	_, err = svc.DetachWebView(context.Background(), "phone", "someone-else", attachment.AttachmentID)
	require.ErrorContains(t, err, "not owned")
	require.Empty(t, fixture.detached)
	_, err = svc.DetachWebView(context.Background(), "other-device", "operator", attachment.AttachmentID)
	require.ErrorContains(t, err, "not owned")
	require.Empty(t, fixture.detached)

	fixture.detachErr = errors.New("synthetic forward removal failure")
	_, err = svc.DetachWebView(context.Background(), "phone", "operator", attachment.AttachmentID)
	require.ErrorContains(t, err, "synthetic forward removal failure")
	require.Len(t, fixture.detached, 1)
	fixture.detachErr = nil
	result, err := svc.DetachWebView(context.Background(), "phone", "operator", attachment.AttachmentID)
	require.NoError(t, err)
	require.True(t, result.Detached)
	require.Len(t, fixture.detached, 2)
	require.Equal(t, attachment.AttachmentID, fixture.detached[1].AttachmentID)

	audits := svc.AuditContext(context.Background())
	require.Len(t, audits, 3)
	require.Equal(t, "webview-attach", audits[0].Verb)
	require.Equal(t, "webview-detach", audits[1].Verb)
	require.Equal(t, "failure", audits[1].Outcome)
	require.Equal(t, "success", audits[2].Outcome)
	for _, audit := range audits {
		require.NotContains(t, audit.Details, "renderer_url")
		require.NotContains(t, audit.Details, "do-not-audit")
	}
}

func TestWebViewBrokerSerializesTwoServiceVariantsAndWrongOwner(t *testing.T) {
	testDir := t.TempDir()
	brokerDir := filepath.Join(testDir, "shared-host-state", "webview-broker")
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", RendererID: "fixture-page", RendererURL: "https://synthetic.test", Transport: "adb-forward"}
	firstTrace := &durableWebViewTrace{activationEntered: make(chan struct{}, 1), activationRelease: make(chan struct{})}
	firstFixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: firstTrace}
	firstDB, err := sql.Open("sqlite", filepath.Join(testDir, "live.db"))
	require.NoError(t, err)
	defer firstDB.Close()
	first, err := NewWithDB(strategyregistry.New(firstFixture), firstDB)
	require.NoError(t, err)
	require.NoError(t, first.SetWebViewBrokerDirectory(brokerDir))
	setupWebViewBrokerTestDevice(t, first, firstFixture, "variant-device")
	firstLease, err := first.Acquire("variant-device", "owner-a", time.Minute)
	require.NoError(t, err)

	type attachOutcome struct {
		attachment WebViewAttachment
		err        error
	}
	firstResult := make(chan attachOutcome, 1)
	go func() {
		attachment, attachErr := first.AttachWebView(context.Background(), "variant-device", "owner-a", firstLease.LeaseToken, endpoint.Package, "usb")
		firstResult <- attachOutcome{attachment: attachment, err: attachErr}
	}()
	<-firstTrace.activationEntered

	secondTrace := &durableWebViewTrace{}
	secondFixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: secondTrace}
	secondDB, err := sql.Open("sqlite", filepath.Join(testDir, "candidate.db"))
	require.NoError(t, err)
	defer secondDB.Close()
	second, err := NewWithDB(strategyregistry.New(secondFixture), secondDB)
	require.NoError(t, err)
	require.NoError(t, second.SetWebViewBrokerDirectory(brokerDir))
	setupWebViewBrokerTestDevice(t, second, secondFixture, "variant-device")
	secondLease, err := second.Acquire("variant-device", "owner-b", time.Minute)
	require.NoError(t, err)

	secondResult := make(chan error, 1)
	go func() {
		_, attachErr := second.AttachWebView(context.Background(), "variant-device", "owner-b", secondLease.LeaseToken, endpoint.Package, "usb")
		secondResult <- attachErr
	}()
	select {
	case err := <-secondResult:
		t.Fatalf("second variant crossed the shared broker while activation was in flight: %v", err)
	case <-time.After(30 * time.Millisecond):
	}

	close(firstTrace.activationRelease)
	firstAttached := <-firstResult
	require.NoError(t, firstAttached.err)
	require.ErrorContains(t, <-secondResult, "outstanding brokered WebView attachment")
	secondTrace.mu.Lock()
	require.False(t, secondTrace.forward, "candidate variant must not activate a second mapping")
	require.Empty(t, secondTrace.detached)
	secondTrace.mu.Unlock()

	recoveries, err := second.ListWebViewAttachmentRecoveries(context.Background(), "variant-device", secondLease.LeaseToken)
	require.NoError(t, err)
	require.Empty(t, recoveries, "another actor cannot recover the first owner's ID")
	_, err = second.DetachWebView(context.Background(), "variant-device", "owner-b", firstAttached.attachment.AttachmentID)
	require.ErrorContains(t, err, "not owned")
	secondTrace.mu.Lock()
	require.Empty(t, secondTrace.detached, "wrong-owner detach must never reach the adapter")
	secondTrace.mu.Unlock()

	recoveries, err = first.ListWebViewAttachmentRecoveries(context.Background(), "variant-device", firstLease.LeaseToken)
	require.NoError(t, err)
	require.Len(t, recoveries, 1)
	result, err := first.DetachWebView(context.Background(), "variant-device", "owner-a", recoveries[0].AttachmentID)
	require.NoError(t, err)
	require.True(t, result.Detached)
}

func setupWebViewBrokerTestDevice(t *testing.T, svc *Service, fixture *durableWebViewFixture, deviceID string) {
	t.Helper()
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{
		ID: deviceID, StrategyID: fixture.ID(), Serial: "fixture-serial", Transport: "usb",
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now,
		Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: fixture.ID(), Endpoint: "fixture-serial", Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}}},
	})
}

func TestWebViewBrokerLockSerializesAcrossProcesses(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_WEBVIEW_LOCK_HELPER") == "1" {
		dir := os.Getenv("DEVICE_CONTROL_WEBVIEW_LOCK_DIR")
		ready := os.Getenv("DEVICE_CONTROL_WEBVIEW_LOCK_READY")
		releasePath := os.Getenv("DEVICE_CONTROL_WEBVIEW_LOCK_RELEASE")
		svc := newService(strategyregistry.New(), nil)
		if err := svc.SetWebViewBrokerDirectory(dir); err != nil {
			t.Fatal(err)
		}
		unlock, err := svc.lockWebViewAttach(context.Background(), "cross-process-device")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ready, []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
		for {
			if _, err := os.Stat(releasePath); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		unlock()
		return
	}

	testDir := t.TempDir()
	brokerDir := filepath.Join(testDir, "shared-host-state", "webview-broker")
	readyPath := filepath.Join(testDir, "ready")
	releasePath := filepath.Join(testDir, "release")
	cmd := exec.Command(os.Args[0], "-test.run=^TestWebViewBrokerLockSerializesAcrossProcesses$")
	cmd.Env = append(os.Environ(),
		"DEVICE_CONTROL_WEBVIEW_LOCK_HELPER=1",
		"DEVICE_CONTROL_WEBVIEW_LOCK_DIR="+brokerDir,
		"DEVICE_CONTROL_WEBVIEW_LOCK_READY="+readyPath,
		"DEVICE_CONTROL_WEBVIEW_LOCK_RELEASE="+releasePath,
	)
	require.NoError(t, cmd.Start())
	helperWaited := false
	defer func() {
		_ = os.WriteFile(releasePath, []byte("release"), 0o600)
		if !helperWaited {
			_ = cmd.Wait()
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(readyPath); err == nil {
			break
		}
		require.Less(t, time.Now(), deadline, "lock helper did not become ready")
		time.Sleep(5 * time.Millisecond)
	}

	second := newService(strategyregistry.New(), nil)
	require.NoError(t, second.SetWebViewBrokerDirectory(brokerDir))
	acquired := make(chan error, 1)
	go func() {
		unlock, err := second.lockWebViewAttach(context.Background(), "cross-process-device")
		if err == nil {
			unlock()
		}
		acquired <- err
	}()
	select {
	case err := <-acquired:
		t.Fatalf("second process acquired a lock held by the helper: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, os.WriteFile(releasePath, []byte("release"), 0o600))
	require.NoError(t, <-acquired)
	require.NoError(t, cmd.Wait())
	helperWaited = true
}

func TestDefaultWebViewBrokerDirectoryIgnoresVariantStorageRoot(t *testing.T) {
	variantRoot := filepath.Join(t.TempDir(), "candidate-storage")
	t.Setenv("VROOLI_STORAGE_ROOT", variantRoot)
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	stateRoot, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	require.NoError(t, err)
	want := filepath.Join(stateRoot, "locks", "device-control-webview")
	got, err := DefaultWebViewBrokerDirectory()
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.NotContains(t, got, variantRoot, "candidate-specific scenario roots must not split the shared ADB broker")
}

func TestWebViewBrokerDoesNotClaimOrRemoveExternalMapping(t *testing.T) {
	testDir := t.TempDir()
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", RendererID: "fixture-page", RendererURL: "https://synthetic.test", Transport: "adb-forward"}
	trace := &durableWebViewTrace{preflightConflict: true, forward: true, forwardEndpoint: endpoint}
	fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: trace}
	db, err := sql.Open("sqlite", filepath.Join(testDir, "candidate.db"))
	require.NoError(t, err)
	defer db.Close()
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	brokerDir := filepath.Join(testDir, "host-state", "webview-broker")
	require.NoError(t, svc.SetWebViewBrokerDirectory(brokerDir))
	setupWebViewBrokerTestDevice(t, svc, fixture, "external-map-device")
	lease, err := svc.Acquire("external-map-device", "owner-a", time.Minute)
	require.NoError(t, err)

	_, err = svc.AttachWebView(context.Background(), "external-map-device", "owner-a", lease.LeaseToken, endpoint.Package, "usb")
	require.ErrorContains(t, err, "synthetic pre-existing mapping")
	record, readErr := svc.readWebViewBrokerRecord("external-map-device")
	require.NoError(t, readErr)
	require.Nil(t, record, "the broker must release only its side-effect-free conflict intent")
	trace.mu.Lock()
	require.True(t, trace.forward, "the external mapping remains present")
	require.Empty(t, trace.detached, "an external mapping is never removed as a side effect of attach conflict")
	trace.mu.Unlock()
}
