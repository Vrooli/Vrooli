package appinstall

import (
	"context"
	"errors"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
)

// planReset resets one app's saved data without removing the app. By default a
// copy is kept first; DeleteData is the explicit choice to lose it for good.
// The app is stopped before its data moves, so no database is copied while
// written.
func (a *Apps) planReset(ctx context.Context, plan *Plan, v view) error {
	switch v.Origin {
	case repocontract.AppAdded, repocontract.AppBundled:
	default:
		plan.Blocked = "This app is not one that Vrooli can reset."
		return nil
	}
	look, err := v.folder.data.Look(ctx)
	if err != nil {
		return err
	}
	copies, err := v.folder.data.Copies()
	if err != nil {
		return err
	}
	var mine []string
	for _, kept := range copies {
		if kept.Mine() {
			mine = append(mine, at(kept.KeptAt))
		}
	}
	plan.Data = &DataPlan{Bytes: look.Bytes}
	if plan.Wish.DeleteData {
		if err := v.folder.data.MayDelete(); err != nil {
			var refused appdata.Refusal
			if errors.As(err, &refused) {
				plan.Blocked = refused.Error() + " You can also reset it and keep a copy first."
				return nil
			}
			return err
		}
		if look.Nothing && len(copies) == 0 {
			plan.say(v.title() + " has no saved data to delete.")
			return nil
		}
		if err := a.sayDeleted(plan, v, look, mine); err != nil {
			return err
		}
		return nil
	}
	if look.Nothing && len(copies) == 0 {
		plan.say(v.title() + " has no saved data to reset.")
		return nil
	}
	fits, err := a.spaceFor(ctx, plan, look, DataCopy{})
	if err != nil {
		return err
	}
	if !fits && !look.Nothing {
		plan.Blocked = "There is not enough room to keep a copy of what you made with " + v.title() + " before resetting it."
		return nil
	}
	plan.Data.Kept = fits && !look.Nothing
	plan.say(v.title() + " starts again with no saved data.")
	if look.Nothing {
		plan.say("There is no current saved data. Copies you kept stay until you delete them.")
	} else if plan.Data.Kept {
		plan.say("What you made with it is kept as an older copy until you delete it.")
	}
	return nil
}

// reset keeps the installed release and starts it with empty saved places. The
// intent is on record before the app stops, so an interruption restarts the
// same release instead of leaving it stopped.
func (c *change) reset(ctx context.Context) (Outcome, error) {
	installed := c.installed
	if installed == nil {
		return Outcome{}, errors.New("this app is not on this computer")
	}
	running, err := c.runtime.Running(ctx, c.ID)
	if err != nil {
		return Outcome{}, err
	}
	try := appdata.Try{Release: installed.ID, ReleasedAt: installed.ReleasedAt, WasRunning: running, SameRelease: true}
	if err := c.folder.data.WriteTry(try); err != nil {
		return Outcome{}, plain(err)
	}
	c.say(StepStop, "Stopping it before clearing its saved data.")
	if err := c.runtime.Stop(ctx, c.ID); err != nil {
		return Outcome{}, errors.Join(err, c.folder.data.EndTry())
	}
	c.say(StepData, "Clearing its saved data.")
	var kept appdata.Copy
	if c.plan.Wish.DeleteData {
		if err := c.folder.data.Delete(); err != nil {
			return Outcome{}, errors.Join(plain(err), c.folder.data.EndTry())
		}
		kept = appdata.Copy{}
	} else {
		left := appdata.Left{Release: installed.ID, ReleasedAt: installed.ReleasedAt, Why: appdata.WhyReset}
		kept, err = c.folder.data.Clear(ctx, left)
		if err != nil {
			return Outcome{}, errors.Join(plain(err), c.folder.data.EndTry())
		}
	}
	c.step("data cleared")
	c.say(StepStart, "Starting it again.")
	if err := c.runtime.Start(ctx, c.ID, ""); err != nil {
		tidy := c.folder.data.EndTry()
		sentence := c.title() + "'s saved data was cleared, but it did not start. Try starting it again."
		if kept.ID() != "" {
			sentence += " A copy of what you made is kept until you delete it."
		}
		return Outcome{}, errors.Join(&DetailError{Sentence: appdata.Refusal(sentence), Detail: err}, tidy)
	}
	c.step("started")
	tidy := c.folder.data.EndTry()
	outcome := Outcome{App: c.ID, Release: &installed.Release, Sentence: c.title() + " starts again with no saved data."}
	if c.plan.Wish.DeleteData {
		outcome.Sentence = c.title() + " starts again, and everything you made with it is deleted."
	} else if kept.ID() != "" {
		outcome.Sentence += " What you made with it is kept as an older copy until you delete it."
	}
	if tidy != nil {
		outcome.Sentence += " Some leftovers will be tidied up later."
		outcome.Detail = tidy.Error()
	}
	return outcome, nil
}
