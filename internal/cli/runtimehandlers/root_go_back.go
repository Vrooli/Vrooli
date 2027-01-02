package runtimehandlers

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	platform "github.com/vrooli/platform-go"
	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/updatelog"
)

const whatGoBackEnds = `  All apps and engines stop for some minutes and are started again. What they have stored stays.
  Web Console closes too. Its terminals go on, and you see them again when it is back. An agent that is using an app at that moment may break off.
`

// runRootGoBack shows the way back and takes it after a person's yes.
func runRootGoBack(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer, resolveSourceRoot func() (string, error)) int {
	dryRun, tasksUnknown := slices.Equal(args, []string{"--dry-run"}), slices.Equal(args, []string{"--yes", tasksUnknownFlag})
	yes := tasksUnknown || slices.Equal(args, []string{"--yes"})
	if len(args) > 0 && !dryRun && !yes {
		_, _ = fmt.Fprintln(stderr, rootUpdateUsage)
		return 2
	}
	if !dryRun && refuseAgentSession("go-back", stderr) {
		return 1
	}
	home, err := config.HomeDir()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	log := updatelog.New(home)
	out := log.Both(stdout)
	if !dryRun {
		log.Begin("way back")
		defer outliveTheWindow()()
	}
	if err := goBack(ctx, home, wayBackAnswers{dryRun: dryRun, yes: yes, tasksUnknown: tasksUnknown}, stdin, out, log, resolveSourceRoot); err != nil {
		_, _ = fmt.Fprintln(out, err)
		log.End(false)
		return 1
	}
	log.End(true)
	return 0
}

// tasksUnknownFlag is the second yes, for a queue that can't be read.
const tasksUnknownFlag = "--tasks-unknown"

// wayBackAnswers is what was said on the command line.
type wayBackAnswers struct{ dryRun, yes, tasksUnknown bool }

// goBack asks for everything first. Afterwards Web Console is closed, and
// somebody on a phone could answer nothing any more.
func goBack(ctx context.Context, home string, said wayBackAnswers, stdin *os.File, out io.Writer, log *updatelog.Log, resolveSourceRoot func() (string, error)) error {
	plan, err := planGoBack(ctx, home)
	if err != nil {
		return err
	}
	plan.Describe(out)
	_, _ = fmt.Fprint(out, whatGoBackEnds)
	answers := bufio.NewReader(stdin)
	accepted := said.tasksUnknown
	goOnAnyway := func(why string) bool {
		if accepted {
			return true
		}
		if said.yes || said.dryRun {
			_, _ = fmt.Fprintf(out, "Without a keyboard, say that you accept this with --yes %s\n", tasksUnknownFlag)
			return false
		}
		_, _ = fmt.Fprint(out, why+"Go on all the same? Type yes: ")
		answer, err := answers.ReadString('\n')
		accepted = err == nil && strings.TrimSpace(answer) == "yes"
		return accepted
	}
	if err := noTaskOpen(ctx, home, goOnAnyway); err != nil {
		return err
	}
	if err := mayGoBack(plan); err != nil {
		return err
	}
	if said.dryRun {
		_, _ = fmt.Fprintln(out, "Nothing was changed.")
		return nil
	}
	log.SayWhere(out)
	if !said.yes {
		_, _ = fmt.Fprint(out, "Go back? Type yes: ")
		answer, err := answers.ReadString('\n')
		if err != nil || strings.TrimSpace(answer) != "yes" {
			_, _ = fmt.Fprintln(out, "Nothing was changed. Without a keyboard, say it with --yes.")
			return nil
		}
	}
	root, err := resolveSourceRoot()
	if err != nil {
		return err
	}
	// The older helper can't read the newer record and takes away the firewall
	// rules of apps. They all stop now anyway. A task may have started while
	// somebody was typing.
	if err := renewHelperBefore(ctx, helperOf(plan.Program, root, out), !interactiveTerminal(stdin), func() error { return noTaskOpen(ctx, home, goOnAnyway) }); err != nil {
		return fmt.Errorf("the way back has not begun: %w", err)
	}
	return takeWayBack(ctx, plan, root, home, out)
}

