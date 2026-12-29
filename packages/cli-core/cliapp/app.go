package cliapp

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
)

// Command represents a runnable CLI command.
//
// Two handler shapes are supported:
//   - Run: the existing func([]string) error path. Used by commands that do
//     their own arg parsing (typically with stdlib flag.NewFlagSet).
//   - RunCtx + Args: the declarative path. The Args ArgSchema feeds both the
//     parser and helpgen; the resulting RunContext is passed to RunCtx.
//
// When both are set, RunCtx wins. When neither is set, the dispatcher returns
// an error. New scenarios should prefer RunCtx + Args.
type Command struct {
	Name            string
	Aliases         []string
	Description     string
	Usage           string
	HelpText        string
	LongDescription string
	NeedsAPI        bool
	// PassHelpToRun lets a legacy Run command handle help embedded in its own
	// nested command grammar. Without this, cli-core treats any --help argument
	// as help for the outer Command before the nested router can identify it.
	PassHelpToRun bool
	// NeedsAPIOverride lets a command in an API-backed subgroup explicitly
	// remain runnable without its scenario API. Prompt-time hooks use this for
	// their fail-closed no-op path when the owning scenario is stopped.
	NeedsAPIOverride *bool
	// SkipHealthProbe lets a command whose endpoint handles its own readiness
	// use that request directly. API base and credential checks still apply,
	// and --auto-start still probes and recovers the scenario before dispatch.
	SkipHealthProbe bool
	// LatencyBound marks a command that runs under a hard time limit (coding
	// agent hooks, status lines). Such a command never waits for a stale-CLI
	// rebuild: it runs the installed binary at once and a detached, deduplicated
	// background refresh updates the binary for later calls. Declare it on every
	// hook entry point; the cost of forgetting is a hook timeout after any
	// shared-package change.
	LatencyBound bool
	// RefreshBeforeRun opts a local command into the same freshness gate as API commands.
	RefreshBeforeRun bool
	Args             ArgSchema
	Run              func(args []string) error
	RunCtx           func(ctx RunContext) error
	// Architecture declares the command's renderer-separated primitive class
	// (or an explicit exception class for legitimate special cases). It is
	// optional and additive: a zero value means "unclassified/legacy" and
	// carries no behavioral effect. It is the machine-recognizable evidence
	// cli-health classifies command architecture maturity from, mirrored at
	// runtime from the manifest's architecture block (see LoadFromManifest).
	Architecture CommandArchitecture
	// DryRun declares how this command honors the global --dry-run signal.
	// The zero value is deliberately unsupported: commands must opt in only
	// after their no-write behavior is covered by a conformance test.
	DryRun DryRunPolicy
	// DryRunAlternative names a command-local preview when global --dry-run is
	// unsupported (for example, "plans reconcile --dry-run").
	DryRunAlternative string
	// primitiveEvidence is the cli-core primitive class that ACTUALLY built the
	// handler, stamped by construction by the primitive builders (see
	// PrimitiveHandler / LoadFromManifestPrimitives / WithPrimitive). An empty
	// value means no machine-verifiable evidence — a legacy or hand-rolled
	// handler. Unlike Architecture (which a manifest can declare freely),
	// primitiveEvidence is UNEXPORTED: only a cli-core builder in this package can
	// set it, so scenario code cannot forge verified maturity through a struct
	// literal or field assignment (plan decision D3). CLI Health treats a
	// declaration that matches the observed evidence as verified rather than
	// self-certified. Read it via PrimitiveEvidence(); see ClassifyPrimitiveEvidence.
	primitiveEvidence PrimitiveClass
	// unavailable is the manifest binding key a declared command has no handler
	// for; the command then fails with UnavailableCommandError when used. Set
	// only by the manifest loader.
	unavailable string
}

// UsageError marks an invalid command invocation without confusing it with a
// runtime failure. Embedding CLIs can translate it into their native error
// envelope and preserve a command-specific help target.
//
// Detail carries the exact usage line (and, for an unknown option, the
// accepted options) so the caller can retry once without a help lookup.
type UsageError struct {
	cause      error
	helpTarget string
	detail     string
}

