package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/substrate"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type routedGuestCredentialStore struct {
	mu         sync.Mutex
	values     map[string]string
	resolveErr error
}

func newRoutedGuestCredentialStore() *routedGuestCredentialStore {
	return &routedGuestCredentialStore{values: map[string]string{}}
}

func (s *routedGuestCredentialStore) key(identity, field string) string {
	return identity + "\x00" + field
}

func (s *routedGuestCredentialStore) Provision(_ context.Context, identity, field, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[s.key(identity, field)] = value
	return nil
}

func (s *routedGuestCredentialStore) Resolve(_ context.Context, identity, field string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resolveErr != nil {
		return "", s.resolveErr
	}
	value, ok := s.values[s.key(identity, field)]
	if !ok {
		return "", errors.New("not configured")
	}
	return value, nil
}

func (s *routedGuestCredentialStore) Delete(_ context.Context, identity, field string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, s.key(identity, field))
	return nil
}

func (s *routedGuestCredentialStore) Status(_ context.Context, identity, field string) authdomain.ProviderStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.values[s.key(identity, field)]
	return authdomain.ProviderStatus{Provider: "fixture", ProviderState: "available", Configured: ok}
}

func (s *routedGuestCredentialStore) empty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.values) == 0
}

type routedGuestFixture struct {
	alive     atomic.Bool
	opened    atomic.Int32
	closed    atomic.Int32
	status    atomic.Int32
	statusOK  atomic.Bool
	openToken string
	openReach string
	mu        sync.Mutex
}

func (f *routedGuestFixture) dispatcher() *scriptedDispatch {
	f.alive.Store(true)
	d := &scriptedDispatch{}
	d.run = func(job FleetJob) FleetRun {
		switch job.Verb {
		case "guest open":
			f.opened.Add(1)
			f.mu.Lock()
			f.openReach = job.Args[0]
			for i := 0; i+1 < len(job.Args); i++ {
				if job.Args[i] == "--lease" {
					f.openToken = job.Args[i+1]
				}
			}
			f.mu.Unlock()
			raw, _ := json.Marshal(map[string]any{
				"reach_id": job.Args[0], "guest_id": "node-guest", "serial": "GUEST123",
				"name": "Temporary Android", "model": "Pixel 8",
				"plan": map[string]any{"kind": "linux-kvm", "accel": "kvm", "gpu": "swiftshader", "cores": 2, "memory_mb": 2048, "headless": true},
			})
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: string(raw)}
		case "guest status":
			f.status.Add(1)
			f.mu.Lock()
			reach, token := f.openReach, f.openToken
			f.mu.Unlock()
			if job.DeviceID != reach || job.LeaseToken != token || !job.Observation || job.NodeID != "mac-mini" {
				return FleetRun{ID: "status-bad", NodeID: job.NodeID, ExitCode: 1, Output: "guest status lost reach or node scope"}
			}
			f.statusOK.Store(true)
			raw, _ := json.Marshal(map[string]any{
				"alive": f.alive.Load(), "reach_id": job.Args[0], "guest_id": "node-guest",
				"serial": "GUEST123", "name": "Temporary Android", "model": "Pixel 8",
			})
			return FleetRun{ID: "status", NodeID: job.NodeID, ExitCode: 0, Output: string(raw)}
		case "guest close":
			f.closed.Add(1)
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0, Output: `{"closed":true}`}
		case "device describe":
			return FleetRun{ID: "describe", NodeID: job.NodeID, ExitCode: 0, Output: string(remoteGuestDescriptionFixture())}
		case "device state":
			return FleetRun{ID: "state", NodeID: job.NodeID, ExitCode: 0, Output: `{"screen_state":"on","lock_state":"unlocked"}`}
		default:
			return FleetRun{ID: "unexpected", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb}
		}
	}
	return d
}

func routedGuestPersistenceService(t *testing.T, db *sql.DB, credentials *routedGuestCredentialStore, dispatch *scriptedDispatch, poll time.Duration) *Service {
	t.Helper()
	service, err := NewWithDB(strategyregistry.New(fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)), db)
	require.NoError(t, err)
	store, err := authdomain.NewStore(db, credentials)
	require.NoError(t, err)
	service.auth = store
	service.SetFleetDispatch(dispatch)
	service.SetBridgeDeviceLeases(&mediaLeases{})
	service.SetBridgeArtifacts(&stubArtifacts{})
	service.remoteGuestPollInterval = poll
	service.guestPlacementOverride = func(context.Context) substrate.Verdict {
		return substrate.Verdict{Status: substrate.StatusRemote, Candidates: []substrate.Candidate{{
			NodeID: "mac-mini", Substrate: substrate.MacOSHVF, Transport: "bridge",
		}}}
	}
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	return service
}

