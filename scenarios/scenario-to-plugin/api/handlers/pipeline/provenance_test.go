package pipeline

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	comp "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/composition"
	dist "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/distribution"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

// The key exists only for this test. No credentials or signing services are used.
func testSourceAuthority(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	t.Setenv(provenanceKeyEnv, base64.StdEncoding.EncodeToString(pub))
	return private
}

func signTestSource(t *testing.T, key ed25519.PrivateKey, app, revision, digest string) {
	t.Helper()
	doc, err := json.Marshal(map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"predicateType": "https://slsa.dev/provenance/v1",
		"subject":       []any{map[string]any{"name": "agent-plugin.tar.gz", "digest": map[string]any{"sha256": strings.TrimPrefix(digest, "sha256:")}}},
		"predicate": map[string]any{"buildDefinition": map[string]any{
			"externalParameters":   map[string]any{"scenario": app},
			"resolvedDependencies": []any{map[string]any{"name": "source", "digest": map[string]any{"gitCommit": revision}}},
		}},
	})
	require.NoError(t, err)
	path := filepath.Join(os.Getenv("SCENARIO_TO_PLUGIN_ATTESTATION_DIR"), provenanceName)
	require.NoError(t, os.WriteFile(path, doc, 0600))
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, doc))
	require.NoError(t, os.WriteFile(path+".sig", []byte(sig), 0600))
}

func TestStablePublicationChecksSignedAppRevisionAndDigestBeforeGate(t *testing.T) {
	const app = "hello-plugin"
	revision := strings.Repeat("b", 40)
	root := t.TempDir()
	h := newHandler(scenarioRepoRoot(t), nil, func(context.Context) (string, error) { return root, nil })
	h.gateAuthorization = fakeReader
	composed, err := h.Compose(t.Context(), connect.NewRequest(&comp.ComposeRequest{Scenario: app, SourceRevision: revision}))
	require.NoError(t, err)
	p := composed.Msg.Package
	var calls atomic.Int32
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		ready, _ := structpb.NewValue(map[string]any{"profile_id": "profile", "git_commit_hash": revision, "ready": true})
		body, _ := proto.Marshal(ready)
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(body)
	}))
	defer gate.Close()
	oci, recorder := newLocalOCIRegistry(t, "")
	defer oci.Close()
	managed := t.TempDir()
	t.Setenv("SCENARIO_TO_PLUGIN_ATTESTATION_DIR", managed)
	t.Setenv("PLUGIN_REGISTRY", oci.URL+"/local/plugins")
	t.Setenv("PLUGIN_REGISTRY_TOKEN", "")
	t.Setenv("PLUGIN_REGISTRY_USERNAME", "")
	t.Setenv("DEPLOYMENT_MANAGER_API_BASE", gate.URL)
	t.Setenv("PLUGIN_DEPLOYMENT_PROFILES", `{"hello-plugin":"profile"}`)
	writeLocalManagedEvidence(t, managed, p.Digest)
	key := testSourceAuthority(t)
	publish := func() *dist.PublishResponse {
		t.Helper()
		result, err := h.Publish(t.Context(), connect.NewRequest(&dist.PublishRequest{PackageId: p.Id, SourceRevision: revision, Channel: "stable"}))
		require.NoError(t, err)
		return result.Msg
	}
	blocked := func() {
		t.Helper()
		response := publish()
		require.False(t, response.Published)
		require.Contains(t, response.Refusal, "PLG-DIST-PROVENANCE")
		require.Zero(t, calls.Load())
		require.Zero(t, recorder.manifestPuts.Load())
	}
	blocked() // unsigned digest-only provenance
	signTestSource(t, key, app, strings.Repeat("a", 40), p.Digest)
	blocked()
	signTestSource(t, key, "another-app", revision, p.Digest)
	blocked()
	signTestSource(t, key, app, revision, "sha256:"+strings.Repeat("c", 64))
	blocked()
	_, other, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signTestSource(t, other, app, revision, p.Digest)
	blocked()
	signTestSource(t, key, app, revision, p.Digest)
	response := publish()
	require.True(t, response.Published, response.Refusal)
	require.Equal(t, int32(1), calls.Load())
	require.Equal(t, int32(4), recorder.manifestPuts.Load())
}
