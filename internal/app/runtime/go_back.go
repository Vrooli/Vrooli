package runtimeapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/installed"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/projectapi"
	"github.com/vrooli/vrooli/internal/rebaselineprogress"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// GoBackPlan is the return to the vrooli and the registry from before an
// upgrade of the registry, or from before an install that was not finished.
type GoBackPlan struct {
	Registry scenarioruntime.WayBack
	// Unfinished is the install that is given up with it, if there is one. When
	// it had not upgraded the registry yet, Registry has no copy to go back to.
	Unfinished *rebaselineprogress.Progress
	// Program is the vrooli that was installed when the copy was made, and
	// Installed is where it goes.
	Program, Installed string
	// These two are replaced only by tests, which aren't the installed vrooli.
	ownsHome func() (bool, error)
	undoMove func(ctx context.Context, root, home string) (operatorstate.UndoneMove, error)
}

// PlanGoBack looks at what there is to go back to. It changes nothing.
func PlanGoBack(ctx context.Context, home string) (GoBackPlan, error) {
	paths, errState := preparedRebaselineStatePathsForHome(home)
	bin, errBin := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err := errors.Join(errState, errBin); err != nil {
		return GoBackPlan{}, err
	}
	plan := GoBackPlan{Installed: filepath.Join(bin, "vrooli"), ownsHome: installed.OwnsUserHome, undoMove: undoMove}
	progress, err := readPreparedRebaselineProgress(paths.progress)
	if err != nil {
		return GoBackPlan{}, err
	}
	registry, err := scenarioruntime.FindWayBack(ctx, home)
	if err != nil && !errors.Is(err, scenarioruntime.ErrNoWayBack) {
		return GoBackPlan{}, err
	}
	if preparedProgressIncomplete(progress) {
		plan.Unfinished = progress
		last, begun, errLast := keptBefore(paths.transitions, time.Now())
		if errLast != nil {
			return GoBackPlan{}, errLast
		}
		if err != nil || registry.CopiedAt.Before(begun) {
			// Any copy is from an earlier install and would go back too far.
			path, errPath := scenarioruntime.DefaultDBPath(home)
			if errPath != nil {
				return GoBackPlan{}, errPath
			}
			plan.Registry, plan.Program = scenarioruntime.WayBack{Path: path, CopiedAt: begun}, last
			return plan, differs(ctx, plan.Program, plan.Installed)
		}
	}
	if err != nil {
		return GoBackPlan{}, err
	}
	plan.Registry = registry
	plan.Program, _, err = keptBefore(paths.transitions, registry.CopiedAt)
	return plan, err
}

// differs refuses when the install that failed has not replaced the program.
func differs(ctx context.Context, before, now string) error {
	a, errA := coreactivation.ImageDigest(ctx, before)
	b, errB := coreactivation.ImageDigest(ctx, now)
	if err := errors.Join(errA, errB); err != nil {
		return err
	}
	if a == b {
		return errors.New("the installed vrooli is still the one from before")
	}
	return nil
}

func undoMove(ctx context.Context, root, home string) (operatorstate.UndoneMove, error) {
	// GoBack already has exclusive access and will restore the prior registry.
	// Opening that registry here could migrate it again during recovery.
	return operatorstate.New(operatorstate.ConfigForOperator(root, home)).UndoModes(ctx, nil)
}

// keptBefore is the vrooli that the last rebaseline before a moment replaced,
// and when that was. A later one may have kept a program that is as new as the
// registry.
func keptBefore(kept string, moment time.Time) (program string, at time.Time, err error) {
	entries, err := os.ReadDir(kept)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", at, err
	}
	for _, entry := range slices.Backward(entries) { // their names begin with the time
		if len(entry.Name()) < len(keptTime) {
			continue
		}
		at, err := time.Parse(keptTime, entry.Name()[:len(keptTime)])
		if err != nil || at.After(moment) {
			continue
		}
		program := filepath.Join(kept, entry.Name(), "vrooli")
		if info, err := os.Stat(program); err == nil && info.Mode().IsRegular() {
			return program, at, nil
		}
	}
	return "", time.Time{}, errors.New("the vrooli from before the upgrade was not kept, and the newer one would only upgrade the registry again")
}

const keptTime = "20060102T150405Z"

// Describe says what goes back and what is lost.
func (p GoBackPlan) Describe(out io.Writer) {
	if p.Registry.Copy == "" {
		_, _ = fmt.Fprintf(out, "Back to before the install that was not finished, %s.\n  vrooli:   %s\n", p.Registry.CopiedAt.Local().Format("2 January 2006 at 15:04"), p.Program)
		_, _ = fmt.Fprintln(out, "  Nothing is lost: that install had not changed the record of what runs here.")
		return
	}
	_, _ = fmt.Fprintf(out, "Back to %s, from version %d of the runtime registry to %d.\n", p.Registry.CopiedAt.Local().Format("2 January 2006 at 15:04"), p.Registry.From, p.Registry.To)
	_, _ = fmt.Fprintf(out, "  registry: %s\n  vrooli:   %s\n", p.Registry.Copy, p.Program)
	_, _ = fmt.Fprintln(out, "  Lost: what was started, stopped or used since then. The newer registry is kept beside the old one.")
	if len(p.Registry.NotInCopy) > 0 {
		_, _ = fmt.Fprintf(out, "  Apps that ran here only since then: %v. Their own data stays.\n", p.Registry.NotInCopy)
	}
	_, _ = fmt.Fprintln(out, "  If the settings were moved to modes, that is taken back too. Every other setting stays.")
}

