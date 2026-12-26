package models

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/vrooli/resources/ollama/cli/internal/variantjobs"
)

// VariantJobs exposes the durable owner ledger without acquiring capacity or
// touching model artifacts. A create operation only records a validated plan;
// admitted transform execution is deliberately a separate lifecycle step.
func (h *Handlers) VariantJobs(args []string) error {
	if h == nil {
		return errors.New("variant job command handler is required")
	}
	if len(args) == 0 {
		return errors.New("usage: models variant-jobs (create --plan-file <json> [--json] | get <job-id> | list | run <job-id> | publish <job-id> --import-receipt PATH --runtime-identity PATH)")
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("models variant-jobs create", flag.ContinueOnError)
		if h.Stderr != nil {
			fs.SetOutput(h.Stderr)
		}
		planPath := fs.String("plan-file", "", "Path to immutable variant plan JSON")
		asJSON := fs.Bool("json", false, "Emit the created record as JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *planPath == "" || fs.NArg() != 0 {
			return errors.New("create requires --plan-file and accepts no positional arguments")
		}
		plan, err := readVariantPlan(*planPath)
		if err != nil {
			return err
		}
		resourceDataDir := os.Getenv("RESOURCE_DATA_DIR")
		if h.GetEnv != nil {
			resourceDataDir = h.GetEnv("RESOURCE_DATA_DIR")
		}
		if err := variantjobs.VerifyPlanToolBuildReceipts(plan, resourceDataDir); err != nil {
			return fmt.Errorf("variant job managed tool preflight: %w", err)
		}
		record, err := variantjobs.NewRecord(plan, time.Now().UTC())
		if err != nil {
			return err
		}
		store, err := OpenVariantJobStore()
		if err != nil {
			return err
		}
		if err := store.Create(context.Background(), record); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(h.Stdout, record)
		}
		_, err = fmt.Fprintf(h.Stdout, "created variant job %s (%s)\n", plan.JobID, record.PlanSHA256)
		return err
	case "get":
		if len(args) != 2 {
			return errors.New("get requires exactly one job ID")
		}
		store, err := OpenVariantJobStore()
		if err != nil {
			return err
		}
		record, err := store.Load(context.Background(), args[1])
		if err != nil {
			return err
		}
		return writeJSON(h.Stdout, record)
	case "list":
		if len(args) != 1 {
			return errors.New("list accepts no arguments")
		}
		store, err := OpenVariantJobStore()
		if err != nil {
			return err
		}
		records, err := store.List(context.Background())
		if err != nil {
			return err
		}
		return writeJSON(h.Stdout, map[string]any{"jobs": records})
	case "publish":
		return h.publishVariantJob(args[1:])
	case "run":
		// The lazy owner runner checks LM7's supported API before opening the
		// ledger, acquiring capacity, or launching a tool. Fixtures are never an
		// accepted authority implementation.
		if len(args) != 2 || strings.TrimSpace(args[1]) == "" {
			return errors.New("run requires exactly one variant job ID")
		}
		if h.VariantRunner == nil {
			return variantjobs.ErrLM7StageAuthorityUnavailable
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		record, err := h.VariantRunner.Run(ctx, args[1])
		if err != nil {
			return err
		}
		return writeJSON(h.Stdout, record)
	default:
		return fmt.Errorf("unknown variant-jobs action %q", args[0])
	}
}

func (h *Handlers) publishVariantJob(args []string) error {
	if len(args) == 0 {
		return errors.New("publish requires a job ID")
	}
	jobID := args[0]
	fs := flag.NewFlagSet("models variant-jobs publish", flag.ContinueOnError)
	if h.Stderr != nil {
		fs.SetOutput(h.Stderr)
	}
	importPath := fs.String("import-receipt", "", "Managed LM21 candidate import receipt path")
	identityPath := fs.String("runtime-identity", "", "Managed runtime identity receipt path")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *importPath == "" || *identityPath == "" || fs.NArg() != 0 {
		return errors.New("publish requires --import-receipt and --runtime-identity paths and no extra arguments")
	}
	store, err := OpenVariantJobStore()
	if err != nil {
		return err
	}
	record, err := variantjobs.PublishOwnerReceipts(context.Background(), store, jobID, *importPath, *identityPath, time.Now().UTC())
	if err != nil {
		return err
	}
	return writeJSON(h.Stdout, record)
}

func readVariantPlan(path string) (variantjobs.Plan, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return variantjobs.Plan{}, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 4<<20 {
		return variantjobs.Plan{}, errors.New("variant plan must be a bounded regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return variantjobs.Plan{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return variantjobs.Plan{}, err
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, opened) || !os.SameFile(opened, named) {
		return variantjobs.Plan{}, errors.New("variant plan changed while opening")
	}
	dec := json.NewDecoder(io.LimitReader(f, 4<<20))
	dec.DisallowUnknownFields()
	var plan variantjobs.Plan
	if err := dec.Decode(&plan); err != nil {
		return variantjobs.Plan{}, fmt.Errorf("decode variant plan: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return variantjobs.Plan{}, errors.New("variant plan must contain exactly one JSON object")
	}
	if err := plan.Validate(); err != nil {
		return variantjobs.Plan{}, err
	}
	return plan, nil
}
