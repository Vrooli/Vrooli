package runtimehandlers

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cli/scenariocli"
	"github.com/vrooli/vrooli/internal/clifreshness"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/setup"
	"github.com/vrooli/vrooli/internal/setupprivilege"
)

// What else belongs to a new version, so that a person types one line for it:
// the administrator helper before it, and the move of the settings after it.

// asItIs makes a vrooli do what it is told itself, instead of building a newer
// one from the Vrooli folder and handing the command on.
const asItIs = clifreshness.EnvDisable + "=0"

type helperRenewal interface {
	Installed() bool
	Needed() (bool, error)
	Ask(context.Context) error
	Run(context.Context) error
}

// helperOf is a variable for tests.
var helperOf = func(program, root string, out io.Writer) helperRenewal {
	return privilegebroker.Renewal{Program: program, Root: root, Session: func(ctx context.Context) privilegebroker.RenewalSession {
		return setupprivilege.NewSession(ctx, program, out, out)
	}, Password: func(ctx context.Context) error { return setupprivilege.AskPassword(ctx, out) }}
}

// renewHelperBefore runs before anything else has changed. Nobody can type a
// password for an agent, so there it is left to a person and doctor says so.
// The last look comes after the password: a person may take minutes for it.
func renewHelperBefore(ctx context.Context, helper helperRenewal, nobodyThere bool, lastLook func() error) error {
	needed, err := helper.Needed()
	if err != nil {
		return err
	}
	if needed = needed && !nobodyThere; needed {
		if err := helper.Ask(ctx); err != nil {
			return err
		}
	}
	if err := lastLook(); err != nil || !needed {
		return err
	}
	return helper.Run(ctx)
}

type modeMigration interface {
	PlanMove(context.Context) (controlplane.Move, error)
	RememberPlan(controlplane.Move) error
}

var movesOf = func(root, home string) modeMigration {
	return controlplane.Open(root, home)
}

// offerMove shows how every app will run and does it after a yes. Only the
// installed program may, so it is the one that is started.
func offerMove(ctx context.Context, root, home string, answers *bufio.Reader, stdin *os.File, stdout, stderr io.Writer) error {
	door := movesOf(root, home)
	plan, err := door.PlanMove(ctx)
	if err != nil {
		return err
	}
	if plan.Current {
		return nil
	}
	if plan.MovedAt != "" {
		_, err = fmt.Fprintf(stdout, "App preferences were already moved on %s.\n", plan.MovedAt)
		return err
	}
	proposed := plan
	for {
		if err := door.RememberPlan(proposed); err != nil {
			return err
		}
		if err := scenariocli.RenderMoveChanges(stdout, proposed); err != nil {
			return err
		}
		if len(plan.Review) > 0 {
			_, _ = fmt.Fprintln(stdout, "To change the proposal, type keep followed by comma-separated app names, keep all, or reset.")
		}
		_, _ = fmt.Fprint(stdout, "Do this now? [y/N] ")
		answer, readErr := answers.ReadString('\n')
		answer = strings.TrimSpace(answer)
		if readErr == nil && len(plan.Review) > 0 && (strings.HasPrefix(answer, "keep ") || answer == "reset") {
			keep := ""
			if answer != "reset" {
				keep = strings.TrimSpace(strings.TrimPrefix(answer, "keep "))
			}
			changed, err := plan.Keeping(keep)
			if err != nil {
				fmt.Fprintln(stderr, err)
				continue
			}
			proposed = changed
			continue
		}
		if readErr != nil || (!strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes")) {
			_, _ = fmt.Fprintln(stdout, "Not moved over. Until then no setting can be changed.")
			return nil
		}
		program, err := installedProgram(home)
		if err != nil {
			return err
		}
		args := []string{"scenario", "mode", "--move-over", "--plan", proposed.Plan}
		if len(proposed.KeepOn) > 0 {
			args = append(args, "--keep-on", strings.Join(proposed.KeepOn, ","))
		}
		return runInstalled(ctx, program, root, stdin, stdout, stderr, args...)
	}
}

// finishWithMove is the last step of an install and its exit code.
func finishWithMove(ctx context.Context, root, home string, answers *bufio.Reader, stdin *os.File, stdout, stderr io.Writer) int {
	if err := offerMove(ctx, root, home, answers, stdin, stdout, stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "The new version is installed and works. Check the app preferences before continuing. %v\n", err)
		writeMoveNotice(ctx, stdout, root, home)
		return 1
	}
	return 0
}

// runInstalled is a variable for tests. The command gets a process group of its
// own, so that a window that closes doesn't end it.
var runInstalled = func(ctx context.Context, program, root string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	command := exec.CommandContext(ctx, program, args...) // #nosec G204 -- the installed vrooli.
	command.Dir, command.Env = root, append(os.Environ(), asItIs)
	command.SysProcAttr = platform.DetachedProcessAttrs()
	command.Stdin, command.Stdout, command.Stderr = stdin, stdout, stderr
	return command.Run()
}

// outliveTheWindow lets this process go on when its terminal is closed.
func outliveTheWindow() (undo func()) { return unmoved(syscall.SIGHUP, syscall.SIGPIPE) }

func unmoved(by ...os.Signal) (undo func()) {
	heard := make(chan os.Signal, 1)
	signal.Notify(heard, by...)
	return func() { signal.Stop(heard) }
}

const whatInstallEnds = `  No app, no agent and no open session ends. Vrooli's supervisor and its own API start again: for less than a minute no app is started, woken or repaired, and lists of apps may stay empty.
`

type ownAPI interface {
	Stop()
	Start(context.Context, io.Writer) error
	Reads(context.Context) error
}

// apiOf is a variable for tests.
var apiOf = func(root, home string) (ownAPI, error) { return setup.OpenProjectAPI(root, home) }

// renewAPI puts the installed API in the place of the one from before. That one
// can't read the newer record, and would go on answering without it.
func renewAPI(ctx context.Context, api ownAPI, root, home string, stdout, stderr io.Writer) error {
	var err error
	if api == nil {
		api, err = apiOf(root, home)
	}
	if err == nil {
		err = api.Start(ctx, stdout)
	}
	if err == nil {
		err = api.Reads(ctx)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "The new version is installed, but its API does not work: %v\n  Vrooli goes on trying. To see whether it works by now: vrooli doctor\n", err)
	}
	return err
}

const asksForPassword = "  You are asked for the administrator password next. Without it nothing changes.\n"

// afterFailure says where a failed install leaves this computer.
func afterFailure(ctx context.Context, home string, helper helperRenewal, out io.Writer) {
	needed, err := helper.Needed()
	newHelper := err == nil && !needed && helper.Installed()
	plan, err := planGoBack(ctx, home)
	begun := err == nil && plan.Unfinished != nil
	if !newHelper && !begun {
		return
	}
	if newHelper {
		_, _ = fmt.Fprintln(out, "The administrator helper is the new one already. Until the install is finished it leaves the firewall as it is, so it can't let anything new in either.")
	}
	_, _ = fmt.Fprintln(out, "  To go on, repeat: make rebaseline")
	if begun {
		_, _ = fmt.Fprintln(out, "  To go back: vrooli runtime update go-back")
		return
	}
	if program, err := installedProgram(home); err == nil {
		older := helperOf(program, "", out)
		if differs, err := older.Needed(); err == nil && differs {
			_, _ = fmt.Fprintf(out, "  To go back: sudo %s %s setup broker\n", asItIs, program)
		}
	}
}

func installedProgram(home string) (string, error) {
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	return filepath.Join(bin, "vrooli"), err
}
