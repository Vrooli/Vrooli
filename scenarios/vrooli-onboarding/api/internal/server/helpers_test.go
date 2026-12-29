package server

import (
	"context"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/checkup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/engine"
)

func TestMain(m *testing.M) {
	// A test that is over must not find work of its own still going on.
	checkup.Afterwards = func(func()) {}
	os.Exit(testutil.RunApart(m, filepath.Join("..", "..", "..", "..", "..")))
}

// TestRecoveryMiddleware verifies the handler wraps panics.
func TestRecoveryMiddleware(t *testing.T) {
	t.Setenv("VROOLI_ROOT", t.TempDir())

	srv := New(fakecomputer.Auth())
	handler := srv.Handler()

	// Inject a panicking route for testing
	srv.router.HandleFunc("/panic", func(w http.ResponseWriter, r *http.Request) {
		panic("test panic")
	}).Methods("GET")

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost/panic", nil)
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("panic recovery: status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestSecurityHeadersMiddleware(t *testing.T) {
	srv := New(fakecomputer.Auth())
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	response := httptest.NewRecorder()
	srv.Handler().ServeHTTP(response, req)

	for name, want := range map[string]string{
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"X-XSS-Protection":          "0",
	} {
		if got := response.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// answerProbes keeps the real key store and the real releases out of a test.
func answerProbes(t *testing.T) {
	t.Helper()
	testutil.Swap(t, &keystore.DoctorCommand, testutil.HealthyKeys)
	testutil.Swap(t, &checkup.ReleaseStatusCommand, testutil.SignedReleases)
	testutil.Swap(t, &keystore.StoreAnswers, func() error { return nil })
	keystore.ForgetStoreCheck()
}

func libraryFixture(t *testing.T) (*Server, *fakecomputer.Door) {
	t.Helper()
	door := fakecomputer.New(t)
	testutil.Swap[engine.Executor](t, &engine.ExecutorHere, door)
	// The runner is the real one, in this process.
	testutil.Swap(t, &engine.Spawn, func(ctx context.Context, id string) error {
		go func() { _ = engine.Run(ctx, id) }()
		return nil
	})
	return New(fakecomputer.Auth()), door
}