func NewUsageError(cause error, helpTarget string) *UsageError {
	return &UsageError{cause: cause, helpTarget: strings.TrimSpace(helpTarget)}
}

// newCommandUsageError is NewUsageError plus the command's usage detail.
func newCommandUsageError(cause error, helpTarget, prefix string, cmd Command) *UsageError {
	err := NewUsageError(cause, helpTarget)
	lines := []string{"Usage: " + commandUsageLine(prefix, cmd)}
	if cause != nil && strings.HasPrefix(cause.Error(), "unknown option") {
		if options := optionSummary(cmd.Args); options != "" {
			lines = append(lines, "Options: "+options)
		}
	}
	err.detail = strings.Join(lines, "\n")
	return err
}

func (e *UsageError) Error() string {
	if e == nil || e.cause == nil {
		return "invalid command usage"
	}
	if e.detail == "" {
		return e.cause.Error()
	}
	return e.cause.Error() + "\n" + e.detail
}

// Detail returns the usage guidance appended to Error, without the cause.
func (e *UsageError) Detail() string {
	if e == nil {
		return ""
	}
	return e.detail
}

// optionSummary lists a schema's flags on one line for usage errors.
func optionSummary(schema ArgSchema) string {
	parts := make([]string, 0, len(schema.Flags)+1)
	for _, f := range schema.Flags {
		if f.Bool {
			parts = append(parts, "--"+f.Name)
		} else {
			parts = append(parts, "--"+f.Name+" <value>")
		}
	}
	parts = append(parts, "--json")
	return strings.Join(parts, ", ")
}

func (e *UsageError) Unwrap() error { return e.cause }

func (e *UsageError) HelpTarget() string {
	if e == nil {
		return ""
	}
	return e.helpTarget
}

// DryRunPolicy describes the signal a command actually honors. Only
// DryRunHeader supports cli-core's global --dry-run flag; request-field and
// command-local policies are recorded so preflight can point at the right
// alternative without pretending the global header is universally safe.
type DryRunPolicy string

const (
	DryRunUnsupported  DryRunPolicy = ""
	DryRunHeader       DryRunPolicy = "header"
	DryRunRequestField DryRunPolicy = "request_field"
	DryRunCommandLocal DryRunPolicy = "command_local"
)

func (c Command) globalDryRunError() error {
	if c.DryRun == DryRunHeader {
		return nil
	}
	command := strings.TrimSpace(c.Name)
	message := fmt.Sprintf("command %q does not support global --dry-run", command)
	if alternative := strings.TrimSpace(c.DryRunAlternative); alternative != "" {
		message += "; use '" + alternative + "' instead"
	}
	return errors.New(message)
}

// PrimitiveEvidence returns the cli-core primitive class the command's handler
// was built from (empty when the handler carries no evidence). Read-only: the
// evidence can only be stamped by a cli-core primitive builder via WithPrimitive,
// WithLegacyPrimitive, or LoadFromManifestPrimitives.
func (c Command) PrimitiveEvidence() PrimitiveClass { return c.primitiveEvidence }

// Unavailable returns the manifest binding key the command is declared with but
// has no handler for, or "" for a command that can run.
func (c Command) Unavailable() string { return c.unavailable }

// WithPrimitive wires a PrimitiveHandler onto the command: it sets RunCtx to the
// handler closure and records the primitive class as observed implementation
// evidence. Use it for non-manifest RunCtx commands so the evidence travels with
// the command rather than being restated by scenario code.
func (c Command) WithPrimitive(ph PrimitiveHandler) Command {
	c.RunCtx = ph.Run
	c.primitiveEvidence = ph.primitive
	return c
}

// CommandGroup bundles related commands for help output.
type CommandGroup struct {
	Title    string
	Commands []Command
}

