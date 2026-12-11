package forge

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant"
)

func plansCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "plans", Description: "Build, validate, and explain immutable transformation plans", Subcommands: []cliapp.Command{
		{Name: "create", Description: "Build a validated plan from an input JSON", Usage: "resource-model-forge plans create --input PATH --out PATH [--catalog PATH] [--dataset PATH] [--recipe ID] [--json]", Run: func(args []string) error { return runPlansCreate(deps, args) }},
		{Name: "validate", Description: "Validate a plan and print its identity", Usage: "resource-model-forge plans validate --file PATH [--json]", Run: func(args []string) error { return runPlansValidate(deps, args) }},
		{Name: "explain", Description: "Resolve exact engine argv and toolchain readiness", Usage: "resource-model-forge plans explain --file PATH [--strict] [--json]", Run: func(args []string) error { return runPlansExplain(deps, args) }},
		{Name: "estimate-capacity", Description: "Estimate training/transform RAM, VRAM, and disk peaks", Usage: "resource-model-forge plans estimate-capacity --file PATH [--json]", Run: func(args []string) error { return runPlansEstimateCapacity(deps, args) }},
		{Name: "pin-tools", Description: "Pin every tool executable by digest and write a toolchain receipt", Usage: "resource-model-forge plans pin-tools --file PATH --out PATH [--receipt PATH] [--platform OS/ARCH] [--gpu|--no-gpu] [--json]", Run: func(args []string) error { return runPlansPinTools(deps, args) }},
	}}
}

func runPlansCreate(deps Deps, args []string) error {
	fs := flag.NewFlagSet("plans create", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	inputPath := fs.String("input", "", "Plan input JSON")
	outPath := fs.String("out", "", "Write the validated plan here")
	catalogPath := fs.String("catalog", "", "Optional recipe catalog")
	datasetPath := fs.String("dataset", "", "Optional dataset manifest override")
	recipeID := fs.String("recipe", "", "Optional recipe id override")
	skipFiles := fs.Bool("skip-file-verification", false, "Do not verify pinned inputs on this host")
	verifyDigests := fs.Bool("verify-digests", false, "Rehash large pinned inputs (slow)")
	asJSON := fs.Bool("json", false, "Emit the plan JSON to stdout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *inputPath == "" || *outPath == "" {
		return errors.New("--input and --out are required and positional arguments are not accepted")
	}
	var in planInput
	if err := readJSON(*inputPath, &in); err != nil {
		return err
	}
	if strings.TrimSpace(*recipeID) != "" {
		in.RecipeID = *recipeID
	}
	if strings.TrimSpace(*datasetPath) != "" {
		dataset, err := loadDataset(*datasetPath)
		if err != nil {
			return err
		}
		in.Dataset = &dataset
	}
	cat, err := loadCatalog(*catalogPath)
	if err != nil {
		return err
	}
	build := in.buildInput(cat)
	build.Now = deps.Now()
	plan, err := modelvariant.BuildPlan(build)
	if err != nil {
		return err
	}
	if !*skipFiles {
		if err := modelvariant.VerifyPlanFiles(plan, *verifyDigests); err != nil {
			return err
		}
	}
	if err := writeJSONFile(*outPath, plan); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, plan)
	}
	_, err = fmt.Fprintf(deps.Stdout, "plan %s written to %s\nrecipe: %s (%s)\nsteps: %d\ntools: %s\nplan sha256: %s\n", plan.JobID, *outPath, plan.Recipe.ID, plan.Recipe.Kind, len(plan.Steps), strings.Join(plan.SortedToolNames(), ", "), plan.PlanSHA256)
	return err
}

