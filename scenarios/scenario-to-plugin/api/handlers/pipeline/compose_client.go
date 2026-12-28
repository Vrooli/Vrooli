package pipeline

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"connectrpc.com/connect"
	repocontract "github.com/vrooli/repo-contract-go"
	comp "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/composition"
	conf "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/conformance"
)

// ComposeServiceClient produces the same archive as the scenario service,
// including CLI distribution, secret, checksum and conformance checks.
// It never signs or runs a package, writes a database or contacts a service.
func ComposeServiceClient(ctx context.Context, root, scenario string) ([]byte, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("use an absolute source directory")
	}
	tmp, err := os.MkdirTemp("", "compose-service-client-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	h := newHandler(root, nil, func(context.Context) (string, error) { return tmp, nil })
	m, _, err := h.read(scenario)
	if err != nil || m.serviceClient() == nil {
		return nil, errors.New("expected a standalone service client declaration")
	}
	target, err := repocontract.ScenarioCLIManifestPath(root, scenario)
	if err != nil {
		return nil, err
	}
	reply, err := h.Compose(ctx, connect.NewRequest(&comp.ComposeRequest{Scenario: scenario, TargetCliManifest: target}))
	if err != nil {
		return nil, err
	}
	p := reply.Msg.Package
	check, err := h.Check(ctx, connect.NewRequest(&conf.CheckRequest{PackageId: p.Id}))
	if err != nil {
		return nil, err
	}
	if !check.Msg.Passed {
		return nil, fmt.Errorf("client conformance failed: %v", check.Msg.Findings)
	}
	data, err := os.ReadFile(filepath.Join(p.ArtifactRoot, ".agent-plugin.tar.gz"))
	if err != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(data)) != p.Digest {
		return nil, errors.New("composed archive changed")
	}
	return data, nil
}
