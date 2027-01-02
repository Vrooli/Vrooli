package nodebundle

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestSupportedTargetsAndAssetNames(t *testing.T) {
	targets := Targets()
	want := []Target{
		{OS: "linux", Arch: "amd64"},
		{OS: "linux", Arch: "arm64"},
		{OS: "darwin", Arch: "amd64"},
		{OS: "darwin", Arch: "arm64"},
		{OS: "windows", Arch: "amd64"},
		{OS: "windows", Arch: "arm64"},
	}
	if !slices.Equal(targets, want) {
		t.Fatalf("Targets() = %v, want %v", targets, want)
	}
	for _, target := range targets {
		if !Supported(target) {
			t.Fatalf("Supported(%v) = false", target)
		}
		ext := ""
		if target.OS == "windows" {
			ext = ".exe"
		}
		if got, want := CLIAssetName(target), "vrooli_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("CLIAssetName(%v) = %q, want %q", target, got, want)
		}
		if got, want := BridgeCLIAssetName(target), "vrooli-bridge-cli_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("BridgeCLIAssetName(%v) = %q, want %q", target, got, want)
		}
		if got, want := AgentAssetName(target), "vrooli-bridge-agent_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("AgentAssetName(%v) = %q, want %q", target, got, want)
		}
		if got, want := CompanionAssetName(target), "device-control-companion_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("CompanionAssetName(%v) = %q, want %q", target, got, want)
		}
		if got, want := WatchdogAssetName(target), "vrooli-watchdog_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("WatchdogAssetName(%v) = %q, want %q", target, got, want)
		}
		if got, want := AutohealLoopAssetName(target), "vrooli-autoheal-loop_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("AutohealLoopAssetName(%v) = %q, want %q", target, got, want)
		}
		if got := AutohealLoopManifestAssetName(target); got != AutohealLoopAssetName(target)+".freshness.json" {
			t.Fatalf("AutohealLoopManifestAssetName(%v) = %q", target, got)
		}
		cli, bridge, agent := Paths(target, false)
		if cli != "vrooli"+ext || bridge != "vrooli-bridge"+ext || agent != "vrooli-bridge-agent"+ext {
			t.Fatalf("Paths(%v, false) = %q %q %q", target, cli, bridge, agent)
		}
		watchdog, loop, manifest := SupportPaths(target, false)
		if watchdog != "vrooli-watchdog"+ext || loop != "vrooli-autoheal-loop"+ext || manifest != loop+".freshness.json" {
			t.Fatalf("SupportPaths(%v, false) = %q %q %q", target, watchdog, loop, manifest)
		}
	}
	if got, want := RuntimeBinDir("/home/u"), filepath.Join("/home/u", ".vrooli", "bin"); got != want {
		t.Fatalf("RuntimeBinDir = %q, want %q", got, want)
	}
	if Supported(Target{OS: "plan9", Arch: "amd64"}) {
		t.Fatal("unsupported target reported supported")
	}
}
