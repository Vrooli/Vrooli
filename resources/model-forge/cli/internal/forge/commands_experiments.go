package forge

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/experiment"
)

func experimentsCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "experiments", Description: "Group comparable arms, rank their held-out evidence, and promote a winner", Subcommands: []cliapp.Command{
		{Name: "create", Description: "Start an experiment from a job's plan", Usage: "resource-model-forge experiments create --job ID [--id ID] [--description TEXT] [--note TEXT] [--root PATH] [--json]", Run: func(args []string) error { return runExperimentsCreate(deps, args) }},
		{Name: "list", Description: "List experiments", Usage: "resource-model-forge experiments list [--root PATH] [--json]", Run: func(args []string) error { return runExperimentsList(deps, args) }},
		{Name: "show", Description: "Show an experiment and its last comparison", Usage: "resource-model-forge experiments show --id ID [--root PATH] [--json]", Run: func(args []string) error { return runExperimentsShow(deps, args) }},
		{Name: "add-arm", Description: "Attach another comparable job", Usage: "resource-model-forge experiments add-arm --id ID --job ID [--root PATH] [--json]", Run: func(args []string) error { return runExperimentsAddArm(deps, args) }},
		{Name: "compare", Description: "Rank arms whose own gate passed and write a comparison receipt", Usage: "resource-model-forge experiments compare --id ID [--out PATH] [--root PATH] [--json]", Run: func(args []string) error { return runExperimentsCompare(deps, args) }},
		{Name: "promote", Description: "Promote the winning arm after re-checking its gate", Usage: "resource-model-forge experiments promote --id ID [--job ID] [--role ROLE] [--variant ID] [--root PATH] [--json]", Run: func(args []string) error { return runExperimentsPromote(deps, args) }},
	}}
}

func openExperimentStore(deps Deps, root string) (*experiment.Store, error) {
	store, err := experiment.NewStore(root)
	if err != nil {
		return nil, err
	}
	store.Now = deps.Now
	return store, nil
}

func runExperimentsCreate(deps Deps, args []string) error {
	fs := flag.NewFlagSet("experiments create", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "First arm's job id")
	id := fs.String("id", "", "Experiment id (defaults to the plan's experiment id)")
	description := fs.String("description", "", "Human description")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	var noteList multiFlag
	fs.Var(&noteList, "note", "Repeatable note")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" {
		return errors.New("--job is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	journal, err := openStore(deps, root)
	if err != nil {
		return err
	}
	job, err := journal.Get(context.Background(), *jobID)
	if err != nil {
		return err
	}
	store, err := openExperimentStore(deps, root)
	if err != nil {
		return err
	}
	allNotes := []string(noteList)
	manifest, err := store.Create(context.Background(), job, *id, *description, allNotes)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, manifest)
	}
	_, err = fmt.Fprintf(deps.Stdout, "experiment %s created\nbase: %s @ %s\nsuite: %s @ %s\narm: %s (%s)\n", manifest.ID, manifest.Base.ModelID, manifest.BaseDigest[:12], manifest.Evaluation.SuiteID, manifest.Evaluation.SuiteRevision[:12], manifest.Arms[0].ArmID, manifest.Arms[0].JobID)
	return err
}

func runExperimentsList(deps Deps, args []string) error {
	fs := flag.NewFlagSet("experiments list", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("experiments list accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openExperimentStore(deps, root)
	if err != nil {
		return err
	}
	manifests, err := store.List(context.Background())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, manifests)
	}
	if len(manifests) == 0 {
		_, err := fmt.Fprintln(deps.Stdout, "no experiments")
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-8s %-46s %s\n", "EXPERIMENT", "ARMS", "BASE", "PRIMARY"); err != nil {
		return err
	}
	for _, manifest := range manifests {
		if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-8d %-46s %s\n", manifest.ID, len(manifest.Arms), manifest.Base.ModelID+"@"+shortDigest(manifest.BaseDigest), manifest.Evaluation.PrimaryMetric); err != nil {
			return err
		}
	}
	return nil
}

