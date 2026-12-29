package lifecycle

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqspec"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/values"
)

func withPortableMediaResolver(t *testing.T, platformOS, platformArch string, resolve func(context.Context, vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error)) {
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

func TestApplyPortableMediaEnvironmentIsPerAppAndHidesInternalPath(t *testing.T) {
	t.Setenv("PATH", "/usr/bin"+string(os.PathListSeparator)+"/bin")
	home, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg.exe"), []byte("ffmpeg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "ffprobe.exe"), []byte("ffprobe"), 0o644); err != nil {
		t.Fatal(err)
	}
	var requests []vrooliruntime.PortableMediaRequest
	withPortableMediaResolver(t, "windows", "amd64", func(_ context.Context, req vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error) {
		requests = append(requests, req)
		for _, declaration := range req.Declarations {
			if declaration.Name == "ffmpeg" && declaration.Required {
				return vrooliruntime.PortableMediaResolution{
					ProfileID: "profile", Root: filepath.Join(home, "root"), TreeSHA256: "tree",
					BinDir: bin, FFmpegPath: filepath.Join(bin, "ffmpeg.exe"), FFprobePath: filepath.Join(bin, "ffprobe.exe"),
					PortableTools: []string{"ffmpeg"},
				}, nil
			}
		}
		return vrooliruntime.PortableMediaResolution{}, nil
	})
	runner := &Runner{Home: home}
	declaring := scenario.Scenario{
		Slug: "media-app", Packaged: true,
		Manifest: scenario.ServiceManifest{HostTools: []hostreqspec.Declaration{{Name: "ffmpeg", Required: true, Reason: "media", When: []string{"start"}}}},
	}
	unrelated := scenario.Scenario{Slug: "notes-app", Packaged: true, Manifest: scenario.ServiceManifest{}}

	declaringEnv := map[string]string{"SCENARIO_NAME": "media-app"}
	if err := runner.applyPortableMediaEnvironment(t.Context(), declaring, declaringEnv); err != nil {
		t.Fatal(err)
	}
	if declaringEnv[portableMediaPathEnv] != bin {
		t.Fatalf("declaring app env = %+v, want internal portable path %q", declaringEnv, bin)
	}
	if len(requests) != 1 || requests[0].Home != home || requests[0].OS != "windows" || requests[0].Arch != "amd64" ||
		!slices.Equal(requests[0].When, []string{"start"}) || requests[0].Environment != "development" {
		t.Fatalf("resolution request = %+v", requests)
	}
	unrelatedEnv := map[string]string{"SCENARIO_NAME": "notes-app"}
	if err := runner.applyPortableMediaEnvironment(t.Context(), unrelated, unrelatedEnv); err != nil {
		t.Fatal(err)
	}
	if _, ok := unrelatedEnv[portableMediaPathEnv]; ok {
		t.Fatalf("unrelated app received portable media env: %+v", unrelatedEnv)
	}
	stepEnv := lifecycleStepEnvFrom(callerEnv(), phasesDevelop, declaringEnv)
	path := values.EnvValue(stepEnv, "PATH")
	if got := filepath.SplitList(path)[0]; got != bin {
		t.Fatalf("step PATH first entry = %q, want %q (PATH=%q)", got, bin, path)
	}
	if strings.Contains(strings.Join(stepEnv, "\n"), portableMediaPathEnv+"=") {
		t.Fatalf("internal portable media key leaked to child environment")
	}
	unrelatedStepEnv := lifecycleStepEnvFrom(callerEnv(), phasesDevelop, unrelatedEnv)
	if strings.Contains(values.EnvValue(unrelatedStepEnv, "PATH"), bin) {
		t.Fatalf("unrelated app PATH contains portable media bin: %q", values.EnvValue(unrelatedStepEnv, "PATH"))
	}
	if got := os.Getenv("PATH"); got != "/usr/bin"+string(os.PathListSeparator)+"/bin" {
		t.Fatalf("process-global PATH changed to %q", got)
	}

	// Source scenarios resolve the develop phase rather than start.
	source := scenario.Scenario{Slug: "dev-app", Manifest: scenario.ServiceManifest{HostTools: []hostreqspec.Declaration{{Name: "ffmpeg", Required: true, Reason: "media", When: []string{"develop"}}}}}
	if err := runner.applyPortableMediaEnvironment(t.Context(), source, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if got := requests[len(requests)-1].When; !slices.Equal(got, []string{"develop"}) {
		t.Fatalf("source app when = %v, want develop", got)
	}
}

