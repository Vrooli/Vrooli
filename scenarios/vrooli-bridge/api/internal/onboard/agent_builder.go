package onboard

import (
	"context"
	"debug/buildinfo"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/platform-go/nodestate"
)

// NewPairedAgentBuilder uses the same control-plane source as working-tree
// onboarding. This update needs only the agent. Never rebuild or transfer a
// CLI, privileged helper, checkout, setup scripts or credentials with it.
func NewPairedAgentBuilder(root string) func(context.Context, string) ([]byte, error) {
	return func(ctx context.Context, arch string) ([]byte, error) {
		if !filepath.IsAbs(root) || !supportedBridgeTarget(NodePlatform{OS: "darwin", Arch: arch}) {
			return nil, errors.New("a controller checkout and a supported Mac architecture are required")
		}
		stage, err := os.MkdirTemp("", "vrooli-paired-agent-")
		if err != nil {
			return nil, errors.New("cannot stage the Bridge agent on this controller")
		}
		defer os.RemoveAll(stage)
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		output := filepath.Join(stage, nodestate.AgentServiceName)
		args := []string{"build", "-mod=readonly", "-buildvcs=false", "-trimpath", "-ldflags=-s -w", "-o", output, "."}
		env := append(os.Environ(), "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0", "GOOS=darwin", "GOARCH="+arch)
		module := filepath.Join(root, "scenarios", "vrooli-bridge", "agent")
		if err := runArtifactCommand(ctx, module, args, "go", env); err != nil {
			return nil, errors.New("this controller could not build the paired Mac agent")
		}
		f, err := os.Lstat(output)
		if err != nil || !f.Mode().IsRegular() || f.Size() <= 0 || f.Size() > nodestate.MaxAgentBuildBytes {
			return nil, errors.New("unexpected paired agent build output")
		}
		info, err := buildinfo.ReadFile(output)
		if err != nil || info.Path != "vrooli-bridge/agent" {
			return nil, errors.New("the controller build is not the Bridge agent")
		}
		settings := make(map[string]string)
		for _, entry := range info.Settings {
			settings[entry.Key] = entry.Value
		}
		if settings["GOOS"] != "darwin" || settings["GOARCH"] != arch || settings["CGO_ENABLED"] != "0" {
			return nil, errors.New("the controller build does not match this Mac")
		}
		data, err := os.ReadFile(output)
		if err != nil {
			return nil, errors.New("cannot read the paired agent build")
		}
		return data, nil
	}
}
