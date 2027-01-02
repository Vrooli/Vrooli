package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"context"
	"path/filepath"
	"testing"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/checkup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/engine"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
)

// setUpFixture is a computer with three apps on which nobody chose anything yet.
// key is a key that the first of them asks for.
func setUpFixture(t *testing.T, key string) (*Server, string) {
	t.Helper()
	server, _ := libraryFixture(t)
	root, err := installation.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(root, ".vrooli", "service.json"), `{"service":{"name":"vrooli"},"credentials":{"descriptors":[`+key+`]}}`)
	testutil.Installed(t, root)
	answerProbes(t)
	keepKeysInMemory(t)
	// The door of the fixture keeps modes in memory, and this is about what is
	// saved. The runner is the real one, in this process.
	engine.Spawn = func(ctx context.Context, id string) error {
		state := installation.SettingsStore()
		if _, err := state.Apply(ctx, []byte(`{"apps":{"speller":{"mode":"when_needed"}}}`)); err != nil {
			return err
		}
		go func() { _ = engine.Run(ctx, id) }()
		return nil
	}
	return server, root
}

// keepKeysInMemory gives the test a key store of its own.
func keepKeysInMemory(t *testing.T) {
	t.Helper()
	authority, err := credentialauthority.NewAuthority(testutil.KeyStore{})
	if err != nil {
		t.Fatal(err)
	}
	previous := keystore.Authority
	keystore.Authority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { keystore.Authority = previous })
}

func eventually(t *testing.T, problem string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(problem)
		}
	}
}

func addSpeller(t *testing.T, server *Server, name string) {
	t.Helper()
	for _, step := range fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("speller")), name)).Steps {
		if step.State != libraryv1.StepState_STEP_STATE_DONE {
			t.Fatalf("step = %v", step)
		}
	}
}

const requiredKey = `{"logical_id":"vrooli/blocked-fixture","field":"token","label":"Token","required":true}`

// The first app that a person adds sets this computer up, whichever screen or
// command they used.
func TestAChangeInTheLibraryEndsSetup(t *testing.T) {
	server, root := setUpFixture(t, "")
	addSpeller(t, server, "first")
	eventually(t, "this computer is not marked as set up", func() bool { return testutil.IsSetUp(t, root) })
	state, err := installation.LoadSettings(context.Background())
	if err != nil || state.Completion == nil || state.Completion.SelectionDigest == "" {
		t.Errorf("completion = %+v, %v", state.Completion, err)
	}
}

// The app is there, so the change is done. The computer is set up once the key
// that it needs is there too.
func TestTheLastMissingKeyEndsSetup(t *testing.T) {
	server, root := setUpFixture(t, requiredKey)
	addSpeller(t, server, "first")
	if checkup.LookWhetherSetUp(context.Background(), "local"); testutil.IsSetUp(t, root) {
		t.Fatal("set up without a key that it needs")
	}

	previous := checkup.Afterwards
	checkup.Afterwards = func(work func()) { work() }
	t.Cleanup(func() { checkup.Afterwards = previous })
	if _, err := checkup.ProvisionKey(context.Background(), "vrooli/blocked-fixture", "token", "a made-up value"); err != nil {
		t.Fatal(err)
	}
	if !testutil.IsSetUp(t, root) {
		t.Error("the last key was given, and this computer is still not set up")
	}
}

// Whether this computer is set up is decided once, so it never rests on what the
// key store said before. A person opens the store and adds an app at once.
func TestAKeyStoreThatWasJustOpenedCounts(t *testing.T) {
	server, root := setUpFixture(t, "")
	says := credentialauthority.ErrProviderUnavailable
	testutil.Swap(t, &keystore.StoreAnswers, func() error { return says })
	keystore.ForgetStoreCheck()
	eventually(t, "nobody looked at the key store", func() bool { return keystore.CheckStore(t.Context()).Status == "locked" })

	says = nil
	addSpeller(t, server, "first")
	eventually(t, "this computer is not marked as set up", func() bool { return testutil.IsSetUp(t, root) })
}
