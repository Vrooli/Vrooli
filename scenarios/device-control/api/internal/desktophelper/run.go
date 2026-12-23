package desktophelper

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appstorage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/atspi"
	nativehost "github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/host"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	_ "modernc.org/sqlite"
)

// Run is invoked only by the lifecycle-managed helper executable. The protected
// bootstrap config is provisioned by the admission owner; it contains no private
// signing key and cannot mint grants. Missing configuration never enables input.
func Run(ctx context.Context, path string, session SessionEnvironment) error {
	return RunBound(ctx, path, "", session)
}

// RunBound waits for owner provisioning to match the protected bootstrap before
// holding the helper lock. This prevents an old generated config from winning
// a managed restart race during an explicit accessibility rebind.
func RunBound(ctx context.Context, path, ownerPath string, session SessionEnvironment) error {
	config, err := LoadConfig(path)
	if err != nil {
		return err
	}
	if ownerPath != "" {
		if err := checkOwnerConfiguration(ownerPath, path, config); err != nil {
			return err
		}
	}
	storageResolver, err := appstorage.LoadResolver(os.Getenv("DEVICE_CONTROL_APP_STORAGE_CATALOG"))
	if err != nil {
		return err
	}
	if err = privateDirectory(config.StateDirectory); err != nil {
		return err
	}
	unlock, err := lockDirectory(config.StateDirectory)
	if err != nil {
		return err
	}
	defer unlock()
	if err := announceLaunch(ctx, path, config, session); err != nil {
		return err
	}
	var native sessions.DesktopNative
	if runtime.GOOS == "linux" {
		var pixels semanticPixels
		var focus focusedDesktop
		if config.WaylandBackend != "" {
			backend, err := wayland.NewForSession(ctx, config.WaylandBackend, config.SessionID)
			if err != nil {
				return ErrBootstrap
			}
			defer backend.Close()
			if ownerPath != "" {
				backend.EnableOwnerSharing(ctx, config.PublicKey)
			}
			pixels = backend
		} else {
			if activeWaylandSession(session) {
				return ErrBootstrap
			}
			backend, err := OpenX11Session(ctx, config.Display, config.XAuthorityFile, config.SessionID)
			if err != nil {
				return ErrBootstrap
			}
			defer backend.Close()
			pixels, focus = backend, backend
		}
		native = pixels
		if config.AccessibilitySocket != "" {
			conn, err := atspi.DialBound(ctx, config.AccessibilitySocket, config.AccessibilityBusID, func(check context.Context, _, _ uint32) error { return pixels.CheckSession(check) })
			if err != nil {
				return ErrBootstrap
			}
			defer conn.Close()
			client, err := atspi.New(conn, func(check context.Context, ref atspi.Ref) error {
				if ref.BusID != config.AccessibilityBusID {
					return atspi.ErrRefused
				}
				return pixels.CheckSession(check)
			})
			if err != nil {
				return ErrBootstrap
			}
			semantic := &semanticBackend{pixels: pixels, access: client, storage: storageResolver, busID: config.AccessibilityBusID}
			if focus != nil {
				semantic.insertion = &focusedInsertion{display: focus, access: client, busID: config.AccessibilityBusID}
			}
			native = semantic
			// Accessibility adds field operations. The compositor remains
			// responsible for every screen-sharing grant and its revocation.
			if sharing, ok := pixels.(sessions.DesktopSharing); ok {
				native = struct {
					*semanticBackend
					sessions.DesktopSharing
				}{semantic, sharing}
			}
		}
	} else {
		if config.AccessibilitySocket != "" || activeWaylandSession(session) {
			return ErrBootstrap
		}
		backend, backendErr := nativehost.NewForSession(config.SessionID)
		if backendErr != nil {
			return ErrBootstrap
		}
		defer backend.Close()
		backend.SetStorageResolver(storageResolver)
		native = backend
		// The lifecycle monitor checks the same logged-in user session used by
		// the platform backend before retaining a lease.
	}
	key, err := base64.StdEncoding.DecodeString(config.PublicKey)
	if err != nil {
		return ErrBootstrap
	}
	authority, err := sessions.NewSignedDesktopAuthority(key, func(ctx context.Context, id string) (bool, error) {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return grantActive(config.GrantStatusFile, id, nowUTC())
	})
	if err != nil {
		return err
	}
	// The directory is private. Refuse links to unrelated databases rather than
	// allowing SQLite to follow a caller-controlled target.
	databasePath := filepath.Join(config.StateDirectory, "sessions.sqlite")
	if info, err := os.Lstat(databasePath); err == nil {
		if !info.Mode().IsRegular() {
			return ErrBootstrap
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	db, err := openSessionWriter(ctx, databasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	repo, err := sessions.NewSQLiteDesktopRepository(ctx, db, config.SessionID)
	if err != nil {
		return err
	}
	if err = os.Chmod(databasePath, 0o600); err != nil {
		return err
	}
	helperID := uuid.NewString()
	controller, err := sessions.NewDesktopController(repo, authority, native, config.Surface, config.SessionID, helperID)
	if err != nil {
		return err
	}
	var previous string
	var epoch uint64
	if err = repo.Update(ctx, func(s *sessions.DesktopState) error { previous = s.HelperID; epoch = s.Epoch; return nil }); err != nil {
		return err
	}
	// Bind before activation so an existing listener cannot be displaced. A
	// stale socket is removed only under the exclusive helper lock after a
	// refused connection; an active socket is never displaced.
	socketPath := filepath.Join(config.StateDirectory, "helper.sock")
	if info, statErr := os.Lstat(socketPath); statErr == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return ErrBootstrap
		}
		probe, probeErr := net.DialTimeout("unix", socketPath, 100*time.Millisecond)
		if probeErr == nil {
			probe.Close()
			return ErrBootstrap
		}
		if !errors.Is(probeErr, syscall.ECONNREFUSED) {
			return ErrBootstrap
		}
		if err = os.Remove(socketPath); err != nil {
			return err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = os.Chmod(socketPath, 0o600); err != nil {
		return err
	}
	// This safe metadata lets admission name the exact helper generation/epoch.
	registration := Registration{HelperID: helperID, Epoch: epoch + 1, SessionID: config.SessionID, Surface: config.Surface, SocketPath: socketPath}
	registration.ComponentGeneration = session.ComponentGeneration
	if err = writeRegistration(config.StateDirectory, registration); err != nil {
		return err
	}
	// From this point a failed native cleanup must remain visible, including
	// when the controller never reaches Serve.
	lifecycleReceipt := LifecycleReceipt{HelperID: helperID, Epoch: registration.Epoch, SessionID: registration.SessionID, Surface: registration.Surface, RuntimeInstanceID: session.RuntimeInstanceID, Status: sessions.HelperLifecycleUncertain, ObservedAt: nowUTC()}
	lifecycleReceipt.ComponentGeneration = registration.ComponentGeneration
	if err = WriteLifecycleReceipt(config.StateDirectory, lifecycleReceipt); err != nil {
		return err
	}
	if err = controller.ActivateHelper(ctx, previous, epoch); err != nil {
		return err
	}
	helper, err := sessions.NewDesktopUnixHelper(controller, authority)
	if err != nil {
		return err
	}
	lifecycleReceipt.Status = sessions.HelperLifecycleRunning
	lifecycleReceipt.ObservedAt = nowUTC()
	if err = WriteLifecycleReceipt(config.StateDirectory, lifecycleReceipt); err != nil {
		return err
	}
	helper.SetLifecycleReporter(func(status sessions.HelperLifecycleStatus, activeRequests int, errorCode string) error {
		if _, valid := lifecycleReceipt.Status.Transition(status); !valid {
			return ErrBootstrap
		}
		lifecycleReceipt.Status = status
		lifecycleReceipt.ActiveRequests = activeRequests
		lifecycleReceipt.ErrorCode = errorCode
		lifecycleReceipt.ObservedAt = nowUTC()
		return WriteLifecycleReceipt(config.StateDirectory, lifecycleReceipt)
	})
	return helper.Serve(ctx, listener)
}

func checkOwnerConfiguration(ownerPath, helperPath string, generated Config) error {
	owner, err := LoadOwnerBootstrap(ownerPath)
	if err != nil || owner.HelperConfigPath != helperPath {
		return ErrBootstrap
	}
	generated.PublicKey = ""
	if owner.Helper != generated {
		return ErrBootstrap
	}
	return nil
}

// Registration checks run in the API process while the helper commits
// captured frames and action receipts. WAL prevents a reader from blocking
// a commit after a native effect. Keep full durability for those receipts.
func openSessionWriter(ctx context.Context, databasePath string) (*database.RoutedDB, error) {
	dsn, err := storage.SQLiteDSNAt(databasePath, storage.SQLiteTuning{BusyTimeout: time.Second, Synchronous: "FULL"})
	if err != nil {
		return nil, err
	}
	return database.Open(ctx, database.Config{
		Driver:       database.DriverSQLite,
		DSN:          dsn,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
}
