package rootcli

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/scenariocli"
	"github.com/vrooli/vrooli/internal/cli/topcli"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/resources"
)

const (
	rootcliParameterA = 2
	rootcliParameterB = 4
	quietFlag         = "--quiet"
	rootHelpCommand   = "help"
)

const (
	ErrorCategoryUsage       = clipolicy.ErrorCategoryUsage
	ErrorCategoryEnvironment = clipolicy.ErrorCategoryEnvironment
	ErrorCategoryRuntime     = clipolicy.ErrorCategoryRuntime
)

type GlobalOptions struct {
	JSON      bool
	Verbose   bool
	Quiet     bool
	NoColor   bool
	NoMetrics bool
}

func (g GlobalOptions) LogFormat() logx.Format {
	if g.JSON {
		return logx.FormatJSON
	}
	return ""
}

// Verbosity controls how much command output reaches the console.
// It is separate from the slog level: it also gates tool stdout
// (vite/pnpm) and the [INFO] step-header printer.
type Verbosity int

const (
	VerbosityQuiet Verbosity = iota
	VerbosityNormal
	VerbosityVerbose
)

// OutputEnvVar names the environment variable that selects a verbosity when
// no flag is provided. Accepted values are "quiet", "normal", and "verbose".
const OutputEnvVar = "VROOLI_OUTPUT"

// Output resolves the effective verbosity using this precedence:
//
//  1. --verbose flag wins over everything (widest surface).
//  2. --quiet flag.
//  3. --json (implies quiet on stdout).
//  4. VROOLI_OUTPUT env var ("quiet"|"normal"|"verbose").
//  5. Default: normal.
//
// An invalid env value falls back to normal; callers that want to warn the
// user should use OutputWarning.
func (g GlobalOptions) Output() Verbosity {
	if g.Verbose {
		return VerbosityVerbose
	}
	if g.Quiet {
		return VerbosityQuiet
	}
	if g.JSON {
		return VerbosityQuiet
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv(OutputEnvVar))) {
	case "quiet":
		return VerbosityQuiet
	case "verbose":
		return VerbosityVerbose
	}
	return VerbosityNormal
}

// OutputWarning returns a user-visible warning when flag combinations are
// ambiguous or when VROOLI_OUTPUT holds an unrecognized value. An empty
// string means no warning.
func (g GlobalOptions) OutputWarning() string {
	if g.Verbose && g.Quiet {
		return "both --verbose and --quiet set; --verbose wins"
	}
	raw := strings.TrimSpace(os.Getenv(OutputEnvVar))
	if raw == "" {
		return ""
	}
	switch strings.ToLower(raw) {
	case "quiet", "normal", "verbose":
		return ""
	}
	return fmt.Sprintf("unrecognized %s=%q; falling back to normal", OutputEnvVar, raw)
}

type ParsedArgs struct {
	Command string
	Args    []string
	Globals GlobalOptions
	// Warnings carries one line per retired global that was consumed and
	// ignored. Runner.Run prints them to stderr unless --quiet.
	Warnings []string
}

// RetiredGlobal records a global flag the CLI no longer implements but still
// tolerates. Every process that spawns `vrooli` is a consumer of the argv
// contract; a consumer that shipped with a flag before it was retired must
// keep working until RemoveAfter, with a warning, never a usage error.
// Entries are for callers that already shipped; never add one to avoid
// migrating a caller.
type RetiredGlobal struct {
	Flag        string
	RetiredIn   string
	RemoveAfter string
	Note        string
}