// SubcommandGroup provides hierarchical command support (e.g., "pipeline run", "pipeline status").
// Each group automatically gets a "help" subcommand.
type SubcommandGroup struct {
	// Groups are nested command namespaces. Dispatch preserves the invocation's global flags.
	Groups []SubcommandGroup
	// Name is the group command (e.g., "pipeline", "telemetry")
	Name string
	// Aliases are owner-declared alternative group names ("lease" for a
	// "session" group whose commands manage leases). Singular/plural forms
	// resolve without an alias.
	Aliases []string
	// Description shown in main help
	Description string
	// Subcommands within this group (e.g., "run", "status")
	Subcommands []Command
	// OrphanBindings lists handler keys registered for the group that no
	// manifest command binds, sorted. Such a handler can never run; it is
	// reported at test time (cliapptest.RequireAllHandlers) and in the
	// primitive evidence.
	OrphanBindings []string
	// NeedsAPI applies to all subcommands unless overridden
	NeedsAPI bool
	// DefaultSubcommand, when non-empty, names the subcommand to invoke when
	// args[0] is not a known subcommand and not a help token. Lets a group
	// accept `<group> <free-form args>` as shorthand for
	// `<group> <default> <free-form args>` — useful when one subcommand is so
	// dominant that requiring it harms ergonomics (e.g. search).
	DefaultSubcommand string
}

// AppOptions configure a CLI application with common behaviors.
type AppOptions struct {
	Name             string
	Version          string
	Description      string
	Commands         []CommandGroup
	SubcommandGroups []SubcommandGroup
	StartHere        []Command
	APIOverride      *string
	ColorEnabled     bool
	OnColor          func(enabled bool)
	StaleChecker     *cliutil.StaleChecker
	Preflight        func(cmd Command, global GlobalOptions) error
	// UnknownCommandHint, when set, returns extra recovery text for known bad
	// command shapes. It is advisory only; the dispatcher still returns an
	// unknown-command error and never executes a replacement command.
	UnknownCommandHint func(args []string) string
	// RoutesNode says this app carries a global --node to that computer itself,
	// for every command it has. Without it --node is refused before any command
	// runs, so this computer never answers in another one's name.
	RoutesNode bool
}

// GlobalOptions holds parsed global flags that all scenario CLIs share.
type GlobalOptions struct {
	APIBaseOverride string
	ColorEnabled    bool
	AutoStart       bool
	DryRun          bool
	// Instance selects which variant of the CLI's own scenario its API calls
	// target (e.g. "shadow"). Empty means "use the default routing" (ambient
	// VROOLI_SHADOW_SCENARIOS, else live). An explicit "live" forces live even
	// when the scenario is ambiently shadowed.
	Instance string
	// Node names another computer. It is only ever set for an app that declares
	// AppOptions.RoutesNode; every other app refuses the option. Empty always
	// means this computer, and no environment variable can set it.
	Node string
}

// DefaultColorEnabled derives the default color setting from NO_COLOR.
func DefaultColorEnabled() bool {
	return os.Getenv("NO_COLOR") == ""
}

// App coordinates command dispatch, global flags, help/version, and stale checks.
type App struct {
	opts                  AppOptions
	global                GlobalOptions
	commands              []Command
	commandLookup         map[string]Command
	subcommandGroupLookup map[string]*SubcommandGroup
	scenario              *ScenarioApp
	stdout                io.Writer
	stderr                io.Writer
}

// AttachScenario records the ScenarioApp so RunCtx-style handlers can call
// RunContext.Core() to reach the API client. Called by ScenarioApp.SetCommandsWithSubgroups.
func (a *App) AttachScenario(s *ScenarioApp) {
	a.scenario = s
}

// NewApp builds an App with meta commands (help/version) included automatically.
func NewApp(opts AppOptions) *App {
	app := &App{
		opts: opts,
		global: GlobalOptions{
			ColorEnabled: opts.ColorEnabled,
		},
	}
	app.buildCommands()
	app.applyColor()
	return app
}

// Run parses global flags, routes to a command, and triggers stale checks when needed.
func (a *App) Run(args []string) error {
	return a.RunWithWriters(args, os.Stdout, os.Stderr)
}

