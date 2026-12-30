package releaseinstall

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func lockTestDirectory(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("directory write permissions are not enforced the same way on windows")
	}
	dir := filepath.Join(t.TempDir(), "locked")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	return dir
}

func TestInstallReportsSetupInvocationAndExitTruthfully(t *testing.T) {
	t.Run("run setup not requested", func(t *testing.T) {
		fixture := newFixtureRelease(t)
		result, err := Install(context.Background(), fixture.options(t.TempDir()))
		if err != nil {
			t.Fatalf("Install: %v", err)
		}
		if result.SetupRan || result.SetupExitCode != 0 {
			t.Fatalf("result setup = ran %v exit %d, want never dispatched", result.SetupRan, result.SetupExitCode)
		}
	})
	t.Run("setup success", func(t *testing.T) {
		fixture := newFixtureRelease(t)
		opts := fixture.options(t.TempDir())
		opts.RunSetup = true
		opts.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			return 0, nil
		}
		result, err := Install(context.Background(), opts)
		if err != nil {
			t.Fatalf("Install: %v", err)
		}
		if !result.SetupRan || result.SetupExitCode != 0 {
			t.Fatalf("result setup = ran %v exit %d, want ran exit 0", result.SetupRan, result.SetupExitCode)
		}
	})
	t.Run("setup exit failure is preserved", func(t *testing.T) {
		fixture := newFixtureRelease(t)
		opts := fixture.options(t.TempDir())
		opts.RunSetup = true
		opts.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			return 7, nil
		}
		result, err := Install(context.Background(), opts)
		var setupExit *SetupExitError
		if !errors.As(err, &setupExit) || setupExit.Code != 7 {
			t.Fatalf("Install error = %v, want preserved SetupExitError code 7", err)
		}
		if !result.SetupRan || result.SetupExitCode != 7 {
			t.Fatalf("result setup = ran %v exit %d, want ran exit 7", result.SetupRan, result.SetupExitCode)
		}
	})
	t.Run("setup launch failure did not dispatch", func(t *testing.T) {
		fixture := newFixtureRelease(t)
		opts := fixture.options(t.TempDir())
		opts.RunSetup = true
		launchErr := errors.New("launch refused by fixture")
		opts.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			return 0, launchErr
		}
		result, err := Install(context.Background(), opts)
		if !errors.Is(err, launchErr) {
			t.Fatalf("Install error = %v, want preserved launch error", err)
		}
		if result.SetupRan || result.SetupExitCode != 0 {
			t.Fatalf("result setup = ran %v exit %d, want not dispatched", result.SetupRan, result.SetupExitCode)
		}
	})
	t.Run("predispatch source failure", func(t *testing.T) {
		fixture := newFixtureRelease(t)
		home := t.TempDir()
		opts := fixture.options(home)
		opts.RunSetup = true
		opts.SourceDir = filepath.Join(lockTestDirectory(t), "source")
		setupCalls := 0
		opts.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			setupCalls++
			return 0, nil
		}
		result, err := Install(context.Background(), opts)
		if err == nil {
			t.Fatal("Install succeeded despite source extraction failure")
		}
		if result.SetupRan || result.SetupExitCode != 0 || setupCalls != 0 {
			t.Fatalf("predispatch result setup = ran %v exit %d calls %d, want not dispatched", result.SetupRan, result.SetupExitCode, setupCalls)
		}
		var staged *installStageError
		if !errors.As(err, &staged) || staged.stage != installStageSource {
			t.Fatalf("Install error stage = %+v, want source", staged)
		}
	})
}

