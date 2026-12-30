package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/appfailure"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
)

// Executor is everything the engine can do to this computer. Privileged
// means through the grant that setup provisioned, never with a password prompt.
type Executor interface {
	InstallTool(ctx context.Context, name string, privileged bool) error
	ApplySafeguard(ctx context.Context, name string, privileged bool) error
	SetEngine(ctx context.Context, engine string, on bool) error
	SetMode(ctx context.Context, app string, mode operatorstate.Mode) error
	ClearMode(ctx context.Context, app string) error
	RestartApp(ctx context.Context, app string) error
	ChangePackage(ctx context.Context, wish appinstall.Wish, digest string) error
	GiveRoom(ctx context.Context, app string) error
	SetRoom(ctx context.Context, app, kind string) error
	RemoveEngine(ctx context.Context, engine string) error
	TidyHouse(ctx context.Context) error
	KeepMine(ctx context.Context, app, release string) error
	SetRule(ctx context.Context, rule, value string) error
}

var ExecutorHere Executor = ControlPlane{}

// applyEffect is what one action does, and how long it may take.
type applyEffect struct {
	timeout time.Duration
	run     func(ctx context.Context, do Executor, item applyItem) error
}

// applyEffects is the whole vocabulary of the engine. A planner can only ask for
// what is in here.
var applyEffects = map[applydomain.Action]applyEffect{
	applydomain.InstallTool: {2 * time.Minute, func(ctx context.Context, do Executor, item applyItem) error {
		return do.InstallTool(ctx, item.Name, item.Privileged)
	}},
	applydomain.ApplySafeguard: {2 * time.Minute, func(ctx context.Context, do Executor, item applyItem) error {
		return do.ApplySafeguard(ctx, item.Name, item.Privileged)
	}},
	// Turning a shared part on may download it first.
	applydomain.SetEngine: {downloadTime, func(ctx context.Context, do Executor, item applyItem) error {
		return do.SetEngine(ctx, item.Name, item.Value == applydomain.On)
	}},
	// An app may have to wait for an engine to answer before it answers itself.
	applydomain.SetMode: {5 * time.Minute, func(ctx context.Context, do Executor, item applyItem) error {
		mode, err := operatorstate.ParseMode(item.Value)
		if err != nil {
			return err
		}
		return do.SetMode(ctx, item.Name, mode)
	}},
	applydomain.ClearMode: {time.Minute, func(ctx context.Context, do Executor, item applyItem) error {
		return do.ClearMode(ctx, item.Name)
	}},
	applydomain.RestartApp: {5 * time.Minute, func(ctx context.Context, do Executor, item applyItem) error {
		return do.RestartApp(ctx, item.Name)
	}},
	applydomain.AddPackage:    changePackage,
	applydomain.UpdatePackage: changePackage,
	applydomain.GoBackPackage: changePackage,
	applydomain.RemovePackage: changePackage,
	applydomain.GiveRoom: {10 * time.Second, func(ctx context.Context, do Executor, item applyItem) error {
		return do.GiveRoom(ctx, item.Name)
	}},
	applydomain.SetRoom: {10 * time.Second, func(ctx context.Context, do Executor, item applyItem) error {
		return do.SetRoom(ctx, item.Name, item.Value)
	}},
	applydomain.RemoveEngine: {3 * time.Minute, func(ctx context.Context, do Executor, item applyItem) error {
		return do.RemoveEngine(ctx, item.Name)
	}},
	applydomain.TidyHouse: {10 * time.Second, func(ctx context.Context, do Executor, _ applyItem) error {
		return do.TidyHouse(ctx)
	}},
	applydomain.KeepMine: {10 * time.Second, func(ctx context.Context, do Executor, item applyItem) error {
		return do.KeepMine(ctx, item.Name, item.Value)
	}},
	applydomain.SetRule: {time.Minute, func(ctx context.Context, do Executor, item applyItem) error {
		return do.SetRule(ctx, item.Name, item.Value)
	}},
}

// downloadTime allows for a large download on a slow line.
const downloadTime = 30 * time.Minute