func runPlansValidate(deps Deps, args []string) error {
	fs := flag.NewFlagSet("plans validate", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Plan JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" {
		return errors.New("--file is required and positional arguments are not accepted")
	}
	plan, err := readPlan(*path)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{
			"status": "pass", "job_id": plan.JobID, "plan_sha256": plan.PlanSHA256,
			"recipe": plan.Recipe.ID, "kind": plan.Recipe.Kind, "steps": len(plan.Steps),
			"tools": plan.SortedToolNames(), "output": plan.Output,
		})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "plan %s is valid\nrecipe: %s (%s)\nplan sha256: %s\nsteps: %d\ntools: %s\noutput: %s (%s/%s)\n", plan.JobID, plan.Recipe.ID, plan.Recipe.Kind, plan.PlanSHA256, len(plan.Steps), strings.Join(plan.SortedToolNames(), ", "), plan.Output.Path, plan.Output.Kind, plan.Output.Format); err != nil {
		return err
	}
	return nil
}

type explainStep struct {
	Step       modelvariant.Step        `json:"step"`
	Invocation *modelvariant.Invocation `json:"invocation,omitempty"`
	Error      string                   `json:"error,omitempty"`
}

type explainResult struct {
	JobID      string                         `json:"job_id"`
	PlanSHA256 string                         `json:"plan_sha256"`
	Ready      bool                           `json:"ready"`
	Steps      []explainStep                  `json:"steps"`
	Toolchains []modelvariant.ToolchainReport `json:"toolchains"`
	Warnings   []string                       `json:"warnings,omitempty"`
}

func runPlansExplain(deps Deps, args []string) error {
	fs := flag.NewFlagSet("plans explain", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Plan JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	strict := fs.Bool("strict", false, "Fail when a toolchain is not ready")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" {
		return errors.New("--file is required and positional arguments are not accepted")
	}
	plan, err := readPlan(*path)
	if err != nil {
		return err
	}
	root, err := resolveRoot(deps, "")
	if err != nil {
		return err
	}
	datasetFilePinsPath := filepath.Join(root, "artifacts", plan.JobID, "dataset-file-pins.json")
	result := explainResult{JobID: plan.JobID, PlanSHA256: plan.PlanSHA256, Ready: true}
	seenEngines := map[string]bool{}
	for _, step := range plan.Steps {
		entry := explainStep{Step: step}
		invocation, err := deps.Registry.BuildStepWithOptions(plan, step, modelvariant.StepOptions{
			DatasetFilePinsPath: datasetFilePinsPath,
			Env:                 stepToolEnvironment(deps, step),
		})
		if err != nil {
			entry.Error = err.Error()
			result.Ready = false
		} else {
			entry.Invocation = &invocation
		}
		result.Steps = append(result.Steps, entry)
		if !seenEngines[step.Engine] {
			seenEngines[step.Engine] = true
			engine, err := deps.Registry.Resolve(step.Engine)
			if err != nil {
				result.Warnings = append(result.Warnings, err.Error())
				result.Ready = false
				continue
			}
			report := engine.Probe(deps.Env)
			result.Toolchains = append(result.Toolchains, report)
			if !report.Ready {
				result.Ready = false
			}
		}
	}
	if *asJSON {
		if err := writeJSON(deps.Stdout, result); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(deps.Stdout, "plan %s (%s)\n", plan.JobID, plan.PlanSHA256); err != nil {
			return err
		}
		for _, entry := range result.Steps {
			if entry.Error != "" {
				if _, err := fmt.Fprintf(deps.Stdout, "step %s: UNAVAILABLE: %s\n", entry.Step.ID, entry.Error); err != nil {
					return err
				}
				continue
			}
			invocation := entry.Invocation
			if _, err := fmt.Fprintf(deps.Stdout, "step %s: %s", entry.Step.ID, invocation.Executable); err != nil {
				return err
			}
			for _, arg := range invocation.Args {
				if _, err := fmt.Fprintf(deps.Stdout, " %s", arg); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintln(deps.Stdout); err != nil {
				return err
			}
		}
		for _, report := range result.Toolchains {
			if _, err := fmt.Fprintf(deps.Stdout, "engine %s: ready=%t\n", report.Engine, report.Ready); err != nil {
				return err
			}
			for _, tool := range report.Tools {
				if _, err := fmt.Fprintf(deps.Stdout, "  %s: found=%t %s %s\n", tool.Name, tool.Found, tool.Executable, tool.Message); err != nil {
					return err
				}
			}
		}
	}
	if *strict && !result.Ready {
		return errors.New("plan is not executable on this host: one or more toolchains are unavailable")
	}
	return nil
}

func runPlansEstimateCapacity(deps Deps, args []string) error {
	fs := flag.NewFlagSet("plans estimate-capacity", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Plan JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" {
		return errors.New("--file is required and positional arguments are not accepted")
	}
	plan, err := readPlan(*path)
	if err != nil {
		return err
	}
	estimate, err := modelvariant.EstimateCapacity(plan)
	if err != nil {
		return err
	}
	effective, _, err := modelvariant.EffectiveCapacity(plan)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{
			"job_id": plan.JobID, "recipe": plan.Recipe.ID, "kind": plan.Recipe.Kind,
			"estimate": estimate, "effective_capacity": effective,
		})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "job %s\nrecipe: %s (%s)\n", plan.JobID, plan.Recipe.ID, plan.Recipe.Kind); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "RAM  %d MiB\nVRAM %d MiB\nDisk %d MiB\nGPU required: %t\n", estimate.RAMPeakBytes>>20, estimate.VRAMPeakBytes>>20, estimate.DiskPeakBytes>>20, estimate.GPURequired); err != nil {
		return err
	}
	for _, component := range estimate.Breakdown {
		if _, err := fmt.Fprintf(deps.Stdout, "  %-6s %-28s %8d MiB  %s\n", component.Target, component.Name, component.Bytes>>20, component.Basis); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(deps.Stdout, "assumptions:"); err != nil {
		return err
	}
	for _, assumption := range estimate.Assumptions {
		if _, err := fmt.Fprintf(deps.Stdout, "  - %s\n", assumption); err != nil {
			return err
		}
	}
	return nil
}

