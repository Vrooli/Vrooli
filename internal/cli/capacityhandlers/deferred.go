package capacityhandlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/capacitycli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
)

// queueHandlers are the verbs of the host queue.
func queueHandlers[C any](deps rootcli.HandlerDeps[C]) map[capacitycli.CommandID]rootcli.Handler[C] {
	job := func(id capacitycli.CommandID, act func(context.Context, capacityapp.Service, string, capacitycli.JobRequest) (schedule.Job, error)) rootcli.Handler[C] {
		return queueVerb(deps, func(ctx context.Context, call queueCall, args []string) error {
			req, err := capacitycli.ParseJobRequest(id, args, time.Now())
			if err != nil {
				return err
			}
			changed, err := act(ctx, call.service, call.home, req)
			if err != nil {
				return err
			}
			return capacitycli.RenderQueueJob(call.stdout, call.format, capacityapp.QueueJobDetail{Job: changed})
		})
	}
	submit := func(parse func([]string, time.Time) (capacityapp.DeferRequest, error)) rootcli.Handler[C] {
		return queueVerb(deps, func(ctx context.Context, call queueCall, args []string) error {
			req, err := parse(args, time.Now())
			if err != nil {
				return err
			}
			req.HomeDir = call.home
			out, err := call.service.Defer(ctx, req)
			if err != nil {
				return err
			}
			return capacitycli.RenderDefer(call.stdout, call.format, out)
		})
	}
	return map[capacitycli.CommandID]rootcli.Handler[C]{
		capacitycli.CommandDefer:     submit(capacitycli.ParseDeferRequest),
		capacitycli.CommandDeferKind: submit(capacitycli.ParseDeferKindRequest),
		capacitycli.CommandKinds: queueVerb(deps, func(ctx context.Context, call queueCall, args []string) error {
			if err := capacitycli.ParseNone(capacitycli.CommandKinds, args); err != nil {
				return err
			}
			out, err := call.service.Kinds(ctx)
			if err != nil {
				return err
			}
			return capacitycli.RenderKinds(call.stdout, call.format, out)
		}),
		capacitycli.CommandQueue: queueVerb(deps, func(ctx context.Context, call queueCall, args []string) error {
			if err := capacitycli.ParseNone(capacitycli.CommandQueue, args); err != nil {
				return err
			}
			out, err := call.service.Queue(ctx, call.home)
			if err != nil {
				return err
			}
			return capacitycli.RenderQueue(call.stdout, call.format, out)
		}),
		capacitycli.CommandQueueRun: queueVerb(deps, func(ctx context.Context, call queueCall, args []string) error {
			once, err := capacitycli.ParseQueueRun(args)
			if err != nil {
				return err
			}
			result, err := capacityapp.RunDeferredQueue(ctx, capacityapp.DeferredQueueOptions{HomeDir: call.home, Once: once})
			if err != nil && !(errors.Is(err, ctx.Err()) && ctx.Err() != nil) {
				return err
			}
			return capacitycli.RenderTick(call.stdout, call.format, result)
		}),
		capacitycli.CommandJobShow: queueVerb(deps, func(ctx context.Context, call queueCall, args []string) error {
			req, err := capacitycli.ParseJobRequest(capacitycli.CommandJobShow, args, time.Now())
			if err != nil {
				return err
			}
			out, err := call.service.QueueShow(ctx, call.home, req.ID)
			if err != nil {
				return err
			}
			return capacitycli.RenderQueueJob(call.stdout, call.format, out)
		}),
		capacitycli.CommandJobCancel: job(capacitycli.CommandJobCancel, func(ctx context.Context, svc capacityapp.Service, home string, req capacitycli.JobRequest) (schedule.Job, error) {
			return svc.QueueCancel(ctx, home, req.ID)
		}),
		capacitycli.CommandJobNow: job(capacitycli.CommandJobNow, func(ctx context.Context, svc capacityapp.Service, home string, req capacitycli.JobRequest) (schedule.Job, error) {
			return svc.QueueReschedule(ctx, home, req.ID, schedule.StartNow, time.Time{})
		}),
		capacitycli.CommandJobReschedule: job(capacitycli.CommandJobReschedule, func(ctx context.Context, svc capacityapp.Service, home string, req capacitycli.JobRequest) (schedule.Job, error) {
			return svc.QueueReschedule(ctx, home, req.ID, req.Start, req.After)
		}),
		capacitycli.CommandJobExtend: job(capacitycli.CommandJobExtend, func(ctx context.Context, svc capacityapp.Service, home string, req capacitycli.JobRequest) (schedule.Job, error) {
			return svc.QueueExtend(ctx, home, req.ID, req.Limit)
		}),
	}
}

// queueCall is what every verb of the queue starts from.
type queueCall struct {
	service capacityapp.Service
	home    string
	format  cliout.Format
	stdout  io.Writer
}

func queueVerb[C any](deps rootcli.HandlerDeps[C], run func(context.Context, queueCall, []string) error) rootcli.Handler[C] {
	return func(ctx C, args []string) error {
		// The output format is resolved first, like every capacity verb, so a
		// broken invocation fails the same way everywhere.
		format, err := deps.OutputFormat(ctx)
		if err != nil {
			return err
		}
		home, err := homeDir(deps, ctx)
		if err != nil {
			return err
		}
		return run(rootcli.ResolveOperationContext(deps, ctx), queueCall{service: service(deps, ctx), home: home, format: format, stdout: deps.Stdout(ctx)}, args)
	}
}

// runHandler is `vrooli capacity run [options] -- <command...>`: it exits with
// the command's status, or 75 with the refusal's reason on stderr.
func runHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return func(ctx C, args []string) error {
		// The output format is resolved first, like every capacity verb, so a
		// broken invocation fails the same way everywhere.
		if _, err := deps.OutputFormat(ctx); err != nil {
			return err
		}
		req, err := capacitycli.ParseRunRequest(args)
		if err != nil {
			return err
		}
		req.Stdin, req.Stdout, req.Stderr = streamOr(deps.Stdin, ctx, io.Reader(os.Stdin)), deps.Stdout(ctx), streamOr(deps.Stderr, ctx, io.Writer(os.Stderr))
		code, err := service(deps, ctx).RunCommand(rootcli.ResolveOperationContext(deps, ctx), req)
		var refused *capacityapp.ErrRunRefused
		if errors.As(err, &refused) {
			fmt.Fprintln(req.Stderr, refused.Error())
			return rootcli.ExitCodeError{Code: code, Silent_: true}
		}
		if err != nil {
			return err
		}
		if code != 0 {
			return rootcli.ExitCodeError{Code: code, Silent_: true}
		}
		return nil
	}
}

func streamOr[C any, T any](get func(C) T, ctx C, fallback T) T {
	if get == nil {
		return fallback
	}
	return get(ctx)
}

// homeDir is the user home the queue lives under: the caller's when the
// transport names one, otherwise the invoking user's.
func homeDir[C any](deps rootcli.HandlerDeps[C], ctx C) (string, error) {
	if deps.HomeDir == nil {
		return "", nil
	}
	return deps.HomeDir(ctx)
}