func TestRoutedGuestMetadataRestoresAfterControlPlaneRestart(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "routed-guests.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	credentials := newRoutedGuestCredentialStore()
	fixture := &routedGuestFixture{}
	dispatcher := fixture.dispatcher()
	before := routedGuestPersistenceService(t, db, credentials, dispatcher, time.Hour)
	poolKey := uuid.NewString()
	guest, err := before.StartGuestRequest(ctx, GuestStartRequest{Owner: "alice", PoolKey: poolKey, Studio: true})
	require.NoError(t, err)
	reachID := guest.Target.ID
	require.Equal(t, "Temporary Android", guest.Target.Name)
	require.Equal(t, substrate.SubstrateKind("linux-kvm"), guest.Plan.Kind)
	fixture.mu.Lock()
	openedToken := fixture.openToken
	fixture.mu.Unlock()
	require.NotEmpty(t, openedToken)

	var rows int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM device_control_routed_guests WHERE reach_id=?`, reachID).Scan(&rows))
	require.Equal(t, 1, rows)
	var storedReach, nodeID, actor, serial, name, model, owner, poolKeyStored, expiresAt, bindingJSON, planJSON, createdAt string
	var studio int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT reach_id,node_id,actor,device_serial,device_name,device_model,owner,pool_key,studio,expires_at,binding_json,plan_json,created_at FROM device_control_routed_guests WHERE reach_id=?`, reachID).Scan(
		&storedReach, &nodeID, &actor, &serial, &name, &model, &owner, &poolKeyStored, &studio, &expiresAt, &bindingJSON, &planJSON, &createdAt,
	))
	for _, value := range []string{storedReach, nodeID, actor, serial, name, model, owner, poolKeyStored, expiresAt, bindingJSON, planJSON, createdAt} {
		require.NotContains(t, value, openedToken)
	}
	require.Equal(t, 1, studio)
	require.Empty(t, bindingJSON)
	require.False(t, credentials.empty())

	restartedDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = restartedDB.Close() })
	after := routedGuestPersistenceService(t, restartedDB, credentials, dispatcher, 10*time.Millisecond)
	restored, err := after.RestoreRemoteGuests(ctx)
	require.NoError(t, err)
	require.Len(t, restored, 1)
	require.Equal(t, reachID, restored[0].ReachID)
	require.Equal(t, reachID, restored[0].Guest.Target.ID)
	require.Equal(t, poolKey, restored[0].PoolKey)
	require.True(t, restored[0].Studio)
	require.Equal(t, "alice", restored[0].Owner)
	require.Equal(t, substrate.SubstrateKind("linux-kvm"), restored[0].Guest.Plan.Kind)
	record, found := restored[0].Guest.Service.devices.Get(reachID)
	require.True(t, found)
	require.Equal(t, "mac-mini", record.HostNodeID)
	require.Equal(t, "GUEST123", record.Serial)
	require.Equal(t, "Pixel 8", record.Model)
	again, err := after.RestoreRemoteGuests(ctx)
	require.NoError(t, err)
	require.Empty(t, again, "already-active restored guests must not be duplicated")

	require.Eventually(t, func() bool { return fixture.status.Load() > 0 }, time.Second, 5*time.Millisecond)
	require.True(t, fixture.statusOK.Load(), "restored liveness probe must reuse the stored reach credential and scope")
	select {
	case <-restored[0].Guest.Done:
		t.Fatal("live restored guest closed before node reported loss")
	default:
	}
	fixture.alive.Store(false)
	select {
	case <-restored[0].Guest.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("dead restored guest was not reaped by liveness polling")
	}
	require.NoError(t, restartedDB.QueryRowContext(ctx, `SELECT count(*) FROM device_control_routed_guests WHERE reach_id=?`, reachID).Scan(&rows))
	require.Zero(t, rows)
	require.True(t, credentials.empty(), "liveness loss must delete the authority-held reach token")

	// Stop the first service's watcher so no test goroutine lingers; it never
	// polled because its interval was pinned to an hour.
	require.NoError(t, guest.Close())
}

