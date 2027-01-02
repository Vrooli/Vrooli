package exec

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"workspace-sandbox/internal/types"
)

func TestBuildBwrapArgsEmitsFixedToolchainRootDestination(t *testing.T) {
	sb := &types.Sandbox{ID: uuid.New(), MergedDir: "/sb/merged", LowerDir: "/sb/lower"}
	cfg := DefaultBwrapConfig()
	cfg.ToolchainRoots["go"] = "/host/toolchain/go"
	args := BuildBwrapArgs(sb, cfg)
	joined := strings.Join(args, " ")
	for _, want := range []string{"--dir /opt", "--dir /opt/deployment-manager-builder", "--ro-bind /host/toolchain/go /opt/deployment-manager-builder/go"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in args: %s", want, joined)
		}
	}
}
