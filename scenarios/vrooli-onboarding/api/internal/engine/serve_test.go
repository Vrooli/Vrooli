package engine

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	applyH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/apply"
	libraryH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/checkup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
)

func TestMain(m *testing.M) {
	// A test that is over must not find work of its own still going on.
	checkup.Afterwards = func(func()) {}
	os.Exit(testutil.RunApart(m, filepath.Join("..", "..", "..", "..", "..")))
}

// served is the part of the API that makes changes.
type served struct{ router *mux.Router }

func (s served) Handler() http.Handler { return authn.Middleware(fakecomputer.Auth())(s.router) }

func serve() served {
	router := mux.NewRouter()
	apps := wiring.Library(doors.House())
	libraryH.Module(apps, ForLibrary(apps), libraryH.Others{}).Mount(router)
	applyH.Module(Selection()).Mount(router)
	return served{router}
}

// fixture is a small computer whose changes are made by its fake control
// plane.
func fixture(t *testing.T) (served, *fakecomputer.Door) {
	t.Helper()
	door := fakecomputer.New(t)
	testutil.Swap[Executor](t, &ExecutorHere, door)
	useInProcessApplyRunner(t)
	return serve(), door
}

// answerProbes keeps the real key store and the real releases out of a test.
func answerProbes(t *testing.T) {
	t.Helper()
	testutil.Swap(t, &keystore.DoctorCommand, testutil.HealthyKeys)
	testutil.Swap(t, &checkup.ReleaseStatusCommand, testutil.SignedReleases)
	testutil.Swap(t, &keystore.StoreAnswers, func() error { return nil })
	keystore.ForgetStoreCheck()
}
