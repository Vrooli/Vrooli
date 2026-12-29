package scenariocli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

func houseSpecs() []commandtree.Spec[CommandID] {
	policy := commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot}
	return []commandtree.Spec[CommandID]{
		{
			Name: string(CommandMode), Group: "Lifecycle and Utility Commands", Handler: CommandMode, Suggestable: true, RootPolicy: policy,
			Summary: "Show or choose how an app runs: always_on, when_needed or put_away",
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "app"}, {Name: "mode"}},
				Options: []commandtree.OptionArg{
					{Name: "--move-over", Description: "Give every app its first mode, once, from the older settings; a copy of those is kept"},
					{Name: "--plan", ValueName: "name", Description: "With --move-over: the list you saw, by the name --dry-run gave it"},
					{Name: "--keep-on", ValueName: "apps", Description: "Keep selected open apps always on during the move. Give comma-separated names from the review list or all"},
					{Name: "--dry-run", Description: "With --move-over: only print the list and its name"},
					{Name: "--undo", Description: "With --move-over: take the move back; other settings stay as they are"},
					commandtree.JSONOption(),
				},
			},
		},
		{
			Name: string(CommandWake), Group: "Lifecycle and Utility Commands", Handler: CommandWake, Suggestable: true, RootPolicy: policy,
			Summary: "Open an app: start it when it sleeps, wait until it answers and print its address",
			Args:    commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "app", Required: true}}, Options: []commandtree.OptionArg{commandtree.JSONOption()}},
		},
	}
}

// ModeRequest asks to list, read or set modes, or to do the one move.
type ModeRequest struct {
	App                    string
	Mode                   operatorstate.Mode
	MoveOver, DryRun, Undo bool
	Plan, KeepOn           string
	JSON                   bool
}

func ParseModeRequest(globalsJSON bool, args []string) (ModeRequest, error) {
	spec := commandSpec(CommandMode)
	parsed, err := commandtree.ParseArgs("scenario mode", commandHelpText(CommandMode), spec.Args, args)
	if err != nil {
		return ModeRequest{}, err
	}
	request := ModeRequest{
		MoveOver: parsed.HasFlag("--move-over"), DryRun: parsed.HasFlag("--dry-run"), Undo: parsed.HasFlag("--undo"),
		JSON: globalsJSON || parsed.HasFlag("--json"),
	}
	request.Plan = parsed.FlagValue("--plan")
	request.KeepOn = parsed.FlagValue("--keep-on")
	if parsed.HasFlag("--keep-on") && (request.KeepOn == "" || !request.MoveOver || request.Undo || len(parsed.FlagValues("--keep-on")) != 1) {
		return ModeRequest{}, errors.New("scenario mode: use --keep-on once with the names to keep on and --move-over --dry-run or --plan")
	}
	ways := 0
	for _, chosen := range []bool{request.DryRun, request.Undo, request.Plan != ""} {
		if chosen {
			ways++
		}
	}
	switch {
	case ways > 0 && !request.MoveOver:
		return ModeRequest{}, errors.New("scenario mode: --dry-run, --plan and --undo belong to --move-over")
	case request.MoveOver && ways != 1:
		return ModeRequest{}, errors.New("scenario mode: look first with --move-over --dry-run. It prints the line that does it")
	case request.MoveOver && len(parsed.Positionals) > 0:
		return ModeRequest{}, errors.New("scenario mode: --move-over is for every app, so it takes no name")
	}
	if len(parsed.Positionals) > 0 {
		request.App = parsed.Positionals[0]
	}
	if len(parsed.Positionals) > 1 {
		if request.Mode, err = operatorstate.ParseMode(parsed.Positionals[1]); err != nil {
			return ModeRequest{}, err
		}
	}
	return request, nil
}

// WakeRequest asks to open one app.
type WakeRequest struct {
	App  string
	JSON bool
}