func TestRoutedGuestAgentBindingRestoresAgentTurn(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "routed-agent.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	credentials := newRoutedGuestCredentialStore()
	fixture := &routedGuestFixture{}
	dispatcher := fixture.dispatcher()
	before := routedGuestPersistenceService(t, db, credentials, dispatcher, time.Hour)
	runID := uuid.New()
	owner := "hashed-agent-owner"
	guest, err := before.StartGuestRequest(ctx, GuestStartRequest{Owner: owner, PoolKey: runID.String(), Studio: false})
	require.NoError(t, err)
	reachID := guest.Target.ID
	binding := DeviceTargetRunBinding{
		Owner: owner, TargetID: reachID, RunID: runID,
		GrantReceipt: "isolated-android:fixture-grant", ExpiresAt: time.Now().Add(time.Hour).UTC(),
	}
	require.NoError(t, guest.RecordAgentBinding(ctx, binding))

	restartedDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = restartedDB.Close() })
	after := routedGuestPersistenceService(t, restartedDB, credentials, dispatcher, time.Hour)
	restored, err := after.RestoreRemoteGuests(ctx)
	require.NoError(t, err)
	require.Len(t, restored, 1)
	require.NotNil(t, restored[0].Binding)
	require.Equal(t, binding, *restored[0].Binding)
	require.Equal(t, runID.String(), restored[0].PoolKey)
	require.False(t, restored[0].Studio)
	restoredBinding, epoch, err := restored[0].Guest.Service.DeviceTargetAgentTurn(ctx, reachID)
	require.NoError(t, err)
	require.Equal(t, binding, restoredBinding)
	require.NotEmpty(t, epoch)
	require.NoError(t, restored[0].Guest.Close())
	require.NoError(t, guest.Close())
}

func TestRoutedGuestRestoreDropsExpiredAndTokenlessRows(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "routed-invalid.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	credentials := newRoutedGuestCredentialStore()
	fixture := &routedGuestFixture{}
	service := routedGuestPersistenceService(t, db, credentials, fixture.dispatcher(), time.Hour)
	now := time.Now().UTC()
	for _, row := range []struct {
		reachID, expires string
	}{
		{"guest-expired", now.Add(-time.Minute).Format(time.RFC3339Nano)},
		{"guest-missing-token", now.Add(time.Hour).Format(time.RFC3339Nano)},
	} {
		_, err := db.ExecContext(ctx, `INSERT INTO device_control_routed_guests
 (reach_id,node_id,actor,device_serial,device_name,device_model,owner,pool_key,studio,expires_at,binding_json,plan_json,created_at)
 VALUES (?, 'mac-mini', 'actor', 'SERIAL', 'Temporary Android', '', 'alice', '', 1, ?, '', '{}', ?)`,
			row.reachID, row.expires, now.Format(time.RFC3339Nano))
		require.NoError(t, err)
	}
	restored, err := service.RestoreRemoteGuests(ctx)
	require.NoError(t, err)
	require.Empty(t, restored)
	var rows int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM device_control_routed_guests`).Scan(&rows))
	require.Zero(t, rows)
}

func TestRoutedGuestRestoreKeepsMetadataWhenCredentialProviderUnavailable(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "routed-unavailable.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	credentials := newRoutedGuestCredentialStore()
	credentials.resolveErr = fmt.Errorf("%w: keyring temporarily locked", credentialauthority.ErrProviderUnavailable)
	fixture := &routedGuestFixture{}
	service := routedGuestPersistenceService(t, db, credentials, fixture.dispatcher(), time.Hour)
	now := time.Now().UTC()
	_, err = db.ExecContext(ctx, `INSERT INTO device_control_routed_guests
 (reach_id,node_id,actor,device_serial,device_name,device_model,owner,pool_key,studio,expires_at,binding_json,plan_json,created_at)
 VALUES ('guest-deferred', 'mac-mini', 'actor', 'SERIAL', 'Temporary Android', '', 'alice', '', 1, ?, '', '{}', ?)`,
		now.Add(time.Hour).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	require.NoError(t, err)
	restored, err := service.RestoreRemoteGuests(ctx)
	require.NoError(t, err)
	require.Empty(t, restored)
	var rows int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM device_control_routed_guests WHERE reach_id='guest-deferred'`).Scan(&rows))
	require.Equal(t, 1, rows, "temporary provider faults must not discard durable routed-guest metadata")
}

func TestRoutedGuestExplicitCloseDropsPersistedMetadata(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "routed-close.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	credentials := newRoutedGuestCredentialStore()
	fixture := &routedGuestFixture{}
	dispatcher := fixture.dispatcher()
	service := routedGuestPersistenceService(t, db, credentials, dispatcher, time.Hour)
	guest, err := service.StartGuestRequest(ctx, GuestStartRequest{Owner: "alice", PoolKey: uuid.NewString(), Studio: true})
	require.NoError(t, err)
	reachID := guest.Target.ID
	fixture.mu.Lock()
	openReach, openToken := fixture.openReach, fixture.openToken
	fixture.mu.Unlock()
	require.NoError(t, guest.Close())
	require.Equal(t, reachID, openReach)
	require.NotEmpty(t, openToken)
	var rows int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM device_control_routed_guests WHERE reach_id=?`, reachID).Scan(&rows))
	require.Zero(t, rows)
	require.True(t, credentials.empty())
	require.Positive(t, fixture.closed.Load())
}
