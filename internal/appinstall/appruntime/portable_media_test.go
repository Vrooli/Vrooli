package appruntime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
)

func portableTestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":"1.0.0","service":{"name":"vrooli"}}`
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "service.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func withPortableAppResolver(t *testing.T, platformOS, platformArch string, resolve func(context.Context, vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error)) {
	t.Helper()
	previousResolve := resolvePortableMediaForApp
	previousPlatform := portableMediaPlatform
	resolvePortableMediaForApp = resolve
	portableMediaPlatform = func() (string, string) { return platformOS, platformArch }
	t.Cleanup(func() {
		resolvePortableMediaForApp = previousResolve
		portableMediaPlatform = previousPlatform
	})
}

func toolDeclaration(name string, required bool, when string) string {
	return fmt.Sprintf(`{"name":%q,"required":%t,"reason":"a test","when":[%q]}`, name, required, when)
}

func TestMissingUsesPortableMediaForDeclaredGenericToolsOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	t.Setenv("PATH", t.TempDir())
	runtime := New(portableTestRoot(t), home, nil)
	var requests []vrooliruntime.PortableMediaRequest
	withPortableAppResolver(t, "windows", "amd64", func(_ context.Context, req vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error) {
		requests = append(requests, req)
		tools := []string{}
		for _, declaration := range req.Declarations {
			if declaration.Name == "ffmpeg" || declaration.Name == "ffprobe" {
				tools = append(tools, declaration.Name)
			}
		}
		if len(tools) == 0 {
			return vrooliruntime.PortableMediaResolution{}, nil
		}
		slices.Sort(tools)
		return vrooliruntime.PortableMediaResolution{
			ProfileID: "profile", Root: filepath.Join(home, "root"), TreeSHA256: "tree",
			BinDir: filepath.Join(home, "root", "payload", "bin"), PortableTools: tools,
		}, nil
	})

	for _, tc := range []struct {
		name     string
		tools    string
		wantTool []string
	}{
		{"declared ffmpeg", toolDeclaration("ffmpeg", true, "start"), nil},
		{"declared ffprobe", toolDeclaration("ffprobe", true, "develop"), nil},
		{"both declared", toolDeclaration("ffmpeg", true, "start") + "," + toolDeclaration("ffprobe", true, "start"), nil},
		{"unrelated tool remains", toolDeclaration("uv", true, "develop"), []string{"uv"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := fmt.Sprintf(`{"service":{"name":"tide-notes"},"hostTools":[%s]}`, tc.tools)
			needs, err := runtime.Missing(t.Context(), []byte(manifest))
			if err != nil {
				t.Fatal(err)
			}
			names := make([]string, 0, len(needs))
			for _, need := range needs {
				names = append(names, need.Name)
			}
			slices.Sort(names)
			if !slices.Equal(names, tc.wantTool) {
				t.Fatalf("needs = %v, want %v", names, tc.wantTool)
			}
		})
	}
	if len(requests) == 0 {
		t.Fatal("portable resolver was not consulted")
	}
	for _, req := range requests {
		if req.Home != home || req.OS != "windows" || req.Arch != "amd64" || !slices.Equal(req.When, []string{"develop", "start"}) {
			t.Fatalf("unexpected resolver request: %+v", req)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "root")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("readiness created files in home: %v", err)
	}
}

func TestMissingPreservesExistingBehaviorForMissingOrDriftedPortable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	t.Setenv("PATH", t.TempDir())
	runtime := New(portableTestRoot(t), home, nil)
	manifest := []byte(`{"service":{"name":"tide-notes"},"hostTools":[` + toolDeclaration("ffmpeg", true, "start") + `]}`)

	// Missing portable leaves the generic requirement in place, so the app
	// still reports what it lacks.
	withPortableAppResolver(t, "windows", "amd64", func(context.Context, vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error) {
		return vrooliruntime.PortableMediaResolution{RequiredUnsatisfied: []string{"ffmpeg"}}, nil
	})
	needs, err := runtime.Missing(t.Context(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(needs) != 1 || needs[0].Name != "ffmpeg" || !needs[0].Required {
		t.Fatalf("missing portable needs = %+v", needs)
	}

	// Drift is a blocking error, never a silent fallback.
	withPortableAppResolver(t, "windows", "amd64", func(context.Context, vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error) {
		return vrooliruntime.PortableMediaResolution{}, errors.New("portable drift")
	})
	if _, err := runtime.Missing(t.Context(), manifest); err == nil || !strings.Contains(err.Error(), "portable drift") {
		t.Fatalf("drift error = %v", err)
	}

	// Provide never installs ffmpeg on its own.
	if err := runtime.Provide(t.Context(), manifest, []appinstall.Need{{Name: "ffmpeg", Required: true}}); !errors.Is(err, appinstall.ErrPlanChanged) {
		t.Fatalf("Provide(ffmpeg) error = %v, want ErrPlanChanged", err)
	}
}