// Allowed refuses when this isn't the installed vrooli. It is asked before
// anything stops.
func (p GoBackPlan) Allowed() error {
	owns, err := p.ownsHome()
	if err == nil && !owns {
		err = fmt.Errorf("the one that can is %s", p.Installed)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", operatorstate.ErrNotInstalled, err)
	}
	return nil
}

// GoBack does what the plan says. It refuses while any program has the registry
// open, and before that it changes nothing.
func (p GoBackPlan) GoBack(ctx context.Context, root, home string, out io.Writer) error {
	if err := p.Allowed(); err != nil {
		return err
	}
	if err := p.Registry.Unused(ctx); err != nil {
		return err
	}
	// The program is made ready first: it is the one step that needs room.
	ready := p.Installed + ".going-back"
	if err := copyProgram(p.Program, ready); err != nil {
		return errors.Join(fmt.Errorf("copy the older vrooli: %w; nothing was changed", err), os.Remove(ready))
	}
	placeAPI, err := p.readyAPI(root)
	if err != nil {
		return errors.Join(fmt.Errorf("copy the older vrooli-api: %w; nothing was changed", err), os.Remove(ready))
	}
	undone, err := p.undoMove(ctx, root, home)
	switch {
	case err == nil:
		_, _ = fmt.Fprintf(out, "Settings: the move to modes is taken back. As they were until now: %s\n", undone.Aside)
		for _, lost := range undone.Lost {
			_, _ = fmt.Fprintf(out, "  lost, chosen after the move: %s\n", lost.App)
		}
	case !errors.Is(err, operatorstate.ErrModesNotMoved):
		return errors.Join(fmt.Errorf("take back the move to modes: %w", err), os.Remove(ready))
	}
	if p.Registry.Copy != "" {
		aside, err := p.Registry.Take(ctx)
		if err != nil {
			return errors.Join(fmt.Errorf("the settings are back, the registry is not: %w; run this again", err), os.Remove(ready))
		}
		_, _ = fmt.Fprintf(out, "Registry: version %d is back. The newer one: %s\n", p.Registry.To, aside)
	}
	if err := placeAPI(); err != nil {
		_, _ = fmt.Fprintf(out, "The older vrooli-api could not be put back: %v\n", err)
	}
	if err := os.Rename(ready, p.Installed); err != nil {
		return fmt.Errorf("the registry is back, the vrooli is not: %w; put %s in the place of %s before you use vrooli again", err, ready, p.Installed)
	}
	_, _ = fmt.Fprintln(out, "vrooli: the older one is installed.")
	if err := p.giveUp(ctx, home); err != nil {
		_, _ = fmt.Fprintf(out, "The unfinished install could not be given up: %v\nThe next `make rebaseline` would go on with it.\n", err)
	}
	return nil
}

// giveUp ends an unfinished install, so that the next one brings a new version
// and doesn't go on with this one. Automatic updates stay paused until then.
func (p GoBackPlan) giveUp(ctx context.Context, home string) error {
	if p.Unfinished == nil {
		return nil
	}
	release, err := buildinfo.AcquireRootBundleWorkflow(ctx, home)
	if err != nil {
		return err
	}
	defer release()
	paths, err := preparedRebaselineStatePathsForHome(home)
	if err != nil {
		return err
	}
	_, err = completePreparedRebaselineRecovery(rebaselineEffects{removeBundle: cliinstall.RemoveRebaselineBundle}, home, p.Unfinished.Bundle, paths.progress, *p.Unfinished)
	return err
}

// readyAPI copies the older API beside every place where a vrooli looks for
// one, and returns the step that puts them there. The older vrooli looks in the
// build folder first. Without an older one, the newer one is moved aside: it
// would upgrade the registry again.
func (p GoBackPlan) readyAPI(root string) (place func() error, err error) {
	old := filepath.Join(filepath.Dir(p.Program), projectapi.Program)
	_, err = os.Stat(old)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	kept := err == nil
	var steps []func() error
	for _, api := range []string{filepath.Join(filepath.Dir(p.Installed), projectapi.Program), projectapi.Built(root)} {
		if _, err := os.Stat(api); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		if !kept {
			steps = append(steps, func() error { return os.Rename(api, api+".newer") })
			continue
		}
		ready := api + ".going-back"
		if err := copyProgram(old, ready); err != nil {
			return nil, errors.Join(err, os.Remove(ready))
		}
		steps = append(steps, func() error { return os.Rename(ready, api) })
	}
	return func() (err error) {
		for _, step := range steps {
			err = errors.Join(err, step())
		}
		return err
	}, nil
}

func copyProgram(from, to string) (err error) {
	source, err := os.Open(from) // #nosec G304 -- a path this package found under the runtime home.
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755) // #nosec G302 -- a program.
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	return errors.Join(err, target.Sync(), target.Close())
}
