package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	"google.golang.org/protobuf/proto"
)

func TestRunArtifactRegistersFileWithIdentityAndPrintsOnlyReferenceFacts(t *testing.T) {
	t.Setenv(cliutil.EnvIdentityToken, "current-run-token")
	content := []byte("private exact bytes\x00")
	file := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
	var request apipb.StoreRunArtifactRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != apiconnect.AgentManagerServiceStoreRunArtifactProcedure || r.Header.Get(cliutil.HeaderAgentIdentityToken) != "current-run-token" {
			t.Errorf("request method=%s path=%s identity=%q", r.Method, r.URL.Path, r.Header.Get(cliutil.HeaderAgentIdentityToken))
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if err := proto.Unmarshal(body, &request); err != nil {
			t.Errorf("decode request: %v body=%s", err, body)
		}
		response, err := proto.Marshal(&apipb.StoreRunArtifactResponse{ArtifactId: "123e4567-e89b-12d3-a456-426614174000", Sha256: strings.Repeat("a", 64), ContentSize: int64(len(content))})
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(response)
	}))
	defer server.Close()
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions {
		return cliutil.APIBaseOptions{DefaultBase: server.URL}
	}, nil)
	app := &App{services: NewServices(api)}
	output := captureStdout(t, func() error {
		return app.cmdRun([]string{"artifact", file, "--type", "validation", "--json"})
	})
	if request.GetType() != "validation" || request.GetName() != "report.json" || string(request.GetContent()) != string(content) {
		t.Fatalf("request type=%q name=%q content=%q", request.GetType(), request.GetName(), request.GetContent())
	}
	if strings.Contains(output, string(content)) || strings.Contains(output, "storage_path") || !strings.Contains(output, "artifact_id") || !strings.Contains(output, "sha256") || !strings.Contains(output, "content_size") {
		t.Fatalf("CLI output leaked bytes or omitted reference facts: %s", output)
	}
}

func TestRunArtifactRequiresIdentityAndValidTypeBeforeRequest(t *testing.T) {
	t.Setenv(cliutil.EnvIdentityToken, "")
	file := filepath.Join(t.TempDir(), "report.log")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"artifact", file, "--type", "log"}, {"artifact", file, "--type", "diff"}} {
		if err := (&App{}).cmdRun(args); err == nil {
			t.Fatalf("accepted invalid command arguments: %v", args)
		}
	}
}
