package setup

import (
	"context"
	"io"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/testenv"
)

// An earlier setup left every missing answer of every provider in the list. On
// Home they would all stand as questions.
func TestSetupLeavesOnlyQuestionsItCannotGoOnWithout(t *testing.T) {
	testenv.SetIdentityEnv(t, map[string]string{"HOME": t.TempDir()})
	registry, err := NewCapabilityRegistry(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := registry.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		backend func(context.Context, io.Writer, io.Writer, string) error
		want    []string
	}{
		"the keys open":     {func(context.Context, io.Writer, io.Writer, string) error { return nil }, nil},
		"locked":            {func(_ context.Context, out, _ io.Writer, _ string) error { return askAboutStore(false, out) }, []string{"credential-store-access:passphrase"}},
		"from another home": {func(_ context.Context, out, _ io.Writer, _ string) error { return askAboutStore(true, out) }, []string{"credential-store-start-over:confirm"}},
	} {
		var before []operatorcapability.Request
		for _, entry := range inventory.Entries {
			questions, err := entry.Descriptor.OperatorInputs()
			if err != nil {
				t.Fatal(err)
			}
			before = append(before, questions...)
		}
		if len(before) < 7 {
			t.Fatalf("only %d questions to begin with", len(before))
		}
		if err := operatorcapability.Replace(before); err != nil {
			t.Fatal(err)
		}
		service := stubSetupDeps(t)
		service.deps.configureCredentialBackend = tc.backend
		service.deps.newCLIInstallManager = func(string, string) (cliInstallManager, error) { return &stubCLIInstallManager{}, nil }
		flow := setupFlow{service: service, opts: Options{Context: context.Background()}, stdout: io.Discard, stderr: io.Discard, progress: newProgressCoordinator(io.Discard, progressOptions{})}
		if err := flow.configureCredentialsAndReportBroker(&privilegebroker.SetupStatus{Available: true}); err != nil {
			t.Fatal(err)
		}
		queue, err := operatorcapability.Load()
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, question := range queue.Requests {
			got = append(got, question.ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: still asked %q, want %q", name, got, tc.want)
		}
	}
}
