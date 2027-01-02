package server

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/signin"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
)

// TestBrowserFirstVisit exercises the deployed transport, UI proxy, authorization,
// RPCs and the catalog of the current checkout together. Like the bare-computer
// test it has no running apps, desktop vault, installed tools or operator state.
// Opt in with an absolute build path to keep Chrome out of the Go-only suite.
func TestBrowserFirstVisit(t *testing.T) {
	build := os.Getenv("ONBOARDING_UI_BUILD")
	if build == "" {
		t.Skip("see bas/README.md to run with a UI build")
	}
	if !filepath.IsAbs(build) {
		t.Fatal("ONBOARDING_UI_BUILD must be absolute")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	browserPath := os.Getenv("PATH")
	fakecomputer.New(t)
	answerProbes(t)
	t.Setenv("VROOLI_HOME", t.TempDir())
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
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

	api := httptest.NewServer(New(signin.Config()).Handler())
	defer api.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, filepath.Join(testutil.Checkout(), "scenarios", "vrooli-onboarding", "bas", "first_visit.py"), strings.TrimPrefix(api.URL, "http://127.0.0.1:"), build)
	cmd.Dir = pageFolder(t)
	cmd.Env = append(os.Environ(), "PATH="+browserPath)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}
