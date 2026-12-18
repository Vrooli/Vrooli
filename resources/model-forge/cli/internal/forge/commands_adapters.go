package forge

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
	"github.com/vrooli/vrooli/packages/modelvariant/serving"
)

func adaptersCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "adapters", Description: "Inspect promoted text adapters and produce owner-specific serving recipes", Subcommands: []cliapp.Command{
		{Name: "list", Description: "List promoted adapters", Usage: "resource-model-forge adapters list [--root PATH] [--json]", Run: func(args []string) error { return runAdaptersList(deps, args) }},
		{Name: "show", Description: "Show one adapter and its target compatibility", Usage: "resource-model-forge adapters show --id ID [--root PATH] [--json]", Run: func(args []string) error { return runAdaptersShow(deps, args) }},
		{Name: "check", Description: "Check one serving target against an adapter", Usage: "resource-model-forge adapters check --id ID --target llama-cpp|ollama|vllm|ai-gateway [--root PATH] [--json]", Run: func(args []string) error { return runAdaptersCheck(deps, args) }},
		{Name: "register", Description: "Register a qualified adapter job explicitly", Usage: "resource-model-forge adapters register --job ID [--variant ID] [--root PATH] [--json]", Run: func(args []string) error { return runAdaptersRegister(deps, args) }},
		{Name: "materialize", Description: "Write the base+adapter serving recipe for one target", Usage: "resource-model-forge adapters materialize --id ID --target TARGET --base-model BASE [--model-id ID] [--out DIR] [--root PATH] [--json]", Run: func(args []string) error { return runAdaptersMaterialize(deps, args) }},
	}}
}

func openAdapterStore(deps Deps, root string) (*adaptercatalog.Store, error) {
	store, err := adaptercatalog.NewStore(root)
	if err != nil {
		return nil, err
	}
	store.Now = deps.Now
	return store, nil
}

func runAdaptersList(deps Deps, args []string) error {
	fs := flag.NewFlagSet("adapters list", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("adapters list accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openAdapterStore(deps, root)
	if err != nil {
		return err
	}
	items, err := store.List(context.Background())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, items)
	}
	if len(items) == 0 {
		_, err := fmt.Fprintln(deps.Stdout, "no adapters")
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-7s %-10s %-8s %-22s %s\n", "ADAPTER", "KIND", "FORMAT", "READY", "BASE", "TARGETS"); err != nil {
		return err
	}
	for _, item := range items {
		targets := make([]string, 0, len(item.Serving))
		for _, support := range item.Serving {
			if support.Mode == adaptercatalog.ModeHotLoad || support.Mode == adaptercatalog.ModeDerivedModel {
				targets = append(targets, string(support.Target)+":"+string(support.Mode))
			}
		}
		if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-7s %-10s %-8t %-22s %s\n", item.ID, item.Kind, item.Format, item.Ready, item.BaseModelID+"@"+shortDigest(item.BaseDigest), strings.Join(targets, ", ")); err != nil {
			return err
		}
	}
	return nil
}

func runAdaptersShow(deps Deps, args []string) error {
	fs := flag.NewFlagSet("adapters show", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Adapter id")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openAdapterStore(deps, root)
	if err != nil {
		return err
	}
	adapter, err := store.Get(context.Background(), *id)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, adapter)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "adapter %s (%s)\nformat: %s\nbase: %s @ %s\nrank: %d alpha: %d\nmodules: %s\nready: %t\n", adapter.ID, adapter.Kind, adapter.Format, adapter.BaseModelID, adapter.BaseDigest, adapter.Rank, adapter.Alpha, strings.Join(adapter.TargetModules, ","), adapter.Ready); err != nil {
		return err
	}
	if adapter.Pending != "" {
		if _, err := fmt.Fprintf(deps.Stdout, "pending: %s\n", adapter.Pending); err != nil {
			return err
		}
	}
	for _, support := range adapter.Serving {
		if _, err := fmt.Fprintf(deps.Stdout, "  %-12s %-14s %s\n", support.Target, support.Mode, support.Evidence); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(deps.Stdout, "artifact: %s\njob: %s\nvariant: %s\ndigest: %s\n", adapter.Artifact.Files[0].Path, adapter.JobID, adapter.VariantID, adapter.Digest)
	return err
}