// retiredGlobals is the tolerance table. DO NOT EMPTY IT before RemoveAfter:
// on 2026-09-02 every supervisor on this host still passed --no-stale-check
// after the global was retired, and the hard error turned the boot chain into
// a no-op (docs/reference/staleness-and-rebuild.md, vrooli-autoheal
// PROBLEMS.md). Scenario CLIs built from cli-core before the retirement still
// emit the flag until the freshness engine rebuilds them; 83 were installed
// in ~/.vrooli/bin on 2026-09-02. The flag does nothing: freshness is owned by
// the lifecycle engine. The invoker registry test forbids any in-repo caller
// from relying on this table. Remove the entry after RemoveAfter, not before.
var retiredGlobals = map[string]RetiredGlobal{
	"--no-stale-check": {
		Flag:        "--no-stale-check",
		RetiredIn:   "2026-09-02",
		RemoveAfter: "2026-12-01",
		Note:        "freshness is owned by the lifecycle engine; the flag is ignored",
	},
}

// RetiredGlobals returns the tolerance table sorted by flag so help text and
// documentation render it deterministically.
func RetiredGlobals() []RetiredGlobal {
	items := make([]RetiredGlobal, 0, len(retiredGlobals))
	for _, item := range retiredGlobals {
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b RetiredGlobal) int { return strings.Compare(a.Flag, b.Flag) })
	return items
}

// RetiredFlagsHelpNote renders the tolerance table as one help line, or an
// empty string when the table is empty.
func RetiredFlagsHelpNote() string {
	items := RetiredGlobals()
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, fmt.Sprintf("%s (retired %s, ignored with a warning until %s)", item.Flag, item.RetiredIn, item.RemoveAfter))
	}
	return "Retired flags: " + strings.Join(parts, "; ")
}

// Warning renders the one-line deprecation notice for a retired global.
func (r RetiredGlobal) Warning() string {
	return fmt.Sprintf("warning: %s is retired (%s) and ignored; remove it before %s (%s)", r.Flag, r.RetiredIn, r.RemoveAfter, r.Note)
}

func CommandHelpOnly(text string) error {
	return clipolicy.CommandHelpOnly(text)
}

func ParseArgs(args []string) (ParsedArgs, error) {
	parsed := ParsedArgs{}
	for len(args) > 0 {
		switch args[0] {
		case "--json":
			parsed.Globals.JSON = true
			args = args[1:]
		case "--verbose":
			parsed.Globals.Verbose = true
			args = args[1:]
		case quietFlag, "-q":
			parsed.Globals.Quiet = true
			args = args[1:]
		case "--no-color":
			parsed.Globals.NoColor = true
			args = args[1:]
		case "--no-metrics":
			parsed.Globals.NoMetrics = true
			args = args[1:]
		case "--help", "-h":
			return ParsedArgs{Command: "help", Globals: parsed.Globals, Warnings: parsed.Warnings}, nil
		case "--version", "-v":
			return ParsedArgs{Command: "version", Globals: parsed.Globals, Warnings: parsed.Warnings}, nil
		default:
			if retired, ok := retiredGlobals[args[0]]; ok {
				parsed.Warnings = append(parsed.Warnings, retired.Warning())
				args = args[1:]
				continue
			}
			parsed.Command = args[0]
			parsed.Args = append([]string(nil), args[1:]...)
			return parsed, nil
		}
	}
	return ParsedArgs{Command: "help", Globals: parsed.Globals, Warnings: parsed.Warnings}, nil
}

// ConsumeInlineGlobalFlags lifts global flags that appear after the command
// name. Retired globals are consumed the same way and reported as warnings.
func ConsumeInlineGlobalFlags(globals GlobalOptions, args []string) (GlobalOptions, []string, []string) {
	filtered := make([]string, 0, len(args))
	var warnings []string
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--":
			filtered = append(filtered, args[index:]...)
			return globals, filtered, warnings
		case "--json":
			globals.JSON = true
		case "--verbose":
			globals.Verbose = true
		case "--quiet", "-q":
			globals.Quiet = true
		case "--no-color":
			globals.NoColor = true
		case "--no-metrics":
			globals.NoMetrics = true
		default:
			if retired, ok := retiredGlobals[args[index]]; ok {
				warnings = append(warnings, retired.Warning())
				continue
			}
			filtered = append(filtered, args[index])
		}
	}
	return globals, filtered, warnings
}

