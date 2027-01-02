//go:build image_tools_browser

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/boottest"
)

// The qualification client never takes a server address from the operator.
// Its only destination is this process's disposable, loopback-only service.
func TestCapabilityQualification(t *testing.T) {
	if os.Getenv("IMAGE_TOOLS_QUALIFICATION_REPORT") == "" {
		t.Skip("run python3 scripts/qualify_capabilities.py")
	}
	var prepare func(context.Context, string, string) error
	if names := os.Getenv("IMAGE_TOOLS_QUALIFICATION_MODELS"); names != "" {
		prepare = func(ctx context.Context, root, namespace string) error {
			return seedLocalModels(t, ctx, root, namespace, os.Getenv("IMAGE_TOOLS_QUALIFICATION_WEIGHTS"), strings.Split(names, ","), os.Getenv("IMAGE_TOOLS_QUALIFICATION_PYTHON"))
		}
	}
	boottest.Run(t, boottest.Config{
		Service: "image-tools-api", Variant: fmt.Sprintf("qualify%d", os.Getpid()), StartupTimeout: 30 * time.Second,
		Env: []string{
			"VROOLI_HOME=" + t.TempDir(), "VROOLI_AUTH_MODE=personal_local", "VROOLI_DATA_DIR=",
			"IMAGE_TOOLS_CPU_THREADS=2", "IMAGE_TOOLS_MODEL_AUTO_ACQUIRE=false",
			"UV_OFFLINE=1", "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1",
			"HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1", "NO_PROXY=localhost,127.0.0.1",
		},
		PrepareStorage: prepare,
		AfterHealthy: func(ctx context.Context, api string) error {
			check := exec.CommandContext(ctx, "python3", "-c", "import sys, qualify_capabilities as q; q.validate(sys.argv[1])", api)
			check.Dir = "../scripts"
			check.Stdout, check.Stderr = os.Stdout, os.Stderr
			return check.Run()
		},
	})
}