var changePackage = applyEffect{downloadTime, func(ctx context.Context, do Executor, item applyItem) error {
	agreed, err := applydomain.ReadAgreedPackage(item.Value)
	if err != nil {
		return err
	}
	if agreed.SourceReview != "" {
		source, err := resolvePlanReviewSource(agreed.SourceReview, agreed.Wish.App, agreed.Wish.Action)
		if err != nil {
			return err
		}
		agreed.Wish.Source = source
	}
	return do.ChangePackage(ctx, agreed.Wish, agreed.Digest)
}}

func executeApplyItem(ctx context.Context, item applyItem) error {
	effect, known := applyEffects[item.Action]
	if !known {
		return fmt.Errorf("unsupported apply action %q", item.Action)
	}
	itemCtx, cancel := context.WithTimeout(ctx, effect.timeout)
	defer cancel()
	err := effect.run(itemCtx, ExecutorHere, item)
	if errors.Is(itemCtx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s timed out after %s: %w", item.Name, effect.timeout, context.DeadlineExceeded)
	}
	return err
}

type needsElevationError struct{ Command string }

func (e *needsElevationError) Error() string {
	return fmt.Sprintf("needs_elevation: the setup-provisioned grant is unavailable; run `vrooli setup --sudo-mode=ask`, then retry `%s`", e.Command)
}

type ControlPlane struct{}

// ApplyCapability does one change that an engine asked a person for. The caller
// checks what is waiting and clears the secrets.
func (e ControlPlane) ApplyCapability(ctx context.Context, request operatorcapability.ActionRequest) (operatorcapability.Result, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return operatorcapability.Result{}, fmt.Errorf("encode capability action: %w", err)
	}
	output, runErr := e.runNamedWithInput(ctx, append(payload, '\n'), "vrooli", "capability", "apply", "--json")
	var result operatorcapability.Result
	if err := json.Unmarshal(output, &result); err != nil && runErr == nil {
		return result, fmt.Errorf("decode capability result: %w", err)
	}
	return result, runErr
}

func (e ControlPlane) run(ctx context.Context, args ...string) error {
	return e.runNamed(ctx, "vrooli", args...)
}

func (ControlPlane) runNamed(ctx context.Context, name string, args ...string) error {
	_, err := (ControlPlane{}).runNamedWithInput(ctx, nil, name, args...)
	return err
}

func (ControlPlane) runNamedWithInput(ctx context.Context, input []byte, commandName string, args ...string) ([]byte, error) {
	// A reviewed desktop plan uses the per-user supervisor for every change.
	// Reject stale source-only work before looking up any host program.
	if appinstall.DesktopPin() != "" {
		return nil, errors.New("this desktop cannot change the host installation")
	}
	command := doors.Command(ctx, commandName, args...)
	if input != nil {
		command.Stdin = bytes.NewReader(input)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("control plane %s stdout pipe: %w", strings.Join(args, " "), err)
	}
	stderr, err := command.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("control plane %s stderr pipe: %w", strings.Join(args, " "), err)
	}
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("control plane %s start: %w", strings.Join(args, " "), err)
	}
	var outputMu sync.Mutex
	var output []string
	readPipe := func(pipe io.ReadCloser) {
		defer pipe.Close()
		scanner := bufio.NewScanner(pipe)
		for scanner.Scan() {
			outputMu.Lock()
			output = append(output, scanner.Text())
			outputMu.Unlock()
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); readPipe(stdout) }()
	go func() { defer wg.Done(); readPipe(stderr) }()
	wg.Wait()
	waitErr := command.Wait()
	if waitErr != nil {
		outputMu.Lock()
		joined := strings.TrimSpace(strings.Join(output, "\n"))
		outputMu.Unlock()
		return []byte(joined), fmt.Errorf("control plane %s failed: %w: %s", strings.Join(args, " "), waitErr, joined)
	}
	outputMu.Lock()
	joined := strings.TrimSpace(strings.Join(output, "\n"))
	outputMu.Unlock()
	return []byte(joined), nil
}

func (e ControlPlane) InstallTool(ctx context.Context, name string, privileged bool) error {
	return e.changeHost(ctx, privileged, "host", "install", name, "--json", "--sudo-mode", "error")
}