func runAdaptersCheck(deps Deps, args []string) error {
	fs := flag.NewFlagSet("adapters check", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Adapter id")
	target := fs.String("target", "", "Serving target")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" || strings.TrimSpace(*target) == "" {
		return errors.New("--id and --target are required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openAdapterStore(deps, root)
	if err != nil {
		return err
	}
	adapter, err := store.Get(context.Background(), *id)
	if err != nil {
		return err
	}
	support := adaptercatalog.SupportFor(adapter.Kind, adapter.Format, adaptercatalog.Target(*target))
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"adapter": adapter, "support": support})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%s on %s: %s\n%s\n", adapter.ID, support.Target, support.Mode, support.Evidence); err != nil {
		return err
	}
	for _, note := range support.Notes {
		if _, err := fmt.Fprintf(deps.Stdout, "  note: %s\n", note); err != nil {
			return err
		}
	}
	if len(support.Command) > 0 {
		if _, err := fmt.Fprintf(deps.Stdout, "  command template: %s\n", strings.Join(support.Command, " ")); err != nil {
			return err
		}
	}
	if support.Mode == adaptercatalog.ModeMergeRequired || support.Mode == adaptercatalog.ModeUnsupported || support.Mode == adaptercatalog.ModeViaProvider {
		return fmt.Errorf("adapter %s cannot be served directly on %s (%s)", adapter.ID, support.Target, support.Mode)
	}
	return nil
}

func runAdaptersRegister(deps Deps, args []string) error {
	fs := flag.NewFlagSet("adapters register", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "Qualified adapter job")
	variantID := fs.String("variant", "", "Adapter/variant id (defaults to the job id)")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*jobID) == "" {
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
	if job.State != modelvariant.StateQualified {
		return fmt.Errorf("job %s is %s; adapters register requires qualified", *jobID, job.State)
	}
	if job.Result == nil || job.Result.Artifact == nil {
		return errors.New("qualified job is missing its artifact")
	}
	id := strings.TrimSpace(*variantID)
	if id == "" {
		id = job.Plan.JobID
	}
	adapter, err := adaptercatalog.FromPlan(job.Plan, *job.Result.Artifact, adaptercatalog.FromPlanOptions{
		VariantID: id, Now: deps.Now(), VerifyArtifact: true,
	})
	if err != nil {
		return err
	}
	store, err := openAdapterStore(deps, root)
	if err != nil {
		return err
	}
	registered, err := store.Register(context.Background(), adapter)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, registered)
	}
	_, err = fmt.Fprintf(deps.Stdout, "registered adapter %s (%s) for base %s\n", registered.ID, registered.Format, registered.BaseModelID)
	return err
}

func runAdaptersMaterialize(deps Deps, args []string) error {
	fs := flag.NewFlagSet("adapters materialize", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Adapter id")
	target := fs.String("target", "", "Serving target: llama-cpp, ollama, vllm")
	baseModel := fs.String("base-model", "", "Runtime base: Ollama tag, absolute base GGUF, or vLLM model id")
	modelID := fs.String("model-id", "", "Derived or hot-loaded model alias")
	outDir := fs.String("out", "", "Directory for the recipe and generated files")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" || strings.TrimSpace(*target) == "" || strings.TrimSpace(*baseModel) == "" {
		return errors.New("--id, --target, and --base-model are required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openAdapterStore(deps, root)
	if err != nil {
		return err
	}
	adapter, err := store.Get(context.Background(), *id)
	if err != nil {
		return err
	}
	outputDir := strings.TrimSpace(*outDir)
	if outputDir == "" {
		outputDir = filepath.Join(root, "catalog", "adapters", safeDirName(adapter.ID)+"-"+*target)
	}
	recipe, path, err := serving.PlanAdapterRecipe(adapter, serving.AdapterRecipeOptions{
		Target: adaptercatalog.Target(*target), BaseModel: *baseModel, ModelID: *modelID,
		OutputDir: outputDir, Now: deps.Now,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"recipe": recipe, "path": path})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "adapter recipe for %s on %s (%s)\nrecipe: %s\ncommand: %s\n", adapter.ID, recipe.Target, recipe.Mode, path, strings.Join(recipe.Command, " ")); err != nil {
		return err
	}
	for _, file := range recipe.Files {
		if _, err := fmt.Fprintf(deps.Stdout, "  file: %s (%s)\n", file.Path, file.Kind); err != nil {
			return err
		}
	}
	for _, note := range recipe.Notes {
		if _, err := fmt.Fprintf(deps.Stdout, "  note: %s\n", note); err != nil {
			return err
		}
	}
	return nil
}
