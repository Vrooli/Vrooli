package runtime

import (
	"context"
	"fmt"
	"io"

	"github.com/vrooli/vrooli/internal/hostreqkit"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// Options describes a single host-requirement enforcement call.
type Options struct {
	Root          string
	Home          string
	Environment   string
	When          string
	Resources     string
	Scenarios     string
	ScenarioPaths []string
	Platform      string
	SudoMode      string
	DryRun        bool
	AutoInstall   bool
	Stdout        io.Writer
	Stderr        io.Writer
	// Label is a short context string (e.g. "scenario:foo", "resource:bar")
	// used to scope error messages so callers know which invocation failed.
	Label string
}

// enforceDeps allows the enforcement policy to be tested without invoking
// host probes or installers. Production callers use Enforce.
type enforceDeps struct {
	resolve func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error)
	ensure  func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error)
}

func Enforce(opts Options) (hostreqkit.Report, error) {
	return EnforceContext(context.Background(), opts)
}

// EnforceContext preserves an operation's cancellation through host
// requirement installation. Requirement resolution is local manifest work;
// the potentially blocking ensure phase receives ctx directly.
func EnforceContext(ctx context.Context, opts Options) (hostreqkit.Report, error) {
	return enforceWithContext(ctx, enforceDeps{
		resolve: hostreq.Resolve,
		ensure:  EnsureRequirements,
	}, opts)
}

func enforceWithDeps(deps enforceDeps, opts Options) (hostreqkit.Report, error) {
	return enforceWithContext(context.Background(), deps, opts)
}

func enforceWithContext(ctx context.Context, deps enforceDeps, opts Options) (hostreqkit.Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return hostreqkit.Report{}, err
	}
	if deps.resolve == nil {
		deps.resolve = hostreq.Resolve
	}
	if deps.ensure == nil {
		deps.ensure = EnsureRequirements
	}

	platform := opts.Platform
	if platform == "" {
		platform = hostreqspec.CurrentPlatform()
	}

	resolution, err := deps.resolve(opts.Root, opts.Home, hostreq.ResolveOptions{
		Environment:   opts.Environment,
		When:          opts.When,
		Resources:     opts.Resources,
		Scenarios:     opts.Scenarios,
		ScenarioPaths: opts.ScenarioPaths,
		Platform:      platform,
	})
	if err != nil {
		return hostreqkit.Report{}, fmt.Errorf("resolve host requirements (%s): %w", describeEnforcementLabel(opts.Label), err)
	}
	if err := ctx.Err(); err != nil {
		return hostreqkit.Report{}, err
	}
	if len(resolution.Tools) == 0 && len(resolution.Safeguards) == 0 {
		return hostreqkit.Report{}, nil
	}
	resolution, portableStatuses, err := applyPortableMediaRequirements(ctx, opts, resolution)
	if err != nil {
		return hostreqkit.Report{}, fmt.Errorf("resolve portable FFmpeg (%s): %w", describeEnforcementLabel(opts.Label), err)
	}

	report, ensureErr := deps.ensure(hostreqkit.EnsureOptions{
		Context:     ctx,
		Environment: opts.Environment,
		SudoMode:    opts.SudoMode,
		DryRun:      opts.DryRun,
		AutoInstall: opts.AutoInstall,
		Stdout:      opts.Stdout,
		Stderr:      opts.Stderr,
	}, resolution)
	if len(portableStatuses) > 0 {
		report.Tools = append(report.Tools, portableStatuses...)
		report = summarizeReport(report)
	}
	if ensureErr != nil && !opts.DryRun {
		return report, fmt.Errorf("ensure host requirements (%s): %w", describeEnforcementLabel(opts.Label), ensureErr)
	}
	return report, nil
}

func describeEnforcementLabel(label string) string {
	if label == "" {
		return "unscoped"
	}
	return label
}
