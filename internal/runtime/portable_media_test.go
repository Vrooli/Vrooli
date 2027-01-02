package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/tools/ffmpeg"
)

func fakePortableLookup(t *testing.T, home string) (ffmpeg.LookupResult, string) {
	t.Helper()
	root := filepath.Join(home, ".vrooli", "opt", ffmpeg.ToolName, ffmpeg.VersionDir)
	bin := filepath.Join(root, "payload", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return ffmpeg.LookupResult{
		ProfileID: ffmpeg.ProfileID, Root: root, Version: ffmpeg.Version, TreeSHA256: ffmpeg.TreeSHA256,
		FFmpegPath: filepath.Join(bin, "ffmpeg.exe"), FFprobePath: filepath.Join(bin, "ffprobe.exe"),
	}, bin
}

func withPortableLookup(t *testing.T, lookup func(context.Context, string) (ffmpeg.LookupResult, error)) {
	t.Helper()
	previous := portableMediaLookup
	portableMediaLookup = lookup
	t.Cleanup(func() { portableMediaLookup = previous })
}

func decl(name string, required bool, when ...string) hostreqspec.Declaration {
	return hostreqspec.Declaration{Name: name, Required: required, Reason: "test", When: when}
}

func TestResolvePortableMediaPairAndExactDeclaredTools(t *testing.T) {
	home := t.TempDir()
	result, bin := fakePortableLookup(t, home)
	calls := 0
	withPortableLookup(t, func(context.Context, string) (ffmpeg.LookupResult, error) {
		calls++
		return result, nil
	})
	for _, tc := range []struct {
		name      string
		decls     []hostreqspec.Declaration
		when      []string
		wantTools []string
		wantCalls int
	}{
		{"ffmpeg start", []hostreqspec.Declaration{decl("ffmpeg", true, "start")}, []string{"start"}, []string{"ffmpeg"}, 1},
		{"ffprobe develop", []hostreqspec.Declaration{decl("ffprobe", true, "develop")}, []string{"develop"}, []string{"ffprobe"}, 1},
		{"pair from one lookup", []hostreqspec.Declaration{decl("ffprobe", true, "develop", "start"), decl("ffmpeg", true, "start")}, []string{"start"}, []string{"ffmpeg", "ffprobe"}, 1},
		{"setup only excluded", []hostreqspec.Declaration{decl("ffmpeg", true, "setup")}, []string{"start"}, nil, 0},
		{"renderer and profile names excluded", []hostreqspec.Declaration{decl("ffmpeg-video", true, "start"), decl("ffmpeg-portable", true, "start")}, []string{"start"}, nil, 0},
		{"unrelated app excluded", []hostreqspec.Declaration{decl("uv", true, "start"), decl("node", true, "start")}, []string{"start"}, nil, 0},
		{"optional still resolved", []hostreqspec.Declaration{decl("ffmpeg", false, "start")}, []string{"start"}, []string{"ffmpeg"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls = 0
			got, err := ResolvePortableMedia(t.Context(), PortableMediaRequest{
				Home: home, OS: "windows", Arch: "amd64", When: tc.when,
				Declarations: tc.decls, SystemTool: func(string) bool { return false },
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.PortableTools, tc.wantTools) {
				t.Fatalf("portable tools = %v, want %v", got.PortableTools, tc.wantTools)
			}
			if calls != tc.wantCalls {
				t.Fatalf("lookup calls = %d, want %d", calls, tc.wantCalls)
			}
			if tc.wantTools == nil {
				if got.UsesPortable() || got.BinDir != "" || len(got.RequiredUnsatisfied) != 0 {
					t.Fatalf("unexpected resolution: %+v", got)
				}
				return
			}
			if !got.UsesPortable() || got.BinDir != bin || got.Root != result.Root || got.TreeSHA256 != ffmpeg.TreeSHA256 {
				t.Fatalf("unsafe resolution: %+v", got)
			}
			if len(got.RequiredUnsatisfied) != 0 {
				t.Fatalf("required unsatisfied = %v", got.RequiredUnsatisfied)
			}
		})
	}
}

func TestResolvePortableMediaRespectsExplicitSystemTool(t *testing.T) {
	home := t.TempDir()
	result, _ := fakePortableLookup(t, home)
	calls := 0
	withPortableLookup(t, func(context.Context, string) (ffmpeg.LookupResult, error) {
		calls++
		return result, nil
	})
	got, err := ResolvePortableMedia(t.Context(), PortableMediaRequest{
		Home: home, OS: "windows", Arch: "amd64", When: []string{"start"},
		Declarations: []hostreqspec.Declaration{decl("ffmpeg", true, "start")},
		SystemTool:   func(name string) bool { return name == "ffmpeg" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || got.UsesPortable() || !slices.Equal(got.SystemTools, []string{"ffmpeg"}) || len(got.RequiredUnsatisfied) != 0 {
		t.Fatalf("explicit system tool was shadowed or hashed: calls=%d %+v", calls, got)
	}
	if len(got.SatisfiedTools()) != 0 {
		t.Fatalf("system ffmpeg must stay with its normal host handler, got satisfied %v", got.SatisfiedTools())
	}
	probe, err := ResolvePortableMedia(t.Context(), PortableMediaRequest{
		Home: home, OS: "windows", Arch: "amd64", When: []string{"start"},
		Declarations: []hostreqspec.Declaration{decl("ffprobe", true, "start")},
		SystemTool:   func(name string) bool { return name == "ffprobe" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || probe.UsesPortable() || !slices.Equal(probe.SystemTools, []string{"ffprobe"}) || !slices.Equal(probe.SatisfiedTools(), []string{"ffprobe"}) {
		t.Fatalf("system ffprobe without a handler = calls %d %+v satisfied %v", calls, probe, probe.SatisfiedTools())
	}
	calls = 0

	// With one explicit system tool, the pair must not shadow it to provide
	// the missing sibling.
	got, err = ResolvePortableMedia(t.Context(), PortableMediaRequest{
		Home: home, OS: "windows", Arch: "amd64", When: []string{"start"},
		Declarations: []hostreqspec.Declaration{decl("ffmpeg", true, "start"), decl("ffprobe", true, "start")},
		SystemTool:   func(name string) bool { return name == "ffmpeg" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || got.UsesPortable() || !slices.Equal(got.SystemTools, []string{"ffmpeg"}) || !slices.Equal(got.RequiredUnsatisfied, []string{"ffprobe"}) {
		t.Fatalf("mixed explicit system and portable = calls %d %+v", calls, got)
	}
}

func TestSystemToolLookupRespectsExplicitManifestPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg.exe"), []byte("system"), 0o755); err != nil {
		t.Fatal(err)
	}
	available := SystemToolLookup(map[string]string{"PATH": bin})
	if !available("ffmpeg") || available("ffprobe") {
		t.Fatalf("manifest PATH availability = ffmpeg:%v ffprobe:%v", available("ffmpeg"), available("ffprobe"))
	}
	hostLookup := SystemToolLookup(nil)
	if hostLookup("ffmpeg") {
		t.Fatal("empty isolated host PATH reported a system ffmpeg")
	}
}

func TestResolvePortableMediaPlatformEnvironmentAndPlatformGate(t *testing.T) {
	home := t.TempDir()
	result, _ := fakePortableLookup(t, home)
	calls := 0
	withPortableLookup(t, func(context.Context, string) (ffmpeg.LookupResult, error) {
		calls++
		return result, nil
	})
	for _, tc := range []struct {
		name      string
		os, arch  string
		env       string
		decls     []hostreqspec.Declaration
		wantCalls int
	}{
		{"linux unsupported", "linux", "amd64", "development", []hostreqspec.Declaration{decl("ffmpeg", true, "start")}, 0},
		{"windows arm64 unsupported", "windows", "arm64", "development", []hostreqspec.Declaration{decl("ffmpeg", true, "start")}, 0},
		{"linux declaration gate", "windows", "amd64", "development", []hostreqspec.Declaration{{Name: "ffmpeg", Required: true, Reason: "test", When: []string{"start"}, Platforms: []string{"linux"}}}, 0},
		{"production only elsewhere", "windows", "amd64", "development", []hostreqspec.Declaration{{Name: "ffmpeg", Required: true, Reason: "test", When: []string{"start"}, Environments: []string{"production"}}}, 0},
		{"production matches", "windows", "amd64", "production", []hostreqspec.Declaration{{Name: "ffmpeg", Required: true, Reason: "test", When: []string{"start"}, Environments: []string{"production"}}}, 1},
		{"manual system declaration untouched", "windows", "amd64", "development", []hostreqspec.Declaration{{Name: "ffmpeg", Required: true, Reason: "test", When: []string{"start"}, Manual: true}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls = 0
			got, err := ResolvePortableMedia(t.Context(), PortableMediaRequest{
				Home: home, OS: tc.os, Arch: tc.arch, Environment: tc.env,
				When: []string{"start"}, Declarations: tc.decls,
				SystemTool: func(string) bool { return false },
			})
			if err != nil {
				t.Fatal(err)
			}
			if calls != tc.wantCalls {
				t.Fatalf("lookup calls = %d, want %d", calls, tc.wantCalls)
			}
			if tc.wantCalls == 0 && (got.UsesPortable() || len(got.SatisfiedTools()) != 0) {
				t.Fatalf("unexpected resolution %+v", got)
			}
			if tc.wantCalls == 1 && !got.UsesPortable() {
				t.Fatalf("expected portable resolution: %+v", got)
			}
		})
	}
}

func TestResolvePortableMediaMissingAndNegativeStates(t *testing.T) {
	home := t.TempDir()
	requiredDecl := []hostreqspec.Declaration{decl("ffmpeg", true, "start")}
	optionalDecl := []hostreqspec.Declaration{decl("ffmpeg", false, "start")}
	request := func(decls []hostreqspec.Declaration) PortableMediaRequest {
		return PortableMediaRequest{
			Home: home, OS: "windows", Arch: "amd64", When: []string{"start"},
			Declarations: decls, SystemTool: func(string) bool { return false },
		}
	}
	withPortableLookup(t, func(context.Context, string) (ffmpeg.LookupResult, error) {
		return ffmpeg.LookupResult{}, ffmpeg.ErrNotInstalled
	})
	got, err := ResolvePortableMedia(t.Context(), request(requiredDecl))
	if err != nil || got.UsesPortable() || !slices.Equal(got.RequiredUnsatisfied, []string{"ffmpeg"}) {
		t.Fatalf("missing required = %+v err=%v", got, err)
	}
	got, err = ResolvePortableMedia(t.Context(), request(optionalDecl))
	if err != nil || got.UsesPortable() || len(got.RequiredUnsatisfied) != 0 {
		t.Fatalf("missing optional = %+v err=%v", got, err)
	}
	for _, state := range []error{ffmpeg.ErrDrift, ffmpeg.ErrUnmanaged} {
		withPortableLookup(t, func(context.Context, string) (ffmpeg.LookupResult, error) {
			return ffmpeg.LookupResult{}, state
		})
		if _, err := ResolvePortableMedia(t.Context(), request(requiredDecl)); !errors.Is(err, state) {
			t.Fatalf("required %v error = %v, want refusal", state, err)
		}
		got, err := ResolvePortableMedia(t.Context(), request(optionalDecl))
		if err != nil || got.UsesPortable() {
			t.Fatalf("optional %v = %+v err=%v", state, got, err)
		}
	}
}

func TestResolvePortableMediaRefusesUnvalidatedPair(t *testing.T) {
	home := t.TempDir()
	base, bin := fakePortableLookup(t, home)
	for _, tc := range []struct {
		name   string
		mutate func(*ffmpeg.LookupResult)
	}{
		{"wrong profile", func(l *ffmpeg.LookupResult) { l.ProfileID = "other" }},
		{"wrong version", func(l *ffmpeg.LookupResult) { l.Version = "0" }},
		{"wrong tree", func(l *ffmpeg.LookupResult) { l.TreeSHA256 = strings.Repeat("a", 64) }},
		{"split pair", func(l *ffmpeg.LookupResult) { l.FFprobePath = filepath.Join(t.TempDir(), "ffprobe.exe") }},
		{"outside root", func(l *ffmpeg.LookupResult) {
			other := filepath.Join(t.TempDir(), "payload", "bin")
			l.Root = other
			l.FFmpegPath = filepath.Join(other, "ffmpeg.exe")
			l.FFprobePath = filepath.Join(other, "ffprobe.exe")
		}},
		{"relative path", func(l *ffmpeg.LookupResult) { l.Root = "relative" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := base
			tc.mutate(&result)
			withPortableLookup(t, func(context.Context, string) (ffmpeg.LookupResult, error) { return result, nil })
			if _, err := ResolvePortableMedia(t.Context(), PortableMediaRequest{
				Home: home, OS: "windows", Arch: "amd64", When: []string{"start"},
				Declarations: []hostreqspec.Declaration{decl("ffmpeg", true, "start")},
				SystemTool:   func(string) bool { return false },
			}); err == nil {
				t.Fatalf("invalid lookup accepted; bin=%q", bin)
			}
		})
	}
}

func TestResolvePortableMediaRefusesRealDriftedRoot(t *testing.T) {
	home := t.TempDir()
	runtimeRoot, err := repocontract.VrooliUserRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(runtimeRoot, "opt", ffmpeg.ToolName, ffmpeg.VersionDir)
	if err := os.MkdirAll(filepath.Join(root, "payload", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := `{"profile_id":"` + ffmpeg.ProfileID + `","tool_name":"` + ffmpeg.ToolName + `"}`
	if err := os.WriteFile(filepath.Join(root, "receipt.json"), []byte(marker), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = ResolvePortableMedia(t.Context(), PortableMediaRequest{
		Home: home, OS: "windows", Arch: "amd64", When: []string{"start"},
		Declarations: []hostreqspec.Declaration{decl("ffmpeg", true, "start")},
		SystemTool:   func(string) bool { return false },
	})
	if !errors.Is(err, ffmpeg.ErrDrift) {
		t.Fatalf("real drifted root error = %v, want ErrDrift", err)
	}
}

func TestEnforceUsesPortableMediaOnlyForScenarioDeclarations(t *testing.T) {
	home := t.TempDir()
	result, _ := fakePortableLookup(t, home)
	calls := 0
	withPortableLookup(t, func(context.Context, string) (ffmpeg.LookupResult, error) {
		calls++
		return result, nil
	})
	previousPlatform := portableMediaPlatform
	portableMediaPlatform = func() (string, string) { return "windows", "amd64" }
	t.Cleanup(func() { portableMediaPlatform = previousPlatform })
	previousLookPath := hostreqkit.LookPathFn
	hostreqkit.LookPathFn = func(string) (string, error) { return "", os.ErrNotExist }
	t.Cleanup(func() { hostreqkit.LookPathFn = previousLookPath })

	var captured hostreq.Resolution
	scenarioReq := hostreqspec.ResolvedRequirement{
		Name: "ffmpeg", Kind: hostreqspec.KindTool, Required: true,
		Provenance: []hostreqspec.Provenance{{Kind: "scenario", Name: "app"}},
	}
	rootReq := hostreqspec.ResolvedRequirement{
		Name: "docker", Kind: hostreqspec.KindTool, Required: true,
		Provenance: []hostreqspec.Provenance{{Kind: "root", Name: "vrooli"}},
	}
	deps := enforceDeps{
		resolve: func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
			return hostreq.Resolution{Tools: []hostreqspec.ResolvedRequirement{rootReq, scenarioReq}}, nil
		},
		ensure: func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
			captured = resolution
			return hostreqkit.Report{Environment: opts.Environment}, nil
		},
	}
	report, err := enforceWithContext(t.Context(), deps, Options{
		Root: "/repo", Home: home, When: "start", Environment: "development",
		ScenarioPaths: []string{"/repo/scenarios/app"}, Label: "scenario",
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("lookup calls = %d, want 1 for the scenario declaration", calls)
	}
	if len(captured.Tools) != 1 || captured.Tools[0].Name != "docker" {
		t.Fatalf("ensure resolution = %+v, want only the unrelated root requirement", captured.Tools)
	}
	var ffmpegStatus *hostreqkit.ItemStatus
	for i := range report.Tools {
		if report.Tools[i].Name == "ffmpeg" {
			ffmpegStatus = &report.Tools[i]
		}
	}
	if ffmpegStatus == nil || ffmpegStatus.ExecutionState != hostreqkit.ExecutionAlreadyPresent || !ffmpegStatus.Installed {
		t.Fatalf("portable report status = %+v", report.Tools)
	}
	if ffmpegStatus.Evidence["portable_media_root"] != result.Root {
		t.Fatalf("portable evidence = %+v", ffmpegStatus.Evidence)
	}

	// Drift blocks enforcement before any host ensure call.
	withPortableLookup(t, func(context.Context, string) (ffmpeg.LookupResult, error) {
		return ffmpeg.LookupResult{}, ffmpeg.ErrDrift
	})
	ensureCalled := false
	deps.ensure = func(hostreqkit.EnsureOptions, hostreq.Resolution) (hostreqkit.Report, error) {
		ensureCalled = true
		return hostreqkit.Report{}, nil
	}
	if _, err := enforceWithContext(t.Context(), deps, Options{
		Root: "/repo", Home: home, When: "start", ScenarioPaths: []string{"/repo/scenarios/app"},
	}); !errors.Is(err, ffmpeg.ErrDrift) {
		t.Fatalf("drift enforcement error = %v, want ErrDrift", err)
	}
	if ensureCalled {
		t.Fatal("drift reached host ensure")
	}
}