// Resolution is the parse-only view of an argv: which command and, for the
// scenario family, which subcommand it dispatches to, without executing.
type Resolution struct {
	Command    string
	Subcommand string
	Args       []string
	Globals    GlobalOptions
	Warnings   []string
}

// ResolveArgv parses argv through the real root parser and the command
// tables without executing anything. It returns the same unknown_command
// error dispatch would, so a test can prove that every process which spawns
// `vrooli` builds an argv the installed CLI accepts. Warnings are the retired
// globals the argv still carries; a registered invoker must not rely on them.
func ResolveArgv(args []string) (Resolution, error) {
	parsed, err := ParseArgs(args)
	if err != nil {
		return Resolution{}, err
	}
	var inlineWarnings []string
	parsed.Globals, parsed.Args, inlineWarnings = ConsumeInlineGlobalFlags(parsed.Globals, parsed.Args)
	parsed.Warnings = append(parsed.Warnings, inlineWarnings...)
	res := Resolution{Command: parsed.Command, Args: parsed.Args, Globals: parsed.Globals, Warnings: parsed.Warnings}
	switch parsed.Command {
	case rootHelpCommand, "version":
		return res, nil
	}
	topSpecs := commandtree.BuildSpecMap(topcli.CommandSpecs())
	spec, ok := topSpecs[commandtree.NormalizeName(parsed.Command)]
	if !ok {
		return Resolution{}, NewUnknownCommandError(parsed.Command, SuggestCommandNames(parsed.Command, commandtree.SuggestableNames(topcli.CommandSpecs())))
	}
	res.Command = spec.Name
	if spec.Handler != topcli.CommandScenario || len(parsed.Args) == 0 || commandtree.WantsHelp(parsed.Args) {
		return res, nil
	}
	scenarioSpecs := commandtree.BuildSpecMap(scenariocli.CommandSpecs())
	sub, ok := scenarioSpecs[commandtree.NormalizeName(parsed.Args[0])]
	if !ok {
		return Resolution{}, NewUnknownScenarioCommandError(parsed.Args[0], SuggestCommandNames(parsed.Args[0], commandtree.SuggestableNames(scenariocli.CommandSpecs())))
	}
	res.Subcommand = sub.Name
	res.Args = parsed.Args[1:]
	return res, nil
}

func ContainsArg(args []string, target string) bool {
	for _, arg := range args {
		if arg == target {
			return true
		}
	}
	return false
}

// ContainsFlag reports whether `target` appears as a flag — either as its own
// token (`--format`) or in the `--format=value` long-form. Use this when you
// need to decide whether the user has already supplied a flag in either form.
func ContainsFlag(args []string, target string) bool {
	prefix := target + "="
	for _, arg := range args {
		if arg == target || strings.HasPrefix(arg, prefix) {
			return true
		}
	}
	return false
}

func PassthroughFlags(globals GlobalOptions, existing []string) []string {
	flags := make([]string, 0, rootcliParameterB)
	if globals.JSON && !ContainsArg(existing, "--json") {
		flags = append(flags, "--json")
	}
	if globals.Verbose && !ContainsArg(existing, "--verbose") {
		flags = append(flags, "--verbose")
	}
	if globals.Quiet && !ContainsArg(existing, "--quiet") && !ContainsArg(existing, "-q") {
		flags = append(flags, "--quiet")
	}
	if globals.NoColor && !ContainsArg(existing, "--no-color") {
		flags = append(flags, "--no-color")
	}
	return flags
}

type Handler[C any] func(ctx C, args []string) error

type ResourceHandler[C any] func(ctx C, controller *resources.Controller, args []string) error

type Registry[C any] struct {
	topLevelTable []commandtree.Spec[Handler[C]]
	scenarioTable []commandtree.Spec[Handler[C]]
	topSpecs      map[string]commandtree.Spec[Handler[C]]
	scenarioSpecs map[string]commandtree.Spec[Handler[C]]
}