// planGoBack, goBackNow and the services are variables for tests.
var (
	planGoBack = runtimeapp.PlanGoBack
	mayGoBack  = runtimeapp.GoBackPlan.Allowed
	goBackNow  = runtimeapp.GoBackPlan.GoBack
	whatRuns   = func(ctx context.Context, root, home string) (controlplane.WhatRuns, error) {
		return controlplane.Open(root, home).WhatRuns(ctx)
	}
	unusedNow  = scenarioruntime.RegistryUnused
	unusedWait = 2 * time.Minute
	service    = func(ctx context.Context, verb string, units ...string) error {
		return shell.NewCommandContext(ctx, "systemctl", append([]string{"--user", verb}, units...)...).Run()
	}
)

// takeWayBack stops everything, goes back and starts everything. Whatever goes
// wrong in between, Vrooli is started again with the program that is installed
// then.
func takeWayBack(ctx context.Context, plan runtimeapp.GoBackPlan, root, home string, out io.Writer) error {
	installedNow := plan.Installed // where it is; which one it is changes below
	step := func(args ...string) error {
		return runInstalled(ctx, installedNow, root, nil, out, out, args...)
	}
	// Opened now, because this program is too new for the older records.
	api, err := apiOf(root, home)
	if err != nil {
		return fmt.Errorf("find Vrooli's own API: %w. Nothing was stopped", err)
	}
	ran, err := whatRuns(ctx, root, home)
	if err != nil { // a broken version must never be a reason to keep it
		_, _ = fmt.Fprintf(out, "What runs now can't be read: %v\nAfterwards only what Vrooli always starts comes back by itself. Start the rest yourself.\n", err)
	}
	defer unmoved(os.Interrupt)() // half a way back is worse than either end
	held := holdServices(ctx)
	_, _ = fmt.Fprintln(out, "Stopping everything ...")
	// Whether all of it stopped is seen at the record below.
	err = errors.Join(step("stop"), step("runtime", "supervisor", "uninstall", "--user"))
	// "stop" leaves Vrooli's own API running, and the newer one would upgrade the
	// record again. The supervisor that keeps it is gone now.
	api.Stop()
	if err != nil {
		_, _ = fmt.Fprintf(out, "Not everything said that it stopped: %v\n", err)
	}
	if err = awaitUnused(ctx, home); err == nil {
		// Looked at again: the newer vrooli upgrades the record when it first
		// writes there, and after an unfinished install that was "stop" just now.
		if plan, err = planGoBack(ctx, home); err == nil {
			err = goBackNow(plan, ctx, root, home, out)
		}
	}
	if err != nil {
		_, _ = fmt.Fprintf(out, "%v\n", err)
	}
	_, _ = fmt.Fprintln(out, "Starting everything again ...")
	again := errors.Join(step("runtime", "supervisor", "install", "--user"), api.Start(ctx, out))
	var oneLine sync.Mutex
	ran.Start(ctx, func(ctx context.Context, args ...string) error {
		if err := runInstalled(ctx, installedNow, root, nil, io.Discard, io.Discard, args...); err != nil {
			return fmt.Errorf("%w. To see why: vrooli %s", err, strings.Join(args, " "))
		}
		return nil
	}, func(format string, args ...any) {
		oneLine.Lock()
		defer oneLine.Unlock()
		_, _ = fmt.Fprintf(out, "  "+format+"\n", args...)
	})
	if len(held) > 0 {
		again = errors.Join(again, service(ctx, "start", held...))
	}
	if again != nil {
		again = fmt.Errorf("start again: %w; to do it by hand: vrooli develop", again)
	}
	if err != nil {
		return errors.Join(errors.New("the way back was not finished, for the reason above. To repeat it: vrooli runtime update go-back"), again)
	}
	if again == nil {
		_, _ = fmt.Fprintln(out, "Done. The older Vrooli runs again.")
	}
	return again
}

// holdServices stops what would start Vrooli again in the middle, and says what
// it stopped. The supervisor is not among it: it has its own way out.
func holdServices(ctx context.Context) []string {
	supervisor, _ := platform.CoreUnitByID(platform.CoreUnitRuntimeSupervisor)
	var held []string
	for _, unit := range platform.CoreSystemdUnits() {
		if unit != supervisor.Systemd && service(ctx, "is-active", "--quiet", unit) == nil && service(ctx, "stop", unit) == nil {
			held = append(held, unit)
		}
	}
	return held
}

// awaitUnused gives programs that look at the record for a moment time to end.
func awaitUnused(ctx context.Context, home string) error {
	ctx, cancel := context.WithTimeout(ctx, unusedWait)
	defer cancel()
	for {
		err := unusedNow(ctx, home)
		if err == nil || !errors.Is(err, scenarioruntime.ErrRegistryOpen) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Second):
		}
	}
}
