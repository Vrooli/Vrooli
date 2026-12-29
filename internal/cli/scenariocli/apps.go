package scenariocli

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
)

const appsGroup = "Added Apps"

// AppChangeCommands are the commands that change added apps.
var AppChangeCommands = map[CommandID]appinstall.Action{
	CommandAdd: appinstall.ActionAdd, CommandUpdate: appinstall.ActionUpdate,
	CommandGoBack: appinstall.ActionGoBack, CommandRemove: appinstall.ActionRemove,
}

var appSummaries = map[CommandID]string{
	CommandAdd:              "Add an app that vrooli.com offers; shows the plan until you say --yes",
	CommandUpdate:           "Update an app to the release on offer; the old one stays until the new one answers",
	CommandGoBack:           "Go back to the release an added app had before its update",
	CommandRemove:           "Remove an added app; what was made with it stays unless --delete-data",
	CommandOffers:           "Show added apps, apps on offer and what can be updated",
	CommandPackage:          "Make an app package from an app in this repository, ready to be signed",
	CommandSourceInspect:    "Verify a local package or HTTPS link and show its identity, cost and compatibility",
	CommandSourceProvenance: "Show where the installed release of a package app came from",
}

var tryAgainOption = commandtree.OptionArg{Name: "--try-again", Description: "Use a release that was tried here before and did not work"}

var sourceOption = commandtree.OptionArg{Name: "--source", ValueName: "path-or-url", Description: "A local signed package or HTTPS link, verified with this installation's release key"}

var withoutCopyOption = commandtree.OptionArg{Name: "--without-copy", Description: "Go on although there is no room to copy what was made with it first"}

func appSpecs() []commandtree.Spec[CommandID] {
	var specs []commandtree.Spec[CommandID]
	for _, id := range []CommandID{CommandOffers, CommandAdd, CommandUpdate, CommandGoBack, CommandRemove, CommandPackage} {
		spec := commandtree.Spec[CommandID]{Name: string(id), Handler: id, Summary: appSummaries[id], Suggestable: true, Group: appsGroup,
			RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args:       commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}}}
		if id != CommandOffers {
			spec.Args.Positionals = []commandtree.PositionalArg{{Name: "app id", Required: true}}
		}
		switch id {
		case CommandOffers:
			spec.Args.Options = append(spec.Args.Options, commandtree.OptionArg{Name: "--refresh", Description: "Ask the site first; the last good list stays when that fails"})
		case CommandPackage:
			spec.Args.Options = append(spec.Args.Options,
				commandtree.OptionArg{Name: "--stage", ValueName: "folder", Description: "New or empty folder for the package and its unsigned entry (required)"},
				commandtree.OptionArg{Name: "--os", ValueName: "system", Description: "Target OS (linux, windows or darwin), with --arch"},
				commandtree.OptionArg{Name: "--arch", ValueName: "processor", Description: "Target CPU (amd64 or arm64), with --os"},
				commandtree.OptionArg{Name: "--desktop", Description: "Package one self-contained API and static screens for the private desktop runtime"},
				commandtree.OptionArg{Name: "--stage-only", Description: "Leave the unsigned package for an isolated startup check on its target. Cannot authorize publication"},
				commandtree.OptionArg{Name: "--publisher", ValueName: "name", Description: "Who publishes it (default Vrooli)"},
				commandtree.OptionArg{Name: "--license", ValueName: "name", Description: "Its license (default: what the app's own file says)"})
		default:
			spec.Args.Options = append(spec.Args.Options,
				commandtree.OptionArg{Name: "--yes", Description: "Do it now"},
				commandtree.OptionArg{Name: "--plan", ValueName: "digest", Description: "Do exactly the plan with this digest, or nothing"})
		}
		switch id {
		case CommandAdd:
			spec.Args.Options = append(spec.Args.Options, withoutCopyOption, sourceOption)
		case CommandUpdate:
			spec.Args.Options = append(spec.Args.Options, withoutCopyOption, tryAgainOption, sourceOption,
				commandtree.OptionArg{Name: "--set-mine-aside", Description: "Update an app that was changed here too, and keep the changed copy beside the new one"})
		case CommandGoBack:
			spec.Args.Options = append(spec.Args.Options, withoutCopyOption,
				commandtree.OptionArg{Name: "--copy", ValueName: "release", Description: "Go back to this changed copy instead of the previous release"},
				commandtree.OptionArg{Name: "--data", ValueName: "copy", Description: "Use this older copy of what was made with it, and keep what is there now as a copy"})
		case CommandRemove:
			spec.Args.Options = append(spec.Args.Options,
				commandtree.OptionArg{Name: "--delete-data", Description: "Also delete everything that was made with it"},
				commandtree.OptionArg{Name: "--copy", ValueName: "release", Description: "Delete only this changed copy; the app stays"},
				commandtree.OptionArg{Name: "--data", ValueName: "copy", Description: "Use this older copy of what was made with it for the app that came with Vrooli"},
				commandtree.OptionArg{Name: "--delete-copy", ValueName: "copy", Description: "Delete only this kept copy of what was made with it; the app stays"})
		}
		specs = append(specs, spec)
	}
	return append(specs,
		commandtree.Spec[CommandID]{Name: string(CommandSourceInspect), Handler: CommandSourceInspect, Summary: appSummaries[CommandSourceInspect], Suggestable: true, Group: appsGroup,
			RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "app id", Required: false}},
				Options:     []commandtree.OptionArg{commandtree.JSONOption(), sourceOption},
			}},
		commandtree.Spec[CommandID]{Name: string(CommandSourceProvenance), Handler: CommandSourceProvenance, Summary: appSummaries[CommandSourceProvenance], Suggestable: true, Group: appsGroup,
			RootPolicy: commandtree.RootPolicy{RequiresRoot: true, CanRunWithoutRoot: HelpOnlyWithoutRoot},
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "app id", Required: true}},
				Options:     []commandtree.OptionArg{commandtree.JSONOption()},
			}})
}