func NewRegistry[C any](
	topLevelHandlers map[topcli.CommandID]Handler[C],
	scenarioHandlers map[scenariocli.CommandID]Handler[C],
) *Registry[C] {
	registry := &Registry[C]{}
	registry.scenarioTable = buildScenarioCommandTable(scenarioHandlers)
	registry.topLevelTable = buildTopLevelCommandTable(topLevelHandlers, func(args []string) bool {
		return registry.ScenarioCanRunWithoutRoot(args)
	})
	registry.topSpecs = commandtree.BuildSpecMap(registry.topLevelTable)
	registry.scenarioSpecs = commandtree.BuildSpecMap(registry.scenarioTable)
	return registry
}

func buildTopLevelCommandTable[C any](
	handlers map[topcli.CommandID]Handler[C],
	scenarioCanRunWithoutRoot func(args []string) bool,
) []commandtree.Spec[Handler[C]] {
	return commandtree.BindSpecsFunc(topcli.CommandSpecs(), func(spec commandtree.Spec[topcli.CommandID]) (commandtree.Spec[Handler[C]], bool) {
		handler, ok := handlers[spec.Handler]
		if !ok {
			return commandtree.Spec[Handler[C]]{}, false
		}
		bound := commandtree.BindSpec(spec, handler)
		if spec.Handler == topcli.CommandScenario {
			bound.RootPolicy.CanRunWithoutRoot = scenarioCanRunWithoutRoot
		}
		return bound, true
	})
}

func buildScenarioCommandTable[C any](handlers map[scenariocli.CommandID]Handler[C]) []commandtree.Spec[Handler[C]] {
	return commandtree.BindSpecs(scenariocli.CommandSpecs(), handlers)
}

func (r *Registry[C]) TopLevelHandler(name string) (Handler[C], bool) {
	spec, ok := r.topSpecs[commandtree.NormalizeName(name)]
	return spec.Handler, ok
}

func (r *Registry[C]) ScenarioHandler(name string) (Handler[C], bool) {
	spec, ok := r.scenarioSpecs[commandtree.NormalizeName(name)]
	return spec.Handler, ok
}

func (r *Registry[C]) TopLevelNames() []string {
	return commandtree.SuggestableNames(r.topLevelTable)
}

func (r *Registry[C]) ScenarioNames() []string {
	return commandtree.SuggestableNames(r.scenarioTable)
}

func (r *Registry[C]) SuggestTopLevel(command string) []string {
	return SuggestCommandNames(command, r.TopLevelNames())
}

func (r *Registry[C]) SuggestScenario(command string) []string {
	return SuggestCommandNames(command, r.ScenarioNames())
}

func (r *Registry[C]) CanRunWithoutRoot(parsed ParsedArgs) bool {
	switch parsed.Command {
	case rootHelpCommand, "version":
		return true
	}
	descriptor, ok := r.topSpecs[commandtree.NormalizeName(parsed.Command)]
	if !ok {
		return true
	}
	if !descriptor.RootPolicy.RequiresRoot {
		return true
	}
	if descriptor.RootPolicy.CanRunWithoutRoot == nil {
		return false
	}
	return descriptor.RootPolicy.CanRunWithoutRoot(parsed.Args)
}

func (r *Registry[C]) ScenarioCanRunWithoutRoot(args []string) bool {
	if len(args) == 0 || commandtree.WantsHelp(args) {
		return true
	}
	descriptor, ok := r.scenarioSpecs[commandtree.NormalizeName(args[0])]
	if !ok {
		return true
	}
	if !descriptor.RootPolicy.RequiresRoot {
		return true
	}
	if descriptor.RootPolicy.CanRunWithoutRoot == nil {
		return false
	}
	return descriptor.RootPolicy.CanRunWithoutRoot(args[1:])
}

func SuggestCommandNames(command string, names []string) []string {
	candidates := make([]string, 0, len(names))
	for _, candidate := range names {
		if candidate == command {
			continue
		}
		if simpleDistance(command, candidate) <= rootcliParameterA {
			candidates = append(candidates, candidate)
		}
	}
	slices.Sort(candidates)
	return candidates
}