func runExperimentsShow(deps Deps, args []string) error {
	fs := flag.NewFlagSet("experiments show", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Experiment id")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *id == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openExperimentStore(deps, root)
	if err != nil {
		return err
	}
	manifest, err := store.Load(context.Background(), *id)
	if err != nil {
		return err
	}
	comparison, comparisonErr := store.LoadComparison(context.Background(), *id)
	if comparisonErr != nil && !errors.Is(comparisonErr, os.ErrNotExist) {
		return comparisonErr
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"experiment": manifest, "comparison": comparison, "has_comparison": comparisonErr == nil})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "experiment %s\n%s\nbase: %s @ %s\nsuite: %s @ %s\nprimary: %s (lower is better: %t)\n", manifest.ID, emptyDash(manifest.Description), manifest.Base.ModelID, manifest.BaseDigest, manifest.Evaluation.SuiteID, manifest.Evaluation.SuiteRevision, manifest.Evaluation.PrimaryMetric, modelvariant.IsLowerBetterMetric(manifest.Evaluation.PrimaryMetric)); err != nil {
		return err
	}
	for _, arm := range manifest.Arms {
		if _, err := fmt.Fprintf(deps.Stdout, "  arm %-20s job %s\n", arm.ArmID, arm.JobID); err != nil {
			return err
		}
	}
	if comparisonErr == nil {
		if _, err := fmt.Fprintf(deps.Stdout, "last comparison: winner=%s digest=%s\n", emptyDash(comparison.Winner), shortDigest(comparison.Digest)); err != nil {
			return err
		}
	}
	return nil
}

func runExperimentsAddArm(deps Deps, args []string) error {
	fs := flag.NewFlagSet("experiments add-arm", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Experiment id")
	jobID := fs.String("job", "", "Job to attach")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *id == "" || *jobID == "" {
		return errors.New("--id and --job are required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	journal, err := openStore(deps, root)
	if err != nil {
		return err
	}
	job, err := journal.Get(context.Background(), *jobID)
	if err != nil {
		return err
	}
	store, err := openExperimentStore(deps, root)
	if err != nil {
		return err
	}
	manifest, err := store.AddArm(context.Background(), *id, job)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, manifest)
	}
	_, err = fmt.Fprintf(deps.Stdout, "attached %s (%s) to experiment %s; arms: %d\n", job.Plan.ArmID, job.JobID, manifest.ID, len(manifest.Arms))
	return err
}

func runExperimentsCompare(deps Deps, args []string) error {
	fs := flag.NewFlagSet("experiments compare", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Experiment id")
	outPath := fs.String("out", "", "Optional extra comparison output path")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *id == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	journal, err := openStore(deps, root)
	if err != nil {
		return err
	}
	store, err := openExperimentStore(deps, root)
	if err != nil {
		return err
	}
	comparison, err := store.Compare(context.Background(), *id, journal, deps.Now())
	if err != nil {
		return err
	}
	path, err := store.SaveComparison(context.Background(), comparison)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*outPath) != "" {
		if err := writeJSONFile(*outPath, comparison); err != nil {
			return err
		}
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"comparison": comparison, "path": path})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "experiment %s: winner %s\nprimary: %s (lower is better: %t)\n", comparison.ExperimentID, emptyDash(comparison.Winner), comparison.PrimaryMetric, comparison.LowerIsBetter); err != nil {
		return err
	}
	for index, arm := range comparison.Arms {
		value := arm.Metrics[comparison.PrimaryMetric]
		status := "ineligible"
		if arm.Eligible {
			status = "eligible"
		}
		if _, err := fmt.Fprintf(deps.Stdout, "  %d. %-24s %-20s %-10s %s=%.4g\n", index+1, arm.JobID, arm.ArmID, status, comparison.PrimaryMetric, value); err != nil {
			return err
		}
		if arm.Statistics != nil {
			ci := ""
			if len(arm.Statistics.DeltaCI95) == 2 {
				ci = fmt.Sprintf(" CI95=[%.4g, %.4g]", arm.Statistics.DeltaCI95[0], arm.Statistics.DeltaCI95[1])
			}
			if _, err := fmt.Fprintf(deps.Stdout, "     cases W/L/T=%d/%d/%d delta=%.4g%s\n", arm.Statistics.Wins, arm.Statistics.Losses, arm.Statistics.Ties, arm.Statistics.Delta, ci); err != nil {
				return err
			}
		}
	}
	for _, reason := range comparison.Reasons {
		if _, err := fmt.Fprintf(deps.Stdout, "  reason: %s\n", reason); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(deps.Stdout, "comparison: %s\ndigest: %s\n", path, comparison.Digest)
	return err
}