// RunWithWriters is Run with explicit output streams. It lets an embedding
// CLI preserve its own output contract while reusing cli-core dispatch. The
// App is process-local and must not be run concurrently with another call.
func (a *App) RunWithWriters(args []string, stdout, stderr io.Writer) error {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	previousStdout, previousStderr := a.stdout, a.stderr
	a.stdout, a.stderr = stdout, stderr
	defer func() {
		a.stdout, a.stderr = previousStdout, previousStderr
	}()
	return a.run(args)
}

func (a *App) run(args []string) error {
	if len(args) == 0 {
		a.PrintHelp()
		return nil
	}

	remaining, err := ParseGlobalFlags(hoistTrailingAPIBase(args), &a.global, a.opts.APIOverride)
	if err != nil {
		return err
	}
	if err := a.refuseUnroutedNode(); err != nil {
		return err
	}
	a.applyColor()
	// Scope the --instance selection to this CLI's own scenario so its API-base
	// port detector (Case A) routes to the chosen variant, without affecting how
	// it resolves unrelated targets.
	cliutil.SetInstanceOverride(a.opts.Name, a.global.Instance)

	if len(remaining) == 0 {
		a.PrintHelp()
		return nil
	}

	// Check for subcommand group first
	if group, ok := a.subcommandGroupLookup[remaining[0]]; ok {
		return a.runSubcommand(group, remaining[1:], args)
	}

	cmd, ok := a.commandLookup[remaining[0]]
	if !ok {
		if formCmd, formGroup, found := a.resolveTopLevelForm(remaining[0]); found {
			if formGroup != nil {
				return a.runSubcommand(formGroup, remaining[1:], args)
			}
			cmd, ok = formCmd, true
		}
	}
	if !ok {
		// The installed binary may predate a command that now exists in source.
		// Check freshness before reporting capability absence so an unknown
		// command gets the same self-healing path as a known API command. This
		// only adds freshness work to the error path; known non-API commands keep
		// their existing fast path.
		if restarted, staleErr := a.checkStaleAndMaybeRebuild(args, false); staleErr != nil {
			return staleErr
		} else if restarted {
			return nil
		}
		fragment, detail := a.suggestTopLevel(remaining[0]).render()
		hint := a.unknownCommandHint(remaining)
		if hint == "" {
			hint = fmt.Sprintf("\n\nRun '%s --help' to see available commands.", a.opts.Name)
		}
		return fmt.Errorf("Unknown command: %s%s%s%s", remaining[0], fragment, detail, hint)
	}
	nestedHelpDispatch := wantsHelp(remaining[1:]) && cmd.PassHelpToRun && cmd.Run != nil
	if wantsHelp(remaining[1:]) && !nestedHelpDispatch {
		a.printCommandHelp(a.opts.Name, cmd)
		return nil
	}

	if (cmd.NeedsAPI || cmd.RefreshBeforeRun || cmd.LatencyBound || cliutil.RefreshPending()) && !nestedHelpDispatch {
		if restarted, staleErr := a.checkStaleAndMaybeRebuild(args, cmd.LatencyBound); staleErr != nil {
			return staleErr
		} else if restarted {
			return nil
		}
	}

	if a.opts.Preflight != nil && !nestedHelpDispatch {
		if err := a.opts.Preflight(cmd, a.global); err != nil {
			return err
		}
	}

	return a.dispatchCommand(a.opts.Name, cmd, remaining[1:])
}

// refuseUnroutedNode stops a command meant for another computer. It runs before
// help, lookup and Preflight, because default subcommands reach their handler
// without either.
func (a *App) refuseUnroutedNode() error {
	node := a.global.Node
	if node == "" || a.opts.RoutesNode {
		return nil
	}
	// The App may run another command in this process; the refused name must not
	// stick to it.
	a.global.Node = ""
	refusal := fmt.Sprintf("%s only answers for this computer, so %q was not asked. ", a.opts.Name, node)
	if a.scenario != nil {
		refusal += fmt.Sprintf("'vrooli scenario status %[1]s/%[2]s' checks it over there; start, stop, restart and wait work the same way. ", node, a.opts.Name)
	}
	return errors.New(refusal + "For anything else, run this command on that computer")
}

