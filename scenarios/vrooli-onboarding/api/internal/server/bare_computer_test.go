package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/checkup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
)

// This computer has the files of Vrooli and nothing else: no programs, no coding
// agent, no key and no other app running. Every question gets an answer all the
// same: the thing asked for, or a sentence that it is not there. The real joints
// are used, because a question that is joined to nothing ends the program, and a
// stand-in would hide that.
func TestEveryReadAnswersOnABareComputer(t *testing.T) {
	fakecomputer.New(t)
	asTheProgramAsks := keystore.StoreAnswers
	answerProbes(t)
	testutil.Swap(t, &keystore.StoreAnswers, asTheProgramAsks)
	t.Setenv("VROOLI_ROOT", testutil.Checkout())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("VROOLI_BIN", filepath.Join(t.TempDir(), "vrooli"))
	keys, err := credentialauthority.NewAuthority(testutil.KeyStore{})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Swap(t, &keystore.Authority, func() (*credentialauthority.Authority, error) { return keys, nil })
	testutil.Swap(t, &wiring.NeighbourAddress, func(_ context.Context, app string) (string, error) {
		return "", errors.New(app + " does not run")
	})
	server := New(fakecomputer.Auth())
	answers := map[string]string{}
	for _, endpoint := range modules.AllEndpoints() {
		if effect, _ := authz.ClassifyProcedure(endpoint.Path); effect != authz.OperationEffectRead {
			continue
		}
		for _, body := range []string{`{}`, `{"target":"local"}`} {
			w := fakecomputer.Do(t, server, http.MethodPost, endpoint.Path, body)
			if w.Code == http.StatusInternalServerError {
				t.Errorf("%s %s = %d %s", endpoint.Path, body, w.Code, w.Body.String())
			}
			answers[endpoint.ID] = w.Body.String()
		}
	}
	// A server has no desktop and no key store of one. Its own locked file counts.
	keystore.ForgetStoreCheck()
	settled, err := checkup.Settled(t.Context(), "local")
	if err != nil {
		t.Fatal(err)
	}
	for _, blocker := range checkup.Assess(settled).Blockers {
		if blocker.Name == "credential_store" {
			t.Errorf("without a desktop this computer is never ready: %+v", blocker)
		}
	}
	// Else the test looked at no agent, and says nothing about one that is missing.
	if setup := answers["setup_get"]; !strings.Contains(setup, "It is not on this computer yet.") {
		t.Errorf("no coding agent is missing: %.600s", setup)
	}
}