func runExperimentsPromote(deps Deps, args []string) error {
	fs := flag.NewFlagSet("experiments promote", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Experiment id")
	jobOverride := fs.String("job", "", "Promote this eligible arm instead of the winner")
	role := fs.String("role", "", "Optional serving role override")
	variantID := fs.String("variant", "", "Optional variant id override")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *id == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	journal, err := openStore(deps, root)
	if err != nil {
		return err
	}
	store, err := openExperimentStore(deps, root)
	if err != nil {
		return err
	}
	comparison, err := store.Compare(context.Background(), *id, journal, deps.Now())
	if err != nil {
		return err
	}
	if _, err := store.SaveComparison(context.Background(), comparison); err != nil {
		return err
	}
	targetJob := strings.TrimSpace(*jobOverride)
	if targetJob == "" {
		targetJob = comparison.Winner
	}
	if targetJob == "" {
		return fmt.Errorf("experiment %s has no eligible winner: %s", *id, strings.Join(comparison.Reasons, "; "))
	}
	eligible := false
	for _, arm := range comparison.Arms {
		if arm.JobID == targetJob {
			if !arm.Eligible {
				return fmt.Errorf("job %s is not eligible: %s", targetJob, emptyDash(arm.Error))
			}
			eligible = true
			break
		}
	}
	if !eligible {
		return fmt.Errorf("job %s is not an arm of experiment %s", targetJob, *id)
	}
	job, err := journal.Get(context.Background(), targetJob)
	if err != nil {
		return err
	}
	if job.State == modelvariant.StateEvaluated {
		if job.Result == nil || job.Result.Evaluation == nil {
			return fmt.Errorf("job %s has no evaluation result", targetJob)
		}
		decision, err := modelvariant.Gate(*job.Result.Evaluation, job.Plan, modelvariant.GatePolicyFor(job.Plan))
		if err != nil {
			return err
		}
		if !decision.Pass {
			return fmt.Errorf("job %s no longer passes its gate: %s", targetJob, modelvariant.GateReasonSummary(decision))
		}
		job, err = journal.Transition(context.Background(), targetJob, modelvariant.StateEvaluated, modelvariant.StateQualified, "experiment comparison winner: "+modelvariant.GateReasonSummary(decision), "", "", deps.Now())
		if err != nil {
			return err
		}
	}
	if job.State != modelvariant.StateQualified {
		return fmt.Errorf("job %s is %s; experiment promotion requires an eligible evaluated or qualified arm", targetJob, job.State)
	}
	current, projection, err := promoteJob(deps, root, targetJob, *role, *variantID)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{
			"comparison": comparison, "job_id": targetJob, "variant": current, "serving_projection": projection,
		})
	}
	_, err = fmt.Fprintf(deps.Stdout, "promoted experiment %s winner %s\nvariant: %s\nrole: %s\nserving projection: %s\n", *id, targetJob, current.ID, current.Role, projection)
	return err
}

// multiFlag collects repeated string flags.
type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(value string) error {
	*m = append(*m, value)
	return nil
}

func shortDigest(value string) string {
	if len(value) <= 12 {
		return value
	}
	return value[:12]
}
