package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/paths"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
)

func TestSessionArtifactRoute(t *testing.T) {
	for _, mode := range []string{"ordinary", "leased", "private index", "expired", "expire during start", "cancelled", "revoked during start", "cancel on reply"} {
		t.Run(mode, func(t *testing.T) {
			primary, leased := t.TempDir(), t.TempDir()
			routes := filerouting.New(storage.Paths{DataDir: primary})
			require.NoError(t, routes.InstallTestRoots(storage.Paths{DataDir: leased}, "lease-test", time.Minute))
			recording := paths.BrowserRoots{Routes: routes}
			var revoked atomic.Bool
			ctx := context.Background()
			destination := primary
			if mode != "ordinary" {
				pinned, err := routes.PinTestRoots(coredb.WithTestModeRequest(ctx, "lease-test", func(context.Context) bool { return !revoked.Load() }), "lease-test")
				require.NoError(t, err)
				ctx = pinned
				destination = leased
			}
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			if mode == "expired" {
				require.NoError(t, routes.ClearTestRoots("lease-test"))
			}
			if mode == "cancelled" {
				cancel()
			}
			requests := make(chan *driver.ArtifactPaths, 2)
			closes := make(chan driver.CloseSessionRequest, 2)
			server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/session/start":
					var body driver.CreateSessionRequest
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						w.WriteHeader(400)
						return
					}
					requests <- body.Options.ArtifactPaths
					if mode == "expire during start" {
						if err := routes.ClearTestRoots("lease-test"); err != nil {
							t.Error(err)
						}
					}
					if mode == "revoked during start" {
						revoked.Store(true)
					}
					_ = json.NewEncoder(w).Encode(driver.CreateSessionResponse{SessionID: "browser-fixture", LeaseID: "driver-fixture", ActivePageID: "fixture"})
				case "/session/browser-fixture/close":
					var closed driver.CloseSessionRequest
					if err := json.NewDecoder(r.Body).Decode(&closed); err != nil {
						t.Error(err)
						w.WriteHeader(400)
						return
					}
					closes <- closed
					_ = json.NewEncoder(w).Encode(driver.CloseSessionResponse{Success: true})
				default:
					t.Error("unexpected driver request")
					w.WriteHeader(404)
				}
			}))
			client, err := driver.NewClientWithURL(server.URL, driver.WithoutCircuitBreaker())
			require.NoError(t, err)
			resolver := func(ctx context.Context) (string, error) {
				if mode == "cancel on reply" && len(requests) > 0 {
					cancel()
				}
				return recording.Root(ctx)
			}
			manager := NewManagerWithClient(client, WithExecutionArtifactsRoot(resolver))
			if mode == "private index" {
				manager = manager.PrivateIndex()
			}
			defer manager.CloseAll(context.Background())
			spec := Spec{ExecutionID: uuid.New(), WorkflowID: uuid.New(), Mode: ModeExecution, ReuseMode: "fresh", Capabilities: CapabilityRequirement{
				NeedsVideo: true, NeedsTracing: true, NeedsHAR: true, NeedsPerfTrace: true, NeedsAccessibility: true,
			}}
			session, err := manager.Create(ctx, spec)
			switch mode {
			case "expired", "cancelled":
				if err == nil || session != nil || len(requests) != 0 {
					t.Fatal("a stale or cancelled request opened a browser")
				}
				if mode == "cancelled" && !errors.Is(err, context.Canceled) {
					t.Error("cancellation was not propagated")
				}
				return
			case "expire during start", "revoked during start", "cancel on reply":
				if mode == "cancel on reply" {
					require.ErrorIs(t, err, context.Canceled)
				}
				if err == nil || session != nil {
					t.Fatal("adopted a browser after route expiration")
				}
				if _, ok := manager.Get("browser-fixture"); ok {
					t.Error("unadmitted browser tracked after grant loss")
				}
			default:
				require.NoError(t, err)
				require.NotNil(t, session)
				require.NoError(t, session.Close(ctx))
			}
			require.Len(t, requests, 1)
			paths := <-requests
			id := spec.ExecutionID.String()
			root := filepath.Join(destination, "recordings", id, "artifacts")
			require.Equal(t, &driver.ArtifactPaths{Root: root, VideoDir: filepath.Join(root, "videos"), TracePath: filepath.Join(root, "traces", "execution-"+id+".zip"), HARPath: filepath.Join(root, "har", "execution-"+id+".har"), PerfDir: filepath.Join(root, "performance"), AccessibilityDir: filepath.Join(root, "accessibility")}, paths)
			require.Len(t, closes, 1)
			closed := <-closes
			require.Equal(t, spec.ExecutionID.String(), closed.ExecutionID)
			require.Equal(t, "driver-fixture", closed.LeaseID)
		})
	}
}

func TestSessionArtifactRetryDisconnectPreservesExistingBrowser(t *testing.T) {
	var starts, closes atomic.Int32
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/session/start":
			_ = json.NewEncoder(w).Encode(driver.CreateSessionResponse{SessionID: "existing", LeaseID: "original", Reused: starts.Add(1) > 1})
		case "/session/existing/close":
			closes.Add(1)
			_ = json.NewEncoder(w).Encode(driver.CloseSessionResponse{Success: true})
		default:
			t.Error("unexpected driver request")
			w.WriteHeader(404)
		}
	}))
	client, err := driver.NewClientWithURL(server.URL, driver.WithoutCircuitBreaker())
	require.NoError(t, err)
	interrupted, cancel := context.WithCancel(context.Background())
	defer cancel()
	root := t.TempDir()
	manager := NewManagerWithClient(client, WithExecutionArtifactsRoot(func(context.Context) (string, error) {
		if starts.Load() == 2 {
			cancel()
		}
		return root, nil
	}))
	defer manager.CloseAll(context.Background())
	spec := Spec{ExecutionID: uuid.New(), WorkflowID: uuid.New(), Mode: ModeExecution}
	original, err := manager.Create(context.Background(), spec)
	require.NoError(t, err)
	_, err = manager.Create(interrupted, spec)
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, closes.Load(), "a canceled retry closed an already admitted browser")
	active, ok := manager.Get("existing")
	require.True(t, ok)
	require.Same(t, original, active)
	require.NoError(t, original.Close(context.Background()))
	require.EqualValues(t, 1, closes.Load())
}
