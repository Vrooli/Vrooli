// Package testledger starts the owner's test binary for cross-scenario
// contract tests. The database and authenticated principals are disposable.
package testledger

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	ledgerpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ledger"
	ledgerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ledger/ledger_v1connect"
)

type Fixture map[string]string

// Start runs the real Connect handlers, access policy, fixture identity provider
// and SQLite journal. apiDir is the checkout's money-ledger/api directory.
func Start(t *testing.T, apiDir string) Fixture {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "ledger.test")
	build := exec.CommandContext(t.Context(), "go", "test", "-c", "-o", binary, ".")
	build.Dir = apiDir
	build.Env = append(os.Environ(), "GOWORK=off")
	if data, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile Money Ledger journey server: %v %s", err, data)
	}
	return StartBuilt(t, apiDir, binary)
}

// StartBuilt runs the same test server where only the reviewed test
// executables are available, for example an offline qualification guest.
func StartBuilt(t *testing.T, apiDir, binary string) Fixture {
	t.Helper()
	dir := t.TempDir()
	// Closing stdin stops the child even when the parent test fails or exits.
	cmd := exec.Command(binary, "-test.run", "^TestJourneyFundingLedgerServer$", "-test.timeout", "5m")
	cmd.Dir = apiDir
	cmd.Env = append(os.Environ(), "VROOLI_JOURNEY_LEDGER_DB="+filepath.Join(dir, "ledger.db"))
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		input.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("Money Ledger fixture: %v %s", err, stderr.String())
		}
	})
	scanner := bufio.NewScanner(output)
	var startup strings.Builder
	for scanner.Scan() {
		if encoded, found := strings.CutPrefix(scanner.Text(), "LEDGER_FIXTURE="); found {
			var fixture Fixture
			if json.Unmarshal([]byte(encoded), &fixture) != nil || fixture["url"] == "" || fixture["owner_token"] == "" || fixture["book"] == "" {
				t.Fatal("invalid Money Ledger fixture response")
			}
			go io.Copy(io.Discard, output)
			return fixture
		}
		startup.WriteString(scanner.Text() + "\n")
	}
	t.Fatalf("Money Ledger fixture did not start: %s", startup.String())
	return nil
}

// Postings uses a separate fixture owner for observation. Writers have their
// own scoped identity and cannot use their ingest token to read the journal.
func (f Fixture) Postings(ctx context.Context, limit int32) (*connect.Response[ledgerpb.ListPostingsResponse], error) {
	req := connect.NewRequest(&ledgerpb.ListPostingsRequest{BookId: f["book"], Limit: limit})
	req.Header().Set("Authorization", "Bearer "+f["owner_token"])
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return ledgerconnect.NewJournalServiceClient(client, f["url"]).ListPostings(ctx, req)
}
