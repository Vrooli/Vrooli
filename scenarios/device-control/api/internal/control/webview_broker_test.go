package control

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	_ "modernc.org/sqlite"
)

func TestWebViewBrokerWriteRequiresDirectoryDurability(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "owner.json")
	syncFailure := errors.New("injected directory sync failure")
	err := atomicWriteWebViewBrokerRecordWithSync(path, []byte(`{"phase":"activating"}`), func(string) error {
		return syncFailure
	})
	require.ErrorIs(t, err, syncFailure)
	// Rename already made the record visible. A failed durability barrier is
	// surfaced to the caller, which must keep the operation fenced.
	data, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	require.JSONEq(t, `{"phase":"activating"}`, string(data))
	info, statErr := os.Stat(path)
	require.NoError(t, statErr)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestWebViewBrokerRemovalReportsDirectoryDurabilityFailure(t *testing.T) {
	dir := t.TempDir()
	svc := &Service{}
	require.NoError(t, svc.SetWebViewBrokerDirectory(dir))
	owned := ownedWebViewAttachment{
		endpoint: strategy.WebViewEndpoint{
			AttachmentID: "attachment-fsync-test", Package: "com.example.synthetic",
			Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", Transport: "adb-forward",
		},
		deviceID: "synthetic-device", actor: "synthetic-owner", leaseID: "synthetic-lease",
		transport: "usb", strategyID: "android-adb", phase: "active",
	}
	require.NoError(t, svc.writeWebViewBrokerRecord(owned))
	path, err := webViewBrokerPath(dir, owned.deviceID, ".json")
	require.NoError(t, err)
	syncFailure := errors.New("injected directory sync failure")
	svc.webViewBrokerDirSync = func(string) error { return syncFailure }

	err = svc.clearWebViewBrokerRecord(owned.deviceID, owned.endpoint.AttachmentID)
	require.ErrorIs(t, err, syncFailure)
	require.True(t, strings.Contains(err.Error(), "sync WebView broker directory after removal"))
	_, statErr := os.Stat(path)
	require.ErrorIs(t, statErr, os.ErrNotExist)
	// Removal is only used after the caller has proved no owner mapping remains
	// (or the row was side-effect-free); the error prevents claiming durable
	// completion even though the current process sees the file gone.
}

func TestWebViewRecoveryListingWaitsForBrokerOwnerTransition(t *testing.T) {
	db, err := sql.Open("sqlite", "file:webview-recovery-lock-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", Transport: "adb-forward"}
	fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: &durableWebViewTrace{}}
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	require.NoError(t, svc.SetWebViewBrokerDirectory(t.TempDir()))
	setupWebViewBrokerTestDevice(t, svc, fixture, "recovery-lock-device")
	lease, err := svc.Acquire("recovery-lock-device", "recovery-owner", time.Minute)
	require.NoError(t, err)

	unlock, err := svc.lockWebViewAttach(context.Background(), "recovery-lock-device")
	require.NoError(t, err)
	listed := make(chan error, 1)
	go func() {
		_, listErr := svc.ListWebViewAttachmentRecoveries(context.Background(), "recovery-lock-device", lease.LeaseToken)
		listed <- listErr
	}()
	select {
	case err := <-listed:
		t.Fatalf("recovery listing bypassed the broker transition lock: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	unlock()
	select {
	case err := <-listed:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("recovery listing did not continue after broker lock release")
	}
}

func TestWebViewLegacyLocalJournalIsAdoptedBeforeNewAttach(t *testing.T) {
	db, err := sql.Open("sqlite", "file:webview-legacy-adopt-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", Transport: "adb-forward"}
	fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: &durableWebViewTrace{}}
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	brokerDir := t.TempDir()
	require.NoError(t, svc.SetWebViewBrokerDirectory(brokerDir))
	setupWebViewBrokerTestDevice(t, svc, fixture, "legacy-adopt-device")
	lease, err := svc.Acquire("legacy-adopt-device", "legacy-owner", time.Minute)
	require.NoError(t, err)
	legacy, err := svc.registerWebViewAttachment(context.Background(), ownedWebViewAttachment{
		endpoint: endpoint, deviceID: "legacy-adopt-device", actor: "legacy-owner", leaseID: lease.ID,
		transport: "usb", strategyID: fixture.ID(), phase: "active",
	})
	require.NoError(t, err)

	recoveries, err := svc.ListWebViewAttachmentRecoveries(context.Background(), "legacy-adopt-device", lease.LeaseToken)
	require.NoError(t, err)
	require.Equal(t, []WebViewAttachmentRecovery{{AttachmentID: legacy.AttachmentID, Phase: "active"}}, recoveries)
	broker, err := svc.readWebViewBrokerRecord("legacy-adopt-device")
	require.NoError(t, err)
	require.NotNil(t, broker, "recovery listing should publish the legacy owner fence")
	require.Equal(t, legacy.AttachmentID, broker.AttachmentID)

	_, err = svc.AttachWebView(context.Background(), "legacy-adopt-device", "legacy-owner", lease.LeaseToken, endpoint.Package, "usb")
	require.ErrorContains(t, err, "outstanding brokered WebView attachment")
	fixture.trace.mu.Lock()
	require.False(t, fixture.trace.forward, "adoption must not create a second forward")
	fixture.trace.mu.Unlock()
}

func TestWebViewAttachStaysFencedWhenActiveRecordDirectorySyncFails(t *testing.T) {
	db, err := sql.Open("sqlite", "file:webview-broker-active-fsync-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	endpoint := strategy.WebViewEndpoint{Package: "com.example.synthetic", Socket: "webview_devtools_remote_4321", CDPEndpoint: "http://127.0.0.1:43124", Transport: "adb-forward"}
	trace := &durableWebViewTrace{}
	fixture := &durableWebViewFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), endpoint: endpoint, trace: trace}
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	brokerDir := t.TempDir()
	require.NoError(t, svc.SetWebViewBrokerDirectory(brokerDir))
	setupWebViewBrokerTestDevice(t, svc, fixture, "fsync-device")
	lease, err := svc.Acquire("fsync-device", "fsync-owner", time.Minute)
	require.NoError(t, err)

	var syncCalls atomic.Int32
	syncFailure := errors.New("injected active-record directory sync failure")
	svc.webViewBrokerDirSync = func(dir string) error {
		if syncCalls.Add(1) == 3 {
			return syncFailure
		}
		return syncWebViewBrokerDirectory(dir)
	}

	attached, attachErr := svc.AttachWebView(context.Background(), "fsync-device", "fsync-owner", lease.LeaseToken, endpoint.Package, "usb")
	require.ErrorIs(t, attachErr, syncFailure)
	require.NotEmpty(t, attached.AttachmentID)
	require.True(t, trace.forward, "activation completed before active owner-record durability failed")
	record, err := svc.readWebViewBrokerRecord("fsync-device")
	require.NoError(t, err)
	require.NotNil(t, record)
	require.Equal(t, attached.AttachmentID, record.AttachmentID)
	require.Equal(t, "active", record.Phase, "the visible owner record remains as a recovery fence")
	recoveries, err := svc.ListWebViewAttachmentRecoveries(context.Background(), "fsync-device", lease.LeaseToken)
	require.NoError(t, err)
	require.Len(t, recoveries, 1)
	require.Equal(t, attached.AttachmentID, recoveries[0].AttachmentID)
}