func ParseWakeRequest(globalsJSON bool, args []string) (WakeRequest, error) {
	spec := commandSpec(CommandWake)
	parsed, err := commandtree.ParseArgs("scenario wake", commandHelpText(CommandWake), spec.Args, args)
	if err != nil {
		return WakeRequest{}, err
	}
	return WakeRequest{App: parsed.Positionals[0], JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}

// RenderModes prints one line for each app that has a mode, or for all given
// ones when there is only one.
func RenderModes(w io.Writer, apps []controlplane.App) error {
	for _, app := range apps {
		if app.Mode == "" && len(apps) > 1 {
			continue
		}
		mode := string(app.Mode)
		switch {
		case app.Locked:
			mode += " (Vrooli needs it)"
		case mode == "":
			mode = "not set up"
		}
		if _, err := fmt.Fprintf(w, "%-34s %-28s %s\n", app.ID, mode, app.State); err != nil {
			return err
		}
	}
	return nil
}

// RenderMove prints the changes and what to do next.
func RenderMove(w io.Writer, move controlplane.Move) error {
	if move.Current {
		_, err := fmt.Fprintln(w, "No older app settings to move.")
		return err
	}
	if err := RenderMoveChanges(w, move); err != nil {
		return err
	}
	if len(move.Review) > 0 && move.MovedAt == "" {
		if _, err := fmt.Fprintln(w, "To review a different selection, add --keep-on with comma-separated names or all to the dry run."); err != nil {
			return err
		}
	}
	next := "Nothing was changed. To do exactly this: vrooli scenario mode --move-over --plan " + move.Plan
	if len(move.KeepOn) > 0 {
		next += " --keep-on " + strings.Join(move.KeepOn, ",")
	}
	if move.MovedAt != "" {
		next = "Done at " + move.MovedAt + ". To take it back: vrooli scenario mode --move-over --undo"
	}
	_, err := fmt.Fprintln(w, next)
	return err
}

// RenderMoveChanges says which app gets which mode, and why.
func RenderMoveChanges(w io.Writer, move controlplane.Move) error {
	for _, change := range move.Changes {
		if _, err := fmt.Fprintf(w, "%-34s %-12s because %s\n", change.App, change.Mode, change.Why); err != nil {
			return err
		}
	}
	counts := map[operatorstate.Mode]int{}
	for _, c := range move.Changes {
		counts[c.Mode]++
	}
	summary := fmt.Sprintf("%d apps get a mode.", len(move.Changes))
	if len(move.Changes) == 1 {
		summary = "1 app gets a mode."
	}
	if _, err := fmt.Fprintf(w, "%s %d always on, %d when needed, %d put away.\n", summary, counts[operatorstate.ModeAlwaysOn], counts[operatorstate.ModeWhenNeeded], counts[operatorstate.ModePutAway]); err != nil {
		return err
	}
	if len(move.Locked) > 0 {
		if _, err := fmt.Fprintf(w, "Required by Vrooli and always on — %s.\n", strings.Join(move.Locked, ", ")); err != nil {
			return err
		}
	}
	if len(move.Unset) > 0 {
		if _, err := fmt.Fprintf(w, "Left unconfigured — %s.\n", strings.Join(move.Unset, ", ")); err != nil {
			return err
		}
	}
	var sleeping []string
	for _, app := range move.Review {
		if !slices.Contains(move.KeepOn, app) {
			sleeping = append(sleeping, app)
		}
	}
	if len(sleeping) > 0 {
		note := fmt.Sprintf("%d open apps have no saved restart preference. They will stay open now and may sleep when idle. Their own timers and listeners pause while they sleep.", len(sleeping))
		if len(sleeping) == 1 {
			note = "1 open app has no saved restart preference. It will stay open now and may sleep when idle. Its own timers and listeners pause while it sleeps."
		}
		if _, err := fmt.Fprintf(w, "\n%s\n  %s\n", note, strings.Join(sleeping, ", ")); err != nil {
			return err
		}
	}
	if len(move.KeepOn) > 0 {
		_, err := fmt.Fprintf(w, "You chose to keep these apps on — %s.\n", strings.Join(move.KeepOn, ", "))
		return err
	}
	return nil
}

// RenderUndone says what came back, and what the older settings cannot hold.
func RenderUndone(w io.Writer, undone operatorstate.UndoneMove) error {
	if _, err := fmt.Fprintf(w, "The older settings for how apps run are back. All other settings stayed. The settings from before this are kept in %s\n", undone.Aside); err != nil {
		return err
	}
	for _, change := range undone.Lost {
		if _, err := fmt.Fprintf(w, "%-34s %-12s is gone: %s\n", change.App, change.Mode, change.Why); err != nil {
			return err
		}
	}
	return nil
}

func RenderWoken(w io.Writer, woken controlplane.Woken) error {
	where := woken.URL
	if where == "" {
		where = "it has no screen to open"
	}
	_, err := fmt.Fprintf(w, "%s is %s: %s\n", woken.App, woken.State, where)
	return err
}