func TestConfirmFullSetupReportsSetupStageTruthfully(t *testing.T) {
	ctx := t.Context()

	t.Run("predispatch source failure", func(t *testing.T) {
		f, anchor := fullSetupFixture(t)
		home := t.TempDir()
		req := fullSetupRequest(f, anchor, home)
		req.SourceDir = filepath.Join(lockTestDirectory(t), "source")
		setupRuns := 0
		req.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			setupRuns++
			return 0, nil
		}
		plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatalf("reviewPreparedFullSetup: %v", err)
		}
		prepared.close()
		outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath())
		if err == nil {
			t.Fatal("confirmFullSetup succeeded despite source extraction failure")
		}
		if outcome.Complete || outcome.SetupRan || outcome.SetupExitCode != 0 || outcome.Result.SetupRan || setupRuns != 0 {
			t.Fatalf("outcome = %+v setupRuns=%d, want incomplete without setup dispatch", outcome, setupRuns)
		}
		if outcome.Message == "" || !strings.Contains(outcome.Message, "source") || !strings.Contains(outcome.Message, "setup did not run") {
			t.Fatalf("message = %q, want source stage explanation", outcome.Message)
		}
		if strings.Contains(outcome.Message, home) || strings.Contains(outcome.Message, req.SourceDir) || strings.Contains(outcome.Message, err.Error()) {
			t.Fatalf("message leaks raw detail: %q", outcome.Message)
		}
	})

	t.Run("actual setup failure", func(t *testing.T) {
		f, anchor := fullSetupFixture(t)
		home := t.TempDir()
		req := fullSetupRequest(f, anchor, home)
		req.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			return 7, nil
		}
		plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatalf("reviewPreparedFullSetup: %v", err)
		}
		prepared.close()
		outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath())
		var setupExit *SetupExitError
		if !errors.As(err, &setupExit) || setupExit.Code != 7 {
			t.Fatalf("confirmFullSetup error = %v, want preserved SetupExitError code 7", err)
		}
		if outcome.Complete || !outcome.SetupRan || outcome.SetupExitCode != 7 || !outcome.Result.SetupRan || outcome.Result.SetupExitCode != 7 {
			t.Fatalf("outcome = %+v, want observed setup exit 7", outcome)
		}
		if outcome.Message == "" || !strings.Contains(outcome.Message, "code 7") || strings.Contains(outcome.Message, "Retry the same reviewed plan to recover") {
			t.Fatalf("message = %q, want safe setup failure explanation without blind retry", outcome.Message)
		}
		if strings.Contains(outcome.Message, home) || strings.Contains(outcome.Message, err.Error()) {
			t.Fatalf("message leaks raw detail: %q", outcome.Message)
		}
	})

	t.Run("post setup failure", func(t *testing.T) {
		f, anchor := fullSetupFixture(t)
		home := t.TempDir()
		req := fullSetupRequest(f, anchor, home)
		req.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			if err := os.Remove(ReceiptPath(home)); err != nil {
				return 1, err
			}
			return 0, nil
		}
		plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatalf("reviewPreparedFullSetup: %v", err)
		}
		prepared.close()
		outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath())
		if err == nil {
			t.Fatal("confirmFullSetup succeeded despite post-setup evidence failure")
		}
		if outcome.Complete || !outcome.SetupRan || outcome.SetupExitCode != 0 || !outcome.Result.SetupRan || outcome.Result.SetupExitCode != 0 {
			t.Fatalf("outcome = %+v, want setup ran successfully before post-setup failure", outcome)
		}
		if outcome.Message == "" || !strings.Contains(outcome.Message, "verification evidence") {
			t.Fatalf("message = %q, want post-setup stage explanation", outcome.Message)
		}
		if strings.Contains(outcome.Message, home) || strings.Contains(outcome.Message, err.Error()) {
			t.Fatalf("message leaks raw detail: %q", outcome.Message)
		}
	})

	t.Run("success", func(t *testing.T) {
		f, anchor := fullSetupFixture(t)
		home := t.TempDir()
		req := fullSetupRequest(f, anchor, home)
		req.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			return 0, nil
		}
		plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatalf("reviewPreparedFullSetup: %v", err)
		}
		prepared.close()
		outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatalf("confirmFullSetup: %v", err)
		}
		if !outcome.Complete || !outcome.SetupRan || outcome.SetupExitCode != 0 || !outcome.Result.SetupRan || outcome.Result.SetupExitCode != 0 {
			t.Fatalf("outcome = %+v, want complete truthful setup success", outcome)
		}
	})
}
