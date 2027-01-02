// Package clockhandlers binds `vrooli jobs`, the shared clock, to the commands
// declared in cli/manifest.json.
package clockhandlers

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"

	climanifest "github.com/vrooli/vrooli/cli"
	"github.com/vrooli/vrooli/internal/cli/manifestdispatch"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const groupName = "jobs"

// RegisteredCommandPaths returns the leaves of `vrooli jobs`.
func RegisteredCommandPaths() []string { return []string{"jobs list", "jobs run", "jobs history"} }

// RootHandler builds `vrooli jobs` from cli/manifest.json.
func RootHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return func(ctx C, args []string) error {
		home, err := deps.HomeDir(ctx)
		if err != nil {
			return err
		}
		group, err := cliapp.LoadFromManifest(climanifest.Bytes(), groupName, bindings(rootcli.ResolveOperationContext(deps, ctx), controlplane.Open(deps.Root(ctx), home), deps.Stdout(ctx)))
		if err != nil {
			return err
		}
		core := cliapp.NewApp(cliapp.AppOptions{Name: "vrooli jobs", Commands: []cliapp.CommandGroup{{Commands: group.Subcommands}}})
		return core.RunWithWriters(manifestdispatch.WithJSON(args, deps.Globals(ctx).JSON), deps.Stdout(ctx), deps.Stderr(ctx))
	}
}

func bindings(ctx context.Context, door *controlplane.Door, out io.Writer) map[string]func(cliapp.RunContext) error {
	return map[string]func(cliapp.RunContext) error{
		"list": func(run cliapp.RunContext) error {
			jobs, err := door.Jobs(ctx)
			if err != nil {
				return err
			}
			if run.JSON() {
				return cliout.WriteJSON(out, map[string]any{"jobs": jobs})
			}
			rows := make([][]string, 0, len(jobs))
			for _, job := range jobs {
				last := "never"
				if job.Last != nil {
					last = job.Last.Outcome + " " + clock(job.Last.StartedAt)
				}
				rows = append(rows, []string{job.ID, job.Job.App, strings.Join(job.Job.Command, " "), next(job), last})
			}
			return cliout.RenderTable(out, []string{"JOB", "APP", "COMMAND", "NEXT", "LAST"}, rows)
		},
		"run": func(run cliapp.RunContext) error {
			done, err := door.RunJob(ctx, run.Positional("job"))
			if err != nil {
				return err
			}
			if run.JSON() {
				err = cliout.WriteJSON(out, done)
			} else {
				_, err = fmt.Fprintf(out, "%s: %s\n%s\n", done.Job, done.Outcome, done.Message)
			}
			if err == nil && done.Outcome != scenarioruntime.JobDone {
				err = fmt.Errorf("job %s %s", done.Job, done.Outcome)
			}
			return err
		},
		"history": func(run cliapp.RunContext) error {
			limit, err := strconv.Atoi(run.Flag("limit"))
			if err != nil || limit < 1 {
				return fmt.Errorf("--limit must be a whole number above zero")
			}
			runs, err := door.JobHistory(ctx, run.Positional("job"), limit)
			if err != nil {
				return err
			}
			if run.JSON() {
				return cliout.WriteJSON(out, map[string]any{"runs": runs})
			}
			rows := make([][]string, 0, len(runs))
			for _, past := range runs {
				why := "clock"
				if past.Asked {
					why = "asked"
				}
				said, _, _ := strings.Cut(past.Message, "\n")
				rows = append(rows, []string{clock(past.StartedAt), past.Job, why, past.Outcome, said})
			}
			return cliout.RenderTable(out, []string{"STARTED", "JOB", "BY", "OUTCOME", "MESSAGE"}, rows)
		},
	}
}

func next(job controlplane.JobStatus) string {
	if !job.Job.On {
		return "off"
	}
	return clock(job.NextAt)
}

func clock(at time.Time) string { return at.Local().Format("Mon 2 Jan 15:04") }
