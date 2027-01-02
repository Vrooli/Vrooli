package browser

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/drivertest"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/executions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/projects"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/recordings"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/session_profiles"
	navigation "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/vision_navigation"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recording"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recording/persistence"
	sessionprofile "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile"
	profilefiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/vision"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/websocket"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

// TestBrowserJourneyOwner is invoked only by the isolated Jest harness. The
// parent passes a random test capability, reads the endpoint on fd 3, and
// closes stdin to release the owner and its entire scratch archive.
func TestBrowserJourneyOwner(t *testing.T) {
	capability := os.Getenv("DEVICE_CONTROL_TEST_JOURNEY_KEY")
	if capability == "" {
		t.Skip("requires the journey harness")
	}
	home := syntheticArchiveHome(t)
	owner := openArchive(t, home)
	projectsRoot := filepath.Join(home, "projects")
	require.NoError(t, os.MkdirAll(projectsRoot, 0700))
	t.Setenv("DEVICE_CONTROL_BROWSER_RECORDINGS_ROOT", owner.root)
	t.Setenv("DEVICE_CONTROL_BROWSER_SESSION_PROFILES_ROOT", filepath.Join(home, "profiles"))
	root := chi.NewRouter()
	server := httptest.NewUnstartedServer(operator.Open(root))
	client := drivertest.IsolatedForOwner(t, server)
	log := logrus.New()
	log.SetOutput(io.Discard)
	hub := websocket.NewHub(log)
	go hub.Run()
	journal := recording.NewService(persistence.NewSQLiteRepository(owner.pool), recording.ServiceConfig{})
	registry := vision.NewNavigatorRegistry()
	objects, err := storage.NewFileStorage(owner.root, log)
	require.NoError(t, err)
	deps := handlers.InitDefaultDepsWithOptions(owner.store, hub, log, handlers.DepsOptions{
		Storage: objects, RecordingsRoot: executionwriter.NewStaticRoot(owner.root),
		DriverClient:            client,
		NavigatorRegistry:       registry,
		UnifiedRecordingService: journal,
		ProjectRoot:             func(context.Context) (string, error) { return projectsRoot, nil },
	})
	// Exercise the real encrypted repository without ever requesting a user key.
	credentials := &testutil.CredentialStore{}
	deps.SessionProfileService = sessionprofile.NewService(profilefiles.NewFileRepositoryWithConfig(
		filepath.Join(home, "profiles"), log, profilefiles.FileRepositoryConfig{Authority: credentials.Authority}), log)
	require.NotNil(t, deps.SessionBroker)
	defer deps.SessionBroker.CloseAll(context.Background())
	execution := deps.ExecutionService.(*workflow.WorkflowService)
	defer execution.Shutdown(context.Background())
	// This fixture supplies the driver directly, with no discovery or other owners.
	execution.SetReadinessResolver(nil)
	navigator := vision.NewPlaywrightVisionNavigator(log, vision.WithPlaywrightHub(hub), vision.WithPlaywrightSessionBroker(deps.SessionBroker))
	registry.Register(navigator)
	deps.PlaywrightNavigator = navigator
	handler := handlers.NewHandlerWithDeps(owner.store, hub, log, nil, deps)
	hub.SetInputForwarder(handler.CreateInputForwarder())
	hub.SetInputStateReleaser(handler.CreateInputStateReleaser())
	private := func(next http.Handler) http.Handler {
		return privateOwner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Journey-Key") != capability {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		}))
	}
	root.Post("/vrooli.ai_gateway.v1.inference.InferenceService/Run", func(w http.ResponseWriter, r *http.Request) {
		t.Error("A local challenge must pause before calling inference")
		w.WriteHeader(http.StatusForbidden)
	})
	root.With(driver.CallbackOnly).Get("/ws/frames", handler.HandleDriverFrameStream)
	root.Route("/api/v1/browser", func(r chi.Router) {
		r.With(driver.CallbackOnly).Post("/internal/ai-navigate/callback", handler.AINavigateCallback)
		r.With(driver.CallbackOnly).Post("/recordings/live/{sessionId}/action", handler.ReceiveRecordingAction)
		r.With(driver.CallbackOnly).Post("/recordings/live/{sessionId}/page-event", handler.ReceivePageEvent)
		r.Group(func(r chi.Router) {
			r.Use(private)
			r.Post("/recordings/live/session", handler.CreateRecordingSession)
			r.Post("/recordings/live/session/{sessionId}/close", handler.CloseRecordingSession)
			r.Post("/recordings/live/start", handler.StartLiveRecording)
			r.Post("/recordings/live/{sessionId}/stop", handler.StopLiveRecording)
			r.Get("/recordings/live/{sessionId}/status", handler.GetRecordingStatus)
			r.Get("/recordings/live/{sessionId}/timeline", handler.GetRecordingTimeline)
			r.Get("/recordings/live/{sessionId}/pages", handler.GetRecordingPages)
			r.Post("/recordings/live/{sessionId}/pages", handler.CreateRecordingPage)
			r.Post("/recordings/live/{sessionId}/pages/{pageId}/activate", handler.ActivateRecordingPage)
			r.Get("/recordings/live/{sessionId}/actions", handler.GetRecordedActions)
			r.Post("/recordings/live/{sessionId}/input", handler.ForwardRecordingInput)
			r.Post("/recordings/live/{sessionId}/generate-workflow", handler.GenerateWorkflowFromRecording)
		})
	})
	for _, service := range []connectx.ServiceMount{
		workflows.Module(workflows.Deps{Catalog: deps.CatalogService, Executor: execution, Validator: workflows.NewDefaultValidator(deps.WorkflowValidator), Logger: log}),
		executions.Module(executions.Deps{WorkflowIndex: owner.store, Executor: execution, Retention: owner.owner, Logger: log}),
		projects.Module(projects.Deps{Catalog: deps.CatalogService, Executor: execution, Logger: log}),
		profiles.Module(profiles.Deps{Repo: deps.SessionProfileService, Logger: log}),
		recordings.Module(recordings.Deps{Repo: deps.SessionProfileService, RecordMode: deps.RecordModeService, Logger: log}),
		navigation.Module(navigation.Deps{CallbackBase: "http://" + server.Listener.Addr().String(), Logger: log, Registry: registry, Tracker: navigator}),
	} {
		root.Mount(strings.TrimSuffix(service.Path, "/"), private(service.Handler))
	}
	server.Start()
	defer server.Close()
	ready := os.NewFile(3, "ready")
	require.NoError(t, json.NewEncoder(ready).Encode(map[string]string{"api": server.URL, "projects": projectsRoot}))
	require.NoError(t, ready.Close())
	_, err = io.Copy(io.Discard, os.Stdin)
	require.NoError(t, err)
}