// runSubcommand handles dispatch within a subcommand group.
func (a *App) runSubcommand(group *SubcommandGroup, args []string, originalArgs []string) error {
	if len(args) == 0 || isHelpToken(args[0]) {
		a.printSubcommandHelp(group)
		return nil
	}

	for _, child := range group.Groups {
		if args[0] == child.Name || slices.Contains(child.Aliases, args[0]) {
			child.Name = group.Name + " " + child.Name
			child.NeedsAPI = child.NeedsAPI || group.NeedsAPI
			return a.runSubcommand(&child, args[1:], originalArgs)
		}
	}
	// Find the subcommand: exact name or alias, then a singular/plural form.
	cmd := findSubcommand(group, args[0])

	if cmd == nil && group.DefaultSubcommand != "" {
		for i := range group.Subcommands {
			if group.Subcommands[i].Name == group.DefaultSubcommand {
				cmd = &group.Subcommands[i]
				break
			}
		}
		if cmd == nil {
			return fmt.Errorf("subcommand group %q declares DefaultSubcommand %q but no such subcommand exists", group.Name, group.DefaultSubcommand)
		}
		if restarted, staleErr := a.checkStaleAndMaybeRebuild(originalArgs, cmd.LatencyBound); staleErr != nil {
			return staleErr
		} else if restarted {
			return nil
		}
		return a.dispatchCommand(strings.TrimSpace(a.opts.Name+" "+group.Name), *cmd, args)
	}
	if cmd == nil {
		// A stale binary can know the group but not a newly added leaf. Rebuild
		// before returning a false-negative capability result.
		if restarted, staleErr := a.checkStaleAndMaybeRebuild(originalArgs, false); staleErr != nil {
			return staleErr
		} else if restarted {
			return nil
		}
		path := append([]string{group.Name}, args...)
		fragment, detail := a.suggestSubcommand(group, args[0]).render()
		return fmt.Errorf("Unknown subcommand: %s %s%s%s%s\nRun '%s %s help' for available subcommands",
			group.Name, args[0], fragment, detail, a.unknownCommandHint(path), a.opts.Name, group.Name)
	}
	if wantsHelp(args[1:]) {
		a.printCommandHelp(strings.TrimSpace(a.opts.Name+" "+group.Name), *cmd)
		return nil
	}

	needsAPI := cmd.NeedsAPI || group.NeedsAPI
	if cmd.NeedsAPIOverride != nil {
		needsAPI = *cmd.NeedsAPIOverride
	}
	if restarted, staleErr := a.checkStaleAndMaybeRebuild(originalArgs, cmd.LatencyBound); staleErr != nil {
		return staleErr
	} else if restarted {
		return nil
	}

	if a.opts.Preflight != nil {
		preflightCmd := *cmd
		preflightCmd.Name = strings.TrimSpace(group.Name + " " + cmd.Name)
		preflightCmd.NeedsAPI = needsAPI
		if err := a.opts.Preflight(preflightCmd, a.global); err != nil {
			return err
		}
	}

	return a.dispatchCommand(strings.TrimSpace(a.opts.Name+" "+group.Name), *cmd, args[1:])
}

// checkStaleAndMaybeRebuild refreshes a stale CLI before dispatch. A
// latency-bound command never waits for the rebuild: it runs the current binary
// and the refresh happens in the background (StaleChecker.CheckLatencyBound).
func (a *App) checkStaleAndMaybeRebuild(args []string, latencyBound bool) (bool, error) {
	if a.opts.StaleChecker == nil {
		return false, nil
	}
	a.opts.StaleChecker.ReexecArgs = append([]string(nil), args...)
	return a.opts.StaleChecker.CheckCommand(latencyBound)
}

