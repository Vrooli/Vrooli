package nodebootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	nodestate "github.com/vrooli/platform-go/nodestate"

	"github.com/vrooli/vrooli/internal/cliinstall"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

// postRuntimeCLI returns the host-native Vrooli CLI used by post-online
// maintenance. Darwin prebuilt runs build their own runtime CLI; every other
// host uses the same effective CLI that setup used (the materialized prebuilt
// CLI or the running release/install CLI).
func (e *Engine) postRuntimeCLI() string {
	candidate := e.runtimeCLI
	if candidate == "" {
		candidate = e.effectiveVrooliBin()
	}
	if candidate == "" || !isExecutable(candidate, e.goos) {
		return ""
	}
	return candidate
}

func (e *Engine) stepBuildProjectBinaries(ctx context.Context) (stepResult, error) {
	if e.opts.SetupProfile == projectsetup.ProfileMinimal {
		return skip("low-resource setup profile does not build control-plane binaries"), nil
	}
	cli := e.postRuntimeCLI()
	if cli == "" {
		return skip("no runtime vrooli CLI to build with"), nil
	}
	env := []string{"VROOLI_SOURCE_ROOT=" + e.opts.CheckoutDir}
	result, err := e.runCombined(ctx, cli, []string{"build"}, e.opts.CheckoutDir, env, nil)
	e.writeLog(result)
	if err != nil || result.ExitCode != 0 {
		return ok("project binary build failed; the control-plane API will start from source (see output above)"), nil
	}
	return ok(fmt.Sprintf("project binaries built into %s", filepath.Join(e.opts.CheckoutDir, nodestate.RuntimeDirName, "build"))), nil
}

func (e *Engine) stepRestartStale(ctx context.Context) (stepResult, error) {
	budget := restartBudget(e)
	if budget <= 0 {
		return skip("deferred; set BRIDGE_RESTART_STALE_BUDGET to a positive bounded budget for an explicit maintenance window"), nil
	}
	cli := e.postRuntimeCLI()
	if cli == "" {
		return skip("no runtime vrooli CLI to restart scenarios with"), nil
	}
	listResult, listErr := e.runCapture(ctx, cli, []string{"scenario", "list", "--json"})
	if listErr != nil || listResult.ExitCode != 0 {
		recoverResult, recoverErr := e.run(ctx, ExecSpec{
			Name: cli, Args: []string{"develop", "--scenarios", "none", "--onboarding", "none", "--sudo-mode", "skip"},
			Stdout: e.logOut, Stderr: e.logOut,
		})
		if recoverErr != nil || recoverResult.ExitCode != 0 {
			return skip("could not list running scenarios, even after restarting the control-plane API"), nil
		}
		listResult, listErr = e.runCapture(ctx, cli, []string{"scenario", "list", "--json"})
		if listErr != nil || listResult.ExitCode != 0 {
			return skip("could not list running scenarios, even after restarting the control-plane API"), nil
		}
	}
	var listing struct {
		Scenarios []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"scenarios"`
	}
	_ = json.Unmarshal([]byte(listResult.Stdout), &listing)
	started := e.rt.Now()
	restarted := 0
	failed := ""
	deferred := ""
	for _, scenario := range listing.Scenarios {
		if scenario.Status != "running" || scenario.Name == "" {
			continue
		}
		if e.rt.Now().Sub(started) >= time.Duration(budget)*time.Second {
			deferred += " " + scenario.Name
			continue
		}
		freshness, freshErr := e.runCapture(ctx, cli, []string{"scenario", "freshness", scenario.Name, "--json"})
		if freshErr != nil || freshness.ExitCode != 0 {
			continue
		}
		var state struct {
			Stale bool `json:"stale"`
		}
		if json.Unmarshal([]byte(freshness.Stdout), &state) != nil || !state.Stale {
			continue
		}
		restart, restartErr := e.runCapture(ctx, cli, []string{"scenario", "restart", scenario.Name})
		if restartErr == nil && restart.ExitCode == 0 {
			restarted++
		} else {
			e.writeLog(restart)
			failed += " " + scenario.Name
		}
	}
	detail := fmt.Sprintf("restarted %d stale scenario(s)", restarted)
	if failed != "" {
		detail += "; did not restart cleanly:" + failed
	}
	if deferred != "" {
		detail += fmt.Sprintf("; not checked within the %ds budget (restart them if stale):%s", budget, deferred)
	}
	return ok(detail), nil
}

func (e *Engine) artifactRoot() string {
	return nodestate.OnboardingArtifactsDir(e.goos, e.home, e.rt.getenv("LOCALAPPDATA"))
}

func (e *Engine) forgetInstallPrefix(prefix string) {
	record, err := cliinstall.LoadInstallRecord(e.home)
	if err != nil || len(record.Entries) == 0 {
		return
	}
	kept := make([]cliinstall.InstallEntry, 0, len(record.Entries))
	for _, entry := range record.Entries {
		if filepath.Clean(entry.Path) == filepath.Clean(prefix) || pathWithin(entry.Path, prefix) {
			continue
		}
		kept = append(kept, entry)
	}
	if len(kept) == len(record.Entries) {
		return
	}
	record.Entries = kept
	_ = cliinstall.WriteInstallRecord(e.home, record)
}

func (e *Engine) stepPruneArtifacts(_ context.Context) (stepResult, error) {
	root := e.artifactRoot()
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return skip("no onboarding artifacts on this node"), nil
	}
	current := ""
	if e.prebuilt && e.opts.VrooliBin != "" {
		current = filepath.Dir(e.opts.VrooliBin)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return skip("no onboarding artifacts on this node"), nil
	}
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "artifacts-") {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if dir == current {
			continue
		}
		if err := os.RemoveAll(dir); err == nil {
			removed++
			e.forgetInstallPrefix(dir)
		}
	}
	kept := current
	if kept == "" {
		kept = "none"
	}
	return ok(fmt.Sprintf("removed %d earlier artifact directories; kept %s", removed, kept)), nil
}