// AppChangeRequest asks for one change to an added app.
type AppChangeRequest struct {
	Wish appinstall.Wish
	// Digest is the plan that was agreed to. Yes agrees to whatever the plan is.
	Digest string
	Yes    bool
	JSON   bool
}

func ParseAppChangeRequest(id CommandID, globalsJSON bool, args []string) (AppChangeRequest, error) {
	name := "scenario " + string(id)
	parsed, err := commandtree.ParseArgs(name, commandHelpText(id), commandSpec(id).Args, args)
	if err != nil {
		return AppChangeRequest{}, err
	}
	request := AppChangeRequest{Wish: appinstall.Wish{Action: AppChangeCommands[id], App: parsed.Positionals[0], DeleteData: parsed.HasFlag("--delete-data"),
		SetMineAside: parsed.HasFlag("--set-mine-aside"), Release: strings.TrimSpace(parsed.FlagValue("--copy")), DataCopy: strings.TrimSpace(parsed.FlagValue("--data")),
		WithoutCopy: parsed.HasFlag("--without-copy"), TryAgain: parsed.HasFlag("--try-again"), DeleteCopy: strings.TrimSpace(parsed.FlagValue("--delete-copy")),
		Source: strings.TrimSpace(parsed.FlagValue("--source"))},
		Digest: parsed.FlagValue("--plan"), Yes: parsed.HasFlag("--yes"), JSON: globalsJSON || parsed.HasFlag("--json")}
	if parsed.HasFlag("--source") && request.Wish.Source == "" {
		return AppChangeRequest{}, clipolicy.UsageErrorf(name, "--source needs a local package path or HTTPS link")
	}
	if request.Wish.Source != "" && id != CommandAdd && id != CommandUpdate {
		return AppChangeRequest{}, clipolicy.UsageErrorf(name, "--source applies only to add and update")
	}
	if parsed.HasFlag("--plan") && (request.Yes || strings.TrimSpace(request.Digest) == "") {
		return AppChangeRequest{}, clipolicy.UsageErrorf(name, "--plan needs the digest of a plan and does not go with --yes")
	}
	return request, nil
}

// SourceInspectRequest asks to verify one private package source.
type SourceInspectRequest struct {
	App, Location string
	JSON          bool
}

