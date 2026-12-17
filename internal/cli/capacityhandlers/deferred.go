package capacityhandlers

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/capacitycli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
)

// deferHandler is `vrooli capacity defer`.
func deferHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return func(ctx C, args []string) error {
		format, err := deps.OutputFormat(ctx)
		if err != nil {
			return err
		}
		req, err := capacitycli.ParseDeferRequest(args, time.Now())
		if err != nil {
			return err
		}
		if req.HomeDir, err = homeDir(deps, ctx); err != nil {
			return err
		}
		out, err := service(deps, ctx).Defer(rootcli.ResolveOperationContext(deps, ctx), req)
		if err != nil {
			return err
		}
		return capacitycli.RenderDefer(deps.Stdout(ctx), format, out)
	}
}

// queueHandler is `vrooli capacity queue [show|cancel <id> | reschedule <id> --after <time> | run [--once]]`.
func queueHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return func(ctx C, args []string) error {
		format, err := deps.OutputFormat(ctx)
		if err != nil {
			return err
		}
		req, err := capacitycli.ParseQueueRequest(args)
		if err != nil {
			return err
		}
		home, err := homeDir(deps, ctx)
		if err != nil {
			return err
		}
		operation := rootcli.ResolveOperationContext(deps, ctx)
		svc := service(deps, ctx)
		stdout := deps.Stdout(ctx)
		switch req.Action {
		case "show":
			out, err := svc.QueueShow(operation, home, req.ID)
			if err != nil {
				return err
			}
			return capacitycli.RenderQueueJob(stdout, format, out)
		case "reschedule":
			job, err := svc.QueueReschedule(operation, home, req.ID, req.After)
			if err != nil {
				return err
			}
			job.Command = nil
			return capacitycli.RenderQueueJob(stdout, format, capacityapp.QueueJobDetail{Job: job})
		case "cancel":
			job, err := svc.QueueCancel(operation, home, req.ID)
			if err != nil {
				return err
			}
			return capacitycli.RenderQueueJob(stdout, format, capacityapp.QueueJobDetail{Job: job})
		case "run":
			result, err := capacityapp.RunDeferredQueue(operation, capacityapp.DeferredQueueOptions{HomeDir: home, Once: req.Once})
			if err != nil && !(errors.Is(err, operation.Err()) && operation.Err() != nil) {
				return err
			}
			return capacitycli.RenderTick(stdout, format, result)
		default:
			out, err := svc.Queue(operation, home)
			if err != nil {
				return err
			}
			return capacitycli.RenderQueue(stdout, format, out)
		}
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
