package rootcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/metrics"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/internal/vroolierr"
)

func NewRunner[C any](config RunnerConfig[C]) *Runner[C] {
	return &Runner[C]{config: config}
}

//nolint:gocyclo // root dispatch preserves help, parse, execution, and error-exit contracts for every command.
func (r *Runner[C]) Run(args []string, stdout, stderr io.Writer) int {
	parsed, err := ParseArgs(args)
	if err != nil {
		PrintErrorWithContext(stderr, NewErrorWithCategory(err, ErrorCategoryUsage, clipolicy.GeneralHelpHint, nil))
		return 1
	}
	var inlineWarnings []string
	parsed.Globals, parsed.Args, inlineWarnings = ConsumeInlineGlobalFlags(parsed.Globals, parsed.Args)
	parsed.Warnings = append(parsed.Warnings, inlineWarnings...)
	if warning := parsed.Globals.OutputWarning(); warning != "" {
		fmt.Fprintln(stderr, "warning:", warning)
	}
	if !parsed.Globals.Quiet {
		for _, warning := range parsed.Warnings {
			fmt.Fprintln(stderr, warning)
		}
	}
	// Mirror the resolved verbosity into VROOLI_OUTPUT so render functions
	// and spawned subprocesses share a single source of truth. Done here
	// once — before child processes inherit env — so downstream code can
	// just read the env var instead of threading globals through every
	// call site. Mirrors how NO_COLOR is set a few lines below.
	switch parsed.Globals.Output() {
	case VerbosityQuiet:
		_ = os.Setenv(OutputEnvVar, "quiet")
	case VerbosityVerbose:
		_ = os.Setenv(OutputEnvVar, "verbose")
	default:
		_ = os.Setenv(OutputEnvVar, "normal")
	}
	logger, restoreLogger := r.config.NewLogger(parsed.Globals, stderr)
	defer restoreLogger()
	if r.config.DebugLog != nil {
		r.config.DebugLog(logger, "Parsed command",
			"command", parsed.Command,
			"args", parsed.Args,
			"json", parsed.Globals.JSON,
			"verbose", parsed.Globals.Verbose,
		)
	}

	ctx := r.config.NewContext(parsed.Globals, stdout, stderr, logger)
	operationCtx, stopOperation := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stopOperation()
	if setter, ok := any(ctx).(interface{ SetOperationContext(context.Context) }); ok {
		setter.SetOperationContext(operationCtx)
	}

	if r.config.Registry.CanRunWithoutRoot(parsed) {
		if r.config.ResolveRoot != nil {
			if root, err := r.config.ResolveRoot(); err == nil {
				if r.config.SetRoot != nil {
					r.config.SetRoot(ctx, root)
				}
				if r.config.DebugLog != nil {
					r.config.DebugLog(logger, "Resolved root", "path", root)
				}
				if r.config.PrimeRootEnv != nil {
					r.config.PrimeRootEnv(root)
				}
			}
		}
		if err := r.dispatch(ctx, parsed); err != nil {
			boundaryErr := r.prepareBoundaryError(logger, err)
			printBoundaryError(stderr, parsed.Globals.JSON, boundaryErr)
			return ExitCode(boundaryErr)
		}
		return 0
	}

	root, err := r.config.ResolveRoot()
	if err != nil {
		PrintErrorWithContext(stderr, NewErrorWithCategory(err, ErrorCategoryEnvironment, fmt.Sprintf("Run from a Vrooli repository root, install the CLI with `make install`, or set %s", buildinfo.SourceRootEnvVar), nil))
		return 1
	}
	if r.config.SetRoot != nil {
		r.config.SetRoot(ctx, root)
	}
	if r.config.DebugLog != nil {
		r.config.DebugLog(logger, "Resolved root", "path", root)
	}
	if r.config.PrimeRootEnv != nil {
		r.config.PrimeRootEnv(root)
	}

	if parsed.Globals.NoColor {
		_ = os.Setenv("NO_COLOR", "1")
		if r.config.DebugLog != nil {
			r.config.DebugLog(logger, "NO_COLOR requested by user flags")
		}
	}

	if err := r.dispatch(ctx, parsed); err != nil {
		boundaryErr := r.prepareBoundaryError(logger, err)
		printBoundaryError(stderr, parsed.Globals.JSON, boundaryErr)
		return ExitCode(boundaryErr)
	}
	return 0
}

func (r *Runner[C]) prepareBoundaryError(logger *slog.Logger, err error) error {
	boundaryErr, wrapped := vroolierr.Ensure(err, "untyped_cli_error", ErrorCategoryRuntime, "")
	if wrapped && r.config.DebugLog != nil {
		r.config.DebugLog(logger, "Untyped error reached CLI boundary", "code", boundaryErr.Code)
	}
	return boundaryErr
}