func (e ControlPlane) ApplySafeguard(ctx context.Context, name string, privileged bool) error {
	return e.changeHost(ctx, privileged, "host", "safeguard", name, "--json", "--sudo-mode", "error")
}

func (e ControlPlane) changeHost(ctx context.Context, privileged bool, args ...string) error {
	if privileged {
		return e.runGranted(ctx, args...)
	}
	return e.run(ctx, args...)
}

func (e ControlPlane) runGranted(ctx context.Context, args ...string) error {
	executable, err := doors.LookPath("vrooli")
	if err != nil {
		return &needsElevationError{Command: "vrooli " + strings.Join(args, " ")}
	}
	audit := privilegedApplyAudit{Executable: executable, Args: append([]string(nil), args...)}
	defer func() { _ = audit.write() }()
	if err := e.runNamed(ctx, "sudo", append([]string{"-n", executable}, args...)...); err != nil {
		if isElevationDenied(err) {
			audit.Outcome = "needs_elevation"
			return &needsElevationError{Command: executable + " " + strings.Join(args, " ")}
		}
		audit.Outcome = "failed"
		return err
	}
	audit.Outcome = "applied"
	return nil
}

func isElevationDenied(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "a password is required") || strings.Contains(message, "not allowed to execute") || strings.Contains(message, "may not run sudo") || strings.Contains(message, "no tty present")
}

func (ControlPlane) SetEngine(ctx context.Context, engine string, on bool) error {
	return doors.Engine().SetEngine(ctx, engine, on)
}

func (ControlPlane) SetMode(ctx context.Context, app string, mode operatorstate.Mode) error {
	return doors.Engine().SetMode(ctx, app, mode)
}

func (ControlPlane) ClearMode(ctx context.Context, app string) error {
	return doors.Engine().ClearMode(ctx, app)
}

func (e ControlPlane) RestartApp(ctx context.Context, app string) error {
	return e.run(ctx, "scenario", "restart", app, "--json")
}

// ChangePackage does one exact package plan. A new release that did not answer
// and was taken back is a failed change, with the installer's own sentence.
func (ControlPlane) ChangePackage(ctx context.Context, wish appinstall.Wish, digest string) error {
	outcome, err := doors.Packages().Apply(ctx, wish, digest, func(appinstall.Progress) {})
	if err == nil && outcome.Returned {
		// The person reads the sentence. The technical reason goes to the log.
		slog.Default().Warn("a package change was taken back", "app", wish.App, "action", wish.Action, "detail", outcome.Detail)
		return appfailure.Text(outcome.Sentence)
	}
	if err != nil {
		slog.Default().Warn("a package change failed", "app", wish.App, "action", wish.Action, "error", err)
		return appfailure.Fail(err)
	}
	if wish.Action == appinstall.ActionRemove {
		// Nothing starts what is gone, so a setting that stays behind is untidy and
		// no reason to call the removal failed.
		if clearErr := doors.Engine().ClearMode(ctx, wish.App); clearErr != nil && !errors.Is(clearErr, controlplane.ErrNotFound) {
			slog.Default().Warn("a removed app is still in the settings", "app", wish.App, "error", clearErr)
		}
	}
	return nil
}

func (ControlPlane) GiveRoom(ctx context.Context, app string) error {
	return doors.House().Give(ctx, app)
}

func (ControlPlane) SetRoom(ctx context.Context, app, kind string) error {
	return doors.House().SetKind(ctx, app, kind)
}

func (ControlPlane) RemoveEngine(ctx context.Context, engine string) error {
	return doors.Engine().RemoveEngine(ctx, engine)
}

func (ControlPlane) TidyHouse(ctx context.Context) error { return doors.House().Tidy(ctx) }

func (ControlPlane) KeepMine(ctx context.Context, app, release string) error {
	return doors.House().KeepMine(ctx, app, release)
}

func (ControlPlane) SetRule(ctx context.Context, rule, value string) error {
	rules := doors.OpenRules()
	if rules == nil {
		return errors.New("there is no house rule called " + rule)
	}
	return rules.Set(ctx, rule, value)
}
