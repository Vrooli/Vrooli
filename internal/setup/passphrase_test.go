package setup

import (
	"bytes"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestSetupLeavesTheQuestionThatFitsTheSavedKeys(t *testing.T) {
	testenv.SetIdentityEnv(t, map[string]string{"HOME": t.TempDir()})
	for _, tc := range []struct {
		outOfReach bool
		id, says   string
	}{
		{false, "credential-store-access:passphrase", "a passphrase you chose"},
		// The second question replaces the first: no passphrase helps there.
		{true, "credential-store-start-over:confirm", "type them in again"},
	} {
		var output bytes.Buffer
		if err := askAboutStore(tc.outOfReach, &output); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), tc.says) || !strings.Contains(output.String(), "Vrooli Onboarding") {
			t.Errorf("setup said %q", output.String())
		}
		queue, err := operatorcapability.Load()
		if err != nil {
			t.Fatal(err)
		}
		if len(queue.Requests) != 1 || queue.Requests[0].ID != tc.id {
			t.Errorf("questions = %+v, want only %s", queue.Requests, tc.id)
		}
	}
}
