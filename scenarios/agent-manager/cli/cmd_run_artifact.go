package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
)

const maxRunArtifactBytes = 64 << 20

var cliRunArtifactNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (a *App) runArtifact(args []string) error {
	fs := flag.NewFlagSet("run artifact", flag.ContinueOnError)
	typeName := fs.String("type", "", "Artifact type: log, validation, summary, or other")
	name := fs.String("name", "", "Safe artifact filename (defaults to the input file's basename)")
	jsonOutput := fs.Bool("json", false, "Print the artifact reference as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: agent-manager run artifact <file> --type <log|validation|summary|other> [--name <basename>] [--json]")
	}
	if !validCLIArtifactType(*typeName) {
		return fmt.Errorf("--type must be one of log, validation, summary, other")
	}
	path := fs.Arg(0)
	artifactName := *name
	if artifactName == "" {
		artifactName = filepath.Base(path)
	}
	if !cliRunArtifactNamePattern.MatchString(artifactName) {
		return fmt.Errorf("artifact name must be a plain filename of at most 128 safe ASCII characters")
	}
	identityToken := strings.TrimSpace(ambient.Getenv(cliutil.EnvIdentityToken))
	if identityToken == "" {
		return fmt.Errorf("a verified active run identity is required; run this command inside an Agent Manager run")
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open artifact file: %w", err)
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxRunArtifactBytes+1))
	if err != nil {
		return fmt.Errorf("read artifact file: %w", err)
	}
	if len(content) > maxRunArtifactBytes {
		return fmt.Errorf("artifact file exceeds the 64 MiB limit")
	}
	if a == nil || a.services == nil || a.services.Runs == nil || a.services.Runs.api == nil {
		return fmt.Errorf("agent-manager API client is unavailable")
	}
	client := apiconnect.NewAgentManagerServiceClient(http.DefaultClient, a.services.Runs.api.BaseURL())
	req := connect.NewRequest(&apipb.StoreRunArtifactRequest{Type: *typeName, Name: artifactName, Content: content})
	req.Header().Set(cliutil.HeaderAgentIdentityToken, identityToken)
	response, err := client.StoreRunArtifact(context.Background(), req)
	if err != nil {
		return err
	}
	result := map[string]any{"artifact_id": response.Msg.GetArtifactId(), "sha256": response.Msg.GetSha256(), "content_size": response.Msg.GetContentSize()}
	if *jsonOutput {
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		cliutil.PrintJSON(payload)
		return nil
	}
	fmt.Printf("Artifact ID: %s\nSHA-256: %s\nSize: %d bytes\n", response.Msg.GetArtifactId(), response.Msg.GetSha256(), response.Msg.GetContentSize())
	return nil
}

func validCLIArtifactType(value string) bool {
	switch value {
	case "log", "validation", "summary", "other":
		return true
	default:
		return false
	}
}