func runPlansPinTools(deps Deps, args []string) error {
	fs := flag.NewFlagSet("plans pin-tools", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Input plan JSON")
	outPath := fs.String("out", "", "Output pinned plan JSON")
	receiptPath := fs.String("receipt", "", "Toolchain receipt path (default: <out>.toolchain.json)")
	platform := fs.String("platform", runtime.GOOS+"/"+runtime.GOARCH, "Host platform as OS/ARCH")
	gpu := fs.Bool("gpu", false, "Assert a usable GPU is present")
	noGPU := fs.Bool("no-gpu", false, "Assert no GPU is present")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" || *outPath == "" {
		return errors.New("--file and --out are required and positional arguments are not accepted")
	}
	if *gpu && *noGPU {
		return errors.New("--gpu and --no-gpu are mutually exclusive")
	}
	plan, err := readPlan(*path)
	if err != nil {
		return err
	}
	detected := detectGPU(deps, *gpu, *noGPU)
	receipt, err := modelvariant.BuildToolchainReceipt(plan, deps.Registry, deps.Env, *platform, detected, deps.Now())
	if err != nil {
		return err
	}
	if !receipt.Ready {
		var details []string
		for _, tool := range receipt.Tools {
			if !tool.Found {
				details = append(details, tool.Tool+": "+tool.Message)
			}
		}
		return fmt.Errorf("toolchain is not ready: %s", strings.Join(details, "; "))
	}
	pinned, receipt, err := modelvariant.PinPlanTools(plan, receipt)
	if err != nil {
		return err
	}
	if err := writeJSONFile(*outPath, pinned); err != nil {
		return err
	}
	receiptFile := strings.TrimSpace(*receiptPath)
	if receiptFile == "" {
		receiptFile = *outPath + ".toolchain.json"
	}
	if err := writeJSONFile(receiptFile, receipt); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{
			"plan": pinned, "receipt": receipt, "plan_path": *outPath, "receipt_path": receiptFile,
		})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "pinned plan %s written to %s\nplan sha256: %s\ntoolchain receipt: %s\ntools: %d pinned\n", pinned.JobID, *outPath, pinned.PlanSHA256, receiptFile, len(pinned.Tools)); err != nil {
		return err
	}
	for _, tool := range pinned.Tools {
		if _, err := fmt.Fprintf(deps.Stdout, "  %-18s %s %s\n", tool.Name, tool.SHA256[:12], tool.Executable); err != nil {
			return err
		}
	}
	return nil
}