// dispatchCommand routes a Command's execution through either the declarative
// RunCtx path (when Args/RunCtx are set) or the legacy Run path. ErrHelpRequested
// from the parser is caught here and converted to a help print with nil error.
func (a *App) dispatchCommand(prefix string, cmd Command, cmdArgs []string) error {
	if cmd.RunCtx != nil {
		ctx, err := parseArgs(cmd.Args, cmdArgs, a.scenario, a.stdoutWriter(), a.stderrWriter())
		if err != nil {
			if errors.Is(err, ErrHelpRequested) {
				a.printCommandHelp(prefix, cmd)
				return nil
			}
			helpTarget := strings.TrimSpace(prefix + " " + cmd.Name)
			helpTarget = strings.TrimPrefix(helpTarget, "vrooli ")
			return newCommandUsageError(err, helpTarget, prefix, cmd)
		}
		return renderCommandError(prefix, cmd.RunCtx(ctx))
	}
	if cmd.Run != nil {
		return renderCommandError(prefix, cmd.Run(cmdArgs))
	}
	return fmt.Errorf("command %q has no Run or RunCtx handler", cmd.Name)
}

// renderCommandError keeps the transport error available to callers while
// making the API's canonical message visible to a human CLI invocation. The
// API client deliberately returns a typed error so machine callers can inspect
// status and raw response; the command boundary is the right place to turn
// that envelope into actionable text.
func renderCommandError(prefix string, err error) error {
	if err == nil {
		return nil
	}
	var apiErr *cliutil.APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	if envelope, ok := DecodeEnvelope(apiErr.RawResponse); ok {
		return fmt.Errorf("%s: %s: %s", strings.TrimSpace(prefix), envelope.Code, envelope.Message)
	}
	return err
}