func TestApplyPortableMediaEnvironmentBlocksDriftAndUnsatisfiedRequired(t *testing.T) {
	runner := &Runner{Home: t.TempDir()}
	item := scenario.Scenario{
		Slug:     "media-app",
		Manifest: scenario.ServiceManifest{HostTools: []hostreqspec.Declaration{{Name: "ffmpeg", Required: true, Reason: "media", When: []string{"develop"}}}},
	}
	withPortableMediaResolver(t, "windows", "amd64", func(context.Context, vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error) {
		return vrooliruntime.PortableMediaResolution{}, errors.New("portable drift")
	})
	env := map[string]string{"KEEP": "yes"}
	if err := runner.applyPortableMediaEnvironment(t.Context(), item, env); err == nil || !strings.Contains(err.Error(), "portable drift") {
		t.Fatalf("drift error = %v", err)
	}
	if len(env) != 1 || env["KEEP"] != "yes" {
		t.Fatalf("failed resolution polluted env: %+v", env)
	}

	withPortableMediaResolver(t, "windows", "amd64", func(context.Context, vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error) {
		return vrooliruntime.PortableMediaResolution{RequiredUnsatisfied: []string{"ffmpeg"}}, nil
	})
	if err := runner.applyPortableMediaEnvironment(t.Context(), item, map[string]string{}); err == nil || !strings.Contains(err.Error(), "ffmpeg") {
		t.Fatalf("unsatisfied required error = %v", err)
	}

	// Optional unresolved declarations preserve existing optional behavior.
	optional := scenario.Scenario{
		Slug:     "optional-app",
		Manifest: scenario.ServiceManifest{HostTools: []hostreqspec.Declaration{{Name: "ffmpeg", Required: false, Reason: "media", When: []string{"develop"}}}},
	}
	withPortableMediaResolver(t, "windows", "amd64", func(context.Context, vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error) {
		return vrooliruntime.PortableMediaResolution{}, nil
	})
	if err := runner.applyPortableMediaEnvironment(t.Context(), optional, map[string]string{}); err != nil {
		t.Fatalf("optional app should not block: %v", err)
	}
}

func TestLifecycleStepEnvDoesNotRepeatPortableResolutionPerStep(t *testing.T) {
	calls := 0
	withPortableMediaResolver(t, "windows", "amd64", func(context.Context, vrooliruntime.PortableMediaRequest) (vrooliruntime.PortableMediaResolution, error) {
		calls++
		return vrooliruntime.PortableMediaResolution{BinDir: t.TempDir(), PortableTools: []string{"ffmpeg"}}, nil
	})
	item := scenario.Scenario{
		Slug:     "media-app",
		Manifest: scenario.ServiceManifest{HostTools: []hostreqspec.Declaration{{Name: "ffmpeg", Required: true, Reason: "media", When: []string{"develop"}}}},
	}
	env := map[string]string{}
	if err := (&Runner{Home: t.TempDir()}).applyPortableMediaEnvironment(t.Context(), item, env); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		stepEnv := lifecycleStepEnvFrom(callerEnv(), phasesDevelop, env)
		if values.EnvValue(stepEnv, "PATH") == "" {
			t.Fatal("step PATH missing")
		}
	}
	if calls != 1 {
		t.Fatalf("portable resolution called %d times, want once for the launch env", calls)
	}
}
