package deployment

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments/deploymentsv1connect"
	identityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/identity"
	"google.golang.org/protobuf/proto"

	"scenario-to-cloud/cli/internal/transport"
)

func TestRollbackPreviewCarriesReleaseOperationBinding(t *testing.T) {
	// Never forward the developer's session to a test-only HTTP endpoint.
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(cliutil.EnvIdentityToken, "")
	const id = "dep-handoff"
	key := "dm-recovery:release-op-rel-handoff"
	previous := "sha256:" + strings.Repeat("b", 64)
	currentBundle := strings.Repeat("e", 64)
	want := RecoveryRequest{Action: "rollback", DryRun: true, IdempotencyKey: key, ReviewRef: "review-current", ReleaseDigest: previous, ExpectedBundleSHA: currentBundle, DataCompatibility: "compatible"}
	var previews atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(cliutil.HeaderAgentIdentityToken) != "" || r.Header.Get(cliutil.HeaderAgentOperationToken) != "" {
			t.Error("unexpected session credentials on the mock server")
		}
		switch r.URL.Path {
		case deploymentsv1connect.DeploymentsServiceResolveDeploymentProcedure:
			var sel deploymentsv1.ResolveDeploymentRequest
			raw, err := io.ReadAll(r.Body)
			if err != nil || proto.Unmarshal(raw, &sel) != nil || sel.GetSelector().GetId() != id {
				t.Errorf("wrong deployment selector: %v", &sel)
			}
			encoded, err := proto.Marshal(&deploymentsv1.ResolveDeploymentResponse{Ref: &identityv1.DeploymentRef{Id: id}})
			if err != nil {
				t.Error(err)
			}
			w.Header().Set("Content-Type", "application/proto")
			_, _ = w.Write(encoded)
		case "/api/v1/deployments/" + id + "/recovery":
			previews.Add(1)
			var request RecoveryRequest
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&request) != nil || request != want {
				t.Errorf("expected an exact, unconfirmed preview request, got %+v", request)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"receipt":{"action":"rollback","deployment_id":"dep-handoff","outcome":"preview","dry_run":true,"preview_ref":"preview:example"}}`)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewClient(transport.ForBaseURL(server.URL))
	if err := runRollback(client, []string{"--dry-run", "--deployment", id, "--request-key", key, "--review-ref", "review-current", "--release-digest", previous, "--expected-bundle-sha256", currentBundle, "--data-compatibility", "compatible", "--json"}); err != nil {
		t.Fatal(err)
	}
	if previews.Load() != 1 {
		t.Fatalf("expected one preview request, got %d", previews.Load())
	}
}