// printSubcommandHelp prints help for a subcommand group.
func (a *App) printSubcommandHelp(group *SubcommandGroup) {
	w := a.stdoutWriter()
	fmt.Fprintf(w, "%s %s - %s\n\n", a.opts.Name, group.Name, group.Description)
	fmt.Fprintf(w, "Usage:\n  %s %s <subcommand> [options]\n\n", a.opts.Name, group.Name)
	if len(group.Groups) > 0 {
		fmt.Fprintln(w, "Command groups:")
		for _, child := range group.Groups {
			fmt.Fprintf(w, "  %-20s %s\n", child.Name, child.Description)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, "Subcommands:")
	for _, cmd := range group.Subcommands {
		fmt.Fprintf(w, "  %-20s %s\n", strings.Join(commandNames(cmd), ", "), cmd.Description)
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Run '%s %s <subcommand> --help' for subcommand-specific options.\n", a.opts.Name, group.Name)
}

func (a *App) printCommandHelp(prefix string, cmd Command) {
	if cmd.RunCtx != nil {
		_ = renderHelp(prefix, cmd, a.stdoutWriter())
		return
	}

	w := a.stdoutWriter()
	fullName := strings.TrimSpace(prefix + " " + cmd.Name)
	title := strings.TrimSpace(fullName)
	if cmd.Description != "" {
		fmt.Fprintf(w, "%s - %s\n\n", title, cmd.Description)
	} else {
		fmt.Fprintf(w, "%s\n\n", title)
	}

	usage := strings.TrimSpace(cmd.Usage)
	if usage == "" {
		usage = fullName
	}
	fmt.Fprintf(w, "Usage:\n  %s\n", usage)

	if len(cmd.Aliases) > 0 {
		fmt.Fprintf(w, "\nAliases:\n  %s\n", strings.Join(cmd.Aliases, ", "))
	}

	if helpText := strings.TrimSpace(cmd.HelpText); helpText != "" {
		fmt.Fprintf(w, "\n%s\n", helpText)
	}
	if cmd.DryRun == DryRunHeader {
		fmt.Fprintln(w, "\nGlobal --dry-run: supported (canonical X-Dry-Run header).")
	} else if alternative := strings.TrimSpace(cmd.DryRunAlternative); alternative != "" {
		fmt.Fprintf(w, "\nGlobal --dry-run: unsupported; preview with '%s'.\n", alternative)
	} else {
		fmt.Fprintln(w, "\nGlobal --dry-run: unsupported.")
	}
}

// SetStaleChecker overrides the stale checker (useful in tests).
func (a *App) SetStaleChecker(checker *cliutil.StaleChecker) {
	a.opts.StaleChecker = checker
}

// PrintHelp renders grouped command help plus global options.
func (a *App) PrintHelp() {
	w := a.stdoutWriter()
	fmt.Fprintf(w, "%s CLI\n\n", a.opts.Name)
	fmt.Fprintf(w, "Usage:\n  %s [global options] <command> [options]\n\n", a.opts.Name)

	fmt.Fprint(w, "Global Options (must be placed BEFORE the command):\n")
	fmt.Fprintln(w, "  --api-base <url>   Override API base URL (default: auto-detected)")
	fmt.Fprintln(w, "  --instance <name>  Target a scenario variant (e.g. shadow); default: live")
	if a.opts.RoutesNode {
		fmt.Fprintln(w, "  --node <name>      Ask another connected computer; default: this one")
	}
	fmt.Fprintln(w, "  --auto-start       Auto-start the scenario if not running")
	fmt.Fprintln(w, "  --dry-run          Request dry-run only for commands that explicitly declare global support")
	fmt.Fprintln(w, "  --no-color         Disable ANSI color output (or set NO_COLOR)")
	fmt.Fprintln(w, "  --color            Force-enable ANSI color output")
	fmt.Fprintln(w)

	// Print subcommand groups first (these are the main features)
	if len(a.opts.SubcommandGroups) > 0 {
		fmt.Fprintln(w, "Command Groups (run '<group> help' for details):")
		for _, group := range a.opts.SubcommandGroups {
			fmt.Fprintf(w, "  %-20s %s\n", strings.Join(append([]string{group.Name}, group.Aliases...), ", "), group.Description)
		}
		fmt.Fprintln(w)
	}
	if len(a.opts.StartHere) > 0 {
		fmt.Fprintln(w, "Start here:")
		for _, cmd := range a.opts.StartHere {
			fmt.Fprintf(w, "  %-28s %s\n", cmd.Name, cmd.Description)
		}
		fmt.Fprintln(w)
	}

	fmt.Fprintln(w, "Commands:")
	for _, group := range a.commandGroups() {
		fmt.Fprintf(w, "  %s\n", group.Title)
		for _, cmd := range group.Commands {
			fmt.Fprintf(w, "    %-28s %s\n", cmd.Name, cmd.Description)
		}
		fmt.Fprintln(w)
	}
}

func (a *App) stdoutWriter() io.Writer {
	if a.stdout != nil {
		return a.stdout
	}
	return os.Stdout
}

func (a *App) stderrWriter() io.Writer {
	if a.stderr != nil {
		return a.stderr
	}
	return os.Stderr
}

func (a *App) commandGroups() []CommandGroup {
	return a.opts.Commands
}

func (a *App) buildCommands() {
	var groups []CommandGroup

	// Meta commands first so help/version are always present.
	meta := CommandGroup{
		Title: "Meta",
		Commands: []Command{
			{
				Name:        "help",
				Aliases:     []string{"--help", "-h"},
				Description: "Show this help message",
				Run: func(args []string) error {
					a.PrintHelp()
					return nil
				},
			},
		},
	}
	if strings.TrimSpace(a.opts.Version) != "" {
		meta.Commands = append(meta.Commands, Command{
			Name:        "version",
			Aliases:     []string{"--version", "-v"},
			Description: "Show CLI version",
			Run: func(args []string) error {
				fmt.Printf("%s CLI version %s\n", a.opts.Name, a.opts.Version)
				return nil
			},
		})
	}
	groups = append(groups, meta)
	groups = append(groups, a.opts.Commands...)
	a.opts.Commands = groups

	a.commandLookup = make(map[string]Command)
	for _, group := range groups {
		for _, cmd := range group.Commands {
			a.commands = append(a.commands, cmd)
			a.commandLookup[cmd.Name] = cmd
			for _, alias := range cmd.Aliases {
				a.commandLookup[alias] = cmd
			}
		}
	}

	// Build subcommand group lookup
	a.subcommandGroupLookup = make(map[string]*SubcommandGroup)
	for i := range a.opts.SubcommandGroups {
		group := &a.opts.SubcommandGroups[i]
		a.subcommandGroupLookup[group.Name] = group
	}
	for i := range a.opts.SubcommandGroups {
		group := &a.opts.SubcommandGroups[i]
		for _, alias := range group.Aliases {
			if _, taken := a.subcommandGroupLookup[alias]; !taken {
				a.subcommandGroupLookup[alias] = group
			}
		}
	}
}

func (a *App) applyColor() {
	if a.opts.OnColor != nil {
		a.opts.OnColor(a.global.ColorEnabled)
	}
}

// isGlobalFlagName reports whether name (without leading dashes) is a shared
// global flag. Global flags are parsed only before the subcommand; when one is
// misplaced after it, the subcommand parser uses this to emit a placement hint
// instead of a bare "unknown option".
func isGlobalFlagName(name string) bool {
	switch name {
	case "api-base", "instance", "node", "auto-start", "dry-run", "no-color", "color":
		return true
	default:
		return false
	}
}

// hoistTrailingAPIBase moves an `--api-base <url>` written after the command
// to the front, where global flags belong; no command declares its own
// --api-base, so the meaning is never ambiguous. Arguments after `--` stay.
func hoistTrailingAPIBase(args []string) []string {
	for i := 1; i < len(args)-1; i++ {
		if args[i] == "--" {
			break
		}
		if args[i] == "--api-base" && !strings.HasPrefix(args[i-1], "-") {
			out := append([]string{"--api-base", args[i+1]}, args[:i]...)
			return append(out, args[i+2:]...)
		}
	}
	return args
}

// ParseGlobalFlags extracts shared flags from args, updating global options and an optional API override target.
func ParseGlobalFlags(args []string, global *GlobalOptions, apiOverrideTarget *string) ([]string, error) {
	if global == nil {
		return args, nil
	}

	remaining := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			remaining = append(remaining, args[i:]...)
			break
		}
		switch args[i] {
		case "--api-base":
			if i+1 >= len(args) {
				return nil, errors.New("missing value for --api-base")
			}
			global.APIBaseOverride = args[i+1]
			if apiOverrideTarget != nil {
				*apiOverrideTarget = args[i+1]
			}
			i++
		case "--instance":
			if i+1 >= len(args) {
				return nil, errors.New("missing value for --instance")
			}
			global.Instance = args[i+1]
			i++
		case "--node":
			// A blank name is a mistake, such as an unset shell variable. Reading
			// it as "this computer" would answer for the wrong one.
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return nil, errors.New("missing value for --node")
			}
			global.Node = strings.TrimSpace(args[i+1])
			i++
		case "--auto-start":
			global.AutoStart = true
		case "--dry-run":
			global.DryRun = true
		case "--no-color":
			global.ColorEnabled = false
		case "--color":
			global.ColorEnabled = true
		default:
			remaining = append(remaining, args[i:]...)
			return remaining, nil
		}
	}
	return remaining, nil
}

func (a *App) unknownCommandHint(args []string) string {
	if a.opts.UnknownCommandHint == nil {
		return ""
	}
	hint := strings.TrimSpace(a.opts.UnknownCommandHint(append([]string(nil), args...)))
	if hint == "" {
		return ""
	}
	return "\n\n" + hint
}

func isHelpToken(arg string) bool {
	switch strings.TrimSpace(arg) {
	case "help", "-h", "--help":
		return true
	default:
		return false
	}
}

func wantsHelp(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if isHelpToken(arg) {
			return true
		}
	}
	return false
}

// SortedCommands returns commands ordered by name (useful for tests).
func SortedCommands(cmds []Command) []Command {
	result := append([]Command(nil), cmds...)
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}