func ParseSourceInspectRequest(globalsJSON bool, args []string) (SourceInspectRequest, error) {
	parsed, err := commandtree.ParseArgs("scenario source-inspect", commandHelpText(CommandSourceInspect), commandSpec(CommandSourceInspect).Args, args)
	if err != nil {
		return SourceInspectRequest{}, err
	}
	request := SourceInspectRequest{App: "", Location: strings.TrimSpace(parsed.FlagValue("--source")), JSON: globalsJSON || parsed.HasFlag("--json")}
	if len(parsed.Positionals) > 0 {
		request.App = strings.TrimSpace(parsed.Positionals[0])
	}
	if request.Location == "" {
		return SourceInspectRequest{}, clipolicy.UsageErrorf("scenario source-inspect", "--source needs a local package path or HTTPS link")
	}
	return request, nil
}

// SourceProvenanceRequest asks where an installed package app came from.
type SourceProvenanceRequest struct {
	App  string
	JSON bool
}

func ParseSourceProvenanceRequest(globalsJSON bool, args []string) (SourceProvenanceRequest, error) {
	parsed, err := commandtree.ParseArgs("scenario source-provenance", commandHelpText(CommandSourceProvenance), commandSpec(CommandSourceProvenance).Args, args)
	if err != nil {
		return SourceProvenanceRequest{}, err
	}
	return SourceProvenanceRequest{App: strings.TrimSpace(parsed.Positionals[0]), JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}

// RenderSourceOffer shows a verified source without the private location.
func RenderSourceOffer(w io.Writer, offer appinstall.SourcePackage) error {
	_, err := fmt.Fprintf(w, "%s %s (%s) %q: compatible=%t proof=%t installed=%t can_update=%t\n", offer.AppID, offer.Version, offer.Publisher, offer.Fingerprint, offer.Compatible, offer.Proof, offer.Installed, offer.CanUpdate)
	return err
}

// RenderSourceProvenance shows an installed release's verified origin.
func RenderSourceProvenance(w io.Writer, provenance appinstall.Provenance) error {
	_, err := fmt.Fprintf(w, "%s %s %s: installed=%t kind=%s fingerprint=%q release=%s\n", provenance.App, provenance.Version, provenance.Publisher, provenance.Installed, provenance.Kind, provenance.Fingerprint, provenance.ReleaseID)
	return err
}

// OffersRequest asks for the list of apps.
type OffersRequest struct{ Refresh, JSON bool }

func ParseOffersRequest(globalsJSON bool, args []string) (OffersRequest, error) {
	parsed, err := commandtree.ParseArgs("scenario offers", commandHelpText(CommandOffers), commandSpec(CommandOffers).Args, args)
	if err != nil {
		return OffersRequest{}, err
	}
	return OffersRequest{Refresh: parsed.HasFlag("--refresh"), JSON: globalsJSON || parsed.HasFlag("--json")}, nil
}

// PackageRequest asks for an app package.
type PackageRequest struct {
	App, Stage, Publisher, License string
	OS, Arch                       string
	Desktop, StageOnly             bool
	JSON                           bool
}

func ParsePackageRequest(globalsJSON bool, args []string) (PackageRequest, error) {
	parsed, err := commandtree.ParseArgs("scenario package", commandHelpText(CommandPackage), commandSpec(CommandPackage).Args, args)
	if err != nil {
		return PackageRequest{}, err
	}
	request := PackageRequest{App: parsed.Positionals[0], Stage: strings.TrimSpace(parsed.FlagValue("--stage")), Publisher: strings.TrimSpace(parsed.FlagValue("--publisher")),
		OS: strings.TrimSpace(parsed.FlagValue("--os")), Arch: strings.TrimSpace(parsed.FlagValue("--arch")), Desktop: parsed.HasFlag("--desktop"), StageOnly: parsed.HasFlag("--stage-only"),
		License: strings.TrimSpace(parsed.FlagValue("--license")), JSON: globalsJSON || parsed.HasFlag("--json")}
	if request.Stage == "" {
		return PackageRequest{}, clipolicy.UsageErrorf("scenario package", "--stage is required")
	}
	if (request.OS == "") != (request.Arch == "") {
		return PackageRequest{}, clipolicy.UsageErrorf("scenario package", "--os and --arch must be provided together")
	}
	return request, nil
}

// RenderAppPlan says what would happen and how to agree to it.
func RenderAppPlan(w io.Writer, id CommandID, plan appinstall.Plan) error {
	if plan.Blocked != "" {
		text := plan.Blocked
		if plan.Allow != "" {
			text += fmt.Sprintf("\nTo allow it: add --%s", strings.ReplaceAll(string(plan.Allow), "_", "-"))
		}
		_, err := fmt.Fprintln(w, text)
		return err
	}
	for _, sentence := range plan.Sentences {
		if _, err := fmt.Fprintln(w, "- "+sentence); err != nil {
			return err
		}
	}
	if plan.Data != nil {
		for _, kept := range plan.Data.Copies {
			if kept.ID == plan.Wish.DataCopy {
				continue
			}
			if _, err := fmt.Fprintf(w, "  To use the copy from %s (%s): add --data %s\n", kept.KeptAt.Local().Format("2 January 2006, 15:04"), appinstall.Size(kept.Bytes), kept.ID); err != nil {
				return err
			}
		}
	}
	size := ""
	if plan.To != nil && plan.Wish.Action != appinstall.ActionGoBack {
		size = fmt.Sprintf("Download: %s. ", appinstall.Size(plan.To.DownloadBytes))
	}
	flags := plan.Wish.Flags()
	for i := range flags {
		if flags[i] == "--source" && i+1 < len(flags) {
			flags[i+1] = `"<same source>"`
		}
	}
	command := append([]string{"vrooli", "scenario", string(id), plan.Wish.App, "--plan", plan.Digest}, flags...)
	_, err := fmt.Fprintf(w, "\n%sNothing has been done yet. To do it: %s\n", size, strings.Join(command, " "))
	return err
}

var updateWords = map[appinstall.UpdateState]string{
	appinstall.UpdateNone: "", appinstall.UpdateCurrent: "newest", appinstall.UpdateAvailable: "update ready",
	appinstall.UpdateChangedHere: "changed here", appinstall.UpdateWithdrawn: "no longer offered", appinstall.UpdateOtherPublisher: "other publisher",
}

// RenderOffers lists what was added, what can be added and what can be updated.
func RenderOffers(w io.Writer, library appinstall.Library) error {
	site := "No list from the site yet."
	if !library.Site.ListedAt.IsZero() {
		site = "List of " + library.Site.ListedAt.Local().Format("2 January 2006 15:04") + "."
	}
	if library.Site.RefusedReason != "" {
		site += " " + library.Site.RefusedReason
	}
	if _, err := fmt.Fprintln(w, site); err != nil {
		return err
	}
	for _, app := range library.Apps {
		if app.Offered == nil && (app.Origin == "" || app.Origin == "bundled") {
			continue
		}
		origin := string(app.Origin)
		if origin == "" {
			origin = "on offer"
		}
		version := ""
		if app.Installed != nil {
			version = app.Installed.ID
		} else if app.Offered != nil {
			version = app.Offered.ID
		}
		update := updateWords[app.Update]
		if app.ChangedFileCount > 0 && app.Update != appinstall.UpdateChangedHere {
			update = strings.TrimPrefix(update+", changed here", ", ")
		}
		// Names and lines come from other people. Quoting keeps control
		// characters from reaching the terminal.
		if _, err := fmt.Fprintf(w, "%-32s %-9s %-24s %-18s %q\n", app.ID, origin, version, update, app.Tagline); err != nil {
			return err
		}
		for _, mine := range app.SetAside {
			if _, err := fmt.Fprintf(w, "%-32s your copy %s, %d files changed, kept since %s\n", "", mine.ID, mine.ChangedFileCount, mine.SetAsideAt.Local().Format("2 January 2006 15:04")); err != nil {
				return err
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(library.KeptData)) {
		for _, kept := range library.KeptData[id] {
			if _, err := fmt.Fprintf(w, "%-32s what you made until %s (%s) is kept in %q. To delete it: vrooli scenario remove %s --delete-copy %s\n", id, kept.KeptAt.Local().Format("2 January 2006 15:04"), appinstall.Size(kept.Bytes), kept.Folder, id, kept.ID); err != nil {
				return err
			}
		}
	}
	for id, reason := range library.Unreadable {
		if _, err := fmt.Fprintf(w, "%-32s cannot be read: %s\n", id, reason); err != nil {
			return err
		}
	}
	return nil
}
