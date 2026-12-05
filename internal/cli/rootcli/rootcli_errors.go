package rootcli

import (
	"fmt"
	"io"
	"log/slog"

	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/metrics"
	"github.com/vrooli/vrooli/internal/vroolierr"
)

func simpleDistance(left, right string) int {
	maxLen := len(left)
	if len(right) > maxLen {
		maxLen = len(right)
	}
	minLen := len(left)
	if len(right) < minLen {
		minLen = len(right)
	}
	distance := maxLen - minLen
	for i := 0; i < minLen; i++ {
		if left[i] != right[i] {
			distance++
		}
	}
	return distance
}

func NewErrorWithCategory(err error, category, hint string, suggestions []string) error {
	return clipolicy.NewErrorWithCategory(err, category, hint, suggestions)
}

func UsageHint(helpTarget string) string {
	return clipolicy.UsageHint(helpTarget)
}

func NewUsageError(message, helpTarget string) error {
	return clipolicy.NewUsageError(message, helpTarget)
}

func UsageErrorf(helpTarget, format string, args ...any) error {
	return clipolicy.UsageErrorf(helpTarget, format, args...)
}

func RuntimeErrorf(hint, format string, args ...any) error {
	return NewErrorWithCategory(fmt.Errorf(format, args...), ErrorCategoryRuntime, hint, nil)
}

func UnknownOptionError(command, option string) error {
	return clipolicy.UnknownOptionError(command, option)
}

func NewUnknownCommandError(command string, suggestions []string) error {
	return clipolicy.NewUnknownCommandError(command, suggestions)
}

func NewUnknownScenarioCommandError(command string, suggestions []string) error {
	return clipolicy.NewUnknownScenarioCommandError(command, suggestions)
}

func PrintErrorWithContext(w io.Writer, err error) {
	clipolicy.PrintErrorWithContext(w, err)
}

func WriteHelp(w io.Writer, text string) {
	commandtree.WriteHelp(w, text)
}

func HandleHelp(w io.Writer, err error) bool {
	return commandtree.HandleHelp(w, err)
}

type ExitCodeError struct {
	Code    int
	Message string
	Silent_ bool
}

func (e ExitCodeError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("exit code %d", e.Code)
}

func (e ExitCodeError) ExitCode() int {
	return e.Code
}

func (e ExitCodeError) Silent() bool {
	return e.Silent_
}

func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	boundaryErr, _ := vroolierr.Ensure(err, "untyped_cli_error", ErrorCategoryRuntime, "")
	return boundaryErr.ExitCode()
}

type RunnerConfig[C any] struct {
	Registry     *Registry[C]
	NewLogger    func(GlobalOptions, io.Writer) (*slog.Logger, func())
	NewContext   func(GlobalOptions, io.Writer, io.Writer, *slog.Logger) C
	SetRoot      func(C, string)
	ResolveRoot  func() (string, error)
	PrimeRootEnv func(string)
	ShowMainHelp func(C)
	ShowVersion  func(C) error
	DebugLog     func(*slog.Logger, string, ...any)
	// BeforeDispatch validates a parsed request before any command handler can
	// construct services, ensure child CLIs, or perform the requested operation.
	BeforeDispatch func(C, ParsedArgs) error

	MetricsRecorder *metrics.Recorder
	CLIVersion      string
	PlatformVersion string

	// ScenarioCLILister returns the names of installed scenario/resource
	// CLIs. When set, dispatchInner consults it on the unknown-command path
	// to detect invocations like `vrooli prompt-manager ...` and emit a
	// corrective error pointing at the standalone CLI. May be nil; callers
	// that don't wire it preserve the previous unknown-command behavior.
	// The lister is invoked only on the error path, so callers should
	// memoize internally if the lookup is non-trivial.
	ScenarioCLILister func() []string
}

type Runner[C any] struct {
	config RunnerConfig[C]
}