func printBoundaryError(w io.Writer, jsonOutput bool, err error) {
	var silent interface{ Silent() bool }
	if errors.As(err, &silent) && silent.Silent() {
		return
	}
	if !jsonOutput {
		PrintErrorWithContext(w, err)
		return
	}
	payload := struct {
		Success  bool   `json:"success"`
		Error    string `json:"error"`
		Code     string `json:"code"`
		Category string `json:"category,omitempty"`
		Hint     string `json:"hint,omitempty"`
	}{
		Success:  false,
		Error:    err.Error(),
		Code:     vroolierr.Code(err, "untyped_cli_error"),
		Category: vroolierr.Category(err),
		Hint:     vroolierr.Hint(err),
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func (r *Runner[C]) dispatch(ctx C, parsed ParsedArgs) error {
	start := time.Now()
	err := r.dispatchInner(ctx, parsed)
	r.recordMetrics(parsed, start, err)
	return err
}

func (r *Runner[C]) dispatchInner(ctx C, parsed ParsedArgs) error {
	if r.config.BeforeDispatch != nil {
		if err := r.config.BeforeDispatch(ctx, parsed); err != nil {
			return err
		}
	}
	switch parsed.Command {
	case "help":
		r.config.ShowMainHelp(ctx)
		return nil
	case "version":
		return r.config.ShowVersion(ctx)
	}
	handler, ok := r.config.Registry.TopLevelHandler(parsed.Command)
	if !ok {
		if r.config.ScenarioCLILister != nil {
			for _, name := range r.config.ScenarioCLILister() {
				if name == parsed.Command {
					return clipolicy.NewExternalCLIError(parsed.Command, parsed.Args)
				}
			}
		}
		return NewUnknownCommandError(parsed.Command, r.config.Registry.SuggestTopLevel(parsed.Command))
	}
	return handler(ctx, parsed.Args)
}

func (r *Runner[C]) recordMetrics(parsed ParsedArgs, start time.Time, err error) {
	if r.config.MetricsRecorder == nil || r.config.MetricsRecorder.Disabled() {
		return
	}
	if parsed.Globals.NoMetrics {
		return
	}
	// Installation review must leave a new account untouched, including
	// after a refusal. The installer owns directory creation, access checks
	// and the only durable record of an activation.
	if parsed.Command == "node" && len(parsed.Args) > 0 {
		switch parsed.Args[0] {
		case "plan", "install-release", "recover-runtime":
			return
		}
	}
	r.config.MetricsRecorder.Record(metrics.Event{
		StartedAt:       start.UTC(),
		Command:         parsed.Command,
		Args:            metrics.RedactArgs(parsed.Args),
		Argc:            len(parsed.Args),
		DurationMs:      time.Since(start).Milliseconds(),
		ExitCode:        ExitCode(err),
		ErrorClass:      metrics.ClassifyError(err),
		CLIVersion:      r.config.CLIVersion,
		PlatformVersion: r.config.PlatformVersion,
		Hostname:        metrics.Hostname(),
		PID:             os.Getpid(),
	})
}

// BindService binds a command whose only command-specific wiring is the
// output-format resolver, service constructor, request parser, service call,
// and response renderer. Format resolution is deliberately separate from
// service construction: callers never have to return a meaningless zero
// service when format resolution fails, while constructors that depend on the
// selected format still receive it. Both run before parsing so dependency
// failures are reported consistently and the service is available to the call
// without a repeated context lookup.
func BindService[C any, Service any, Req any, Resp any](
	stdout func(C) io.Writer,
	outputFormat func(C) (cliout.Format, error),
	newService func(C, cliout.Format) (Service, error),
	parse func(C, []string) (Req, error),
	call func(Service, Req) (Resp, error),
	render func(w io.Writer, format cliout.Format, resp Resp) error,
) Handler[C] {
	return func(ctx C, args []string) error {
		format, err := outputFormat(ctx)
		if err != nil {
			return err
		}
		service, err := newService(ctx, format)
		if err != nil {
			return err
		}
		return commandtree.ExecuteAction(stdout(ctx), args, commandtree.Action[Req, Resp]{
			Parse:   func(args []string) (Req, error) { return parse(ctx, args) },
			Execute: func(req Req) (Resp, error) { return call(service, req) },
			Render:  func(w io.Writer, resp Resp) error { return render(w, format, resp) },
		})
	}
}

func BindResourceCommand[C any, Req any, Resp any](
	stdout func(C) io.Writer,
	outputFormat func(C) (cliout.Format, error),
	parse func([]string) (Req, error),
	run func(ctx C, controller *resources.Controller, req Req) (Resp, error),
	render func(w io.Writer, format cliout.Format, resp Resp) error,
) ResourceHandler[C] {
	return func(ctx C, controller *resources.Controller, args []string) error {
		format, err := outputFormat(ctx)
		if err != nil {
			return err
		}
		return commandtree.ExecuteAction(stdout(ctx), args, commandtree.Action[Req, Resp]{
			Parse: func(args []string) (Req, error) {
				return parse(args)
			},
			Execute: func(req Req) (Resp, error) { return run(ctx, controller, req) },
			Render:  func(w io.Writer, resp Resp) error { return render(w, format, resp) },
		})
	}
}

// RunSubcommandSpecs adds leaf-specific help to a subcommand group and keeps
// unknown-command failures typed as usage errors. The same specs drive help and
// dispatch so callers do not maintain a second usage table.
func RunSubcommandSpecs[C any](
	ctx C,
	args []string,
	usage func(io.Writer),
	command string,
	specs []commandtree.Spec[Handler[C]],
	stdout func(C) io.Writer,
) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		usage(stdout(ctx))
		return nil
	}

	name := commandtree.NormalizeName(args[0])
	specsByName := commandtree.BuildSpecMap(specs)
	spec, ok := specsByName[name]
	if !ok {
		if commandtree.WantsHelp(args[1:]) {
			usage(stdout(ctx))
			return nil
		}
		return UsageErrorf(command, "unknown %s command: %s", command, args[0])
	}
	if commandtree.WantsHelp(args[1:]) {
		commandPath := strings.TrimSpace("vrooli " + command + " " + spec.Name)
		commandtree.WriteHelp(stdout(ctx), commandtree.SpecHelpText("", commandPath, spec))
		return nil
	}
	return spec.Handler(ctx, args[1:])
}
