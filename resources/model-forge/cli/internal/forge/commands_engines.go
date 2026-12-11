package forge

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant"
)

func enginesCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "engines", Description: "Inspect engine coverage and toolchain readiness", Subcommands: []cliapp.Command{
		{Name: "list", Description: "List engines and supported recipe kinds", Usage: "resource-model-forge engines list [--json]", Run: func(args []string) error { return runEnginesList(deps, args) }},
		{Name: "doctor", Description: "Probe every engine toolchain", Usage: "resource-model-forge engines doctor [--strict] [--json]", Run: func(args []string) error { return runEnginesDoctor(deps, args) }},
		{Name: "qualify", Description: "Check platform, GPU, and toolchain for one recipe", Usage: "resource-model-forge engines qualify --recipe ID [--gpu|--no-gpu] [--platform OS/ARCH] [--write-receipt PATH] [--allow-unqualified] [--json]", Run: func(args []string) error { return runEnginesQualify(deps, args) }},
	}}
}

func runEnginesList(deps Deps, args []string) error {
	fs := flag.NewFlagSet("engines list", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("engines list accepts no positional arguments")
	}
	type engineRow struct {
		Name  string   `json:"name"`
		Kinds []string `json:"kinds"`
	}
	rows := make([]engineRow, 0, 7)
	for _, name := range deps.Registry.Names() {
		engine, err := deps.Registry.Resolve(name)
		if err != nil {
			return err
		}
		row := engineRow{Name: name}
		for _, kind := range []modelvariant.RecipeKind{
			modelvariant.KindQuantize, modelvariant.KindLoRASFT, modelvariant.KindQLoRASFT,
			modelvariant.KindAbliterate, modelvariant.KindMerge, modelvariant.KindExport, modelvariant.KindDistill,
			modelvariant.KindAudioCTCLoRA,
		} {
			if engine.Supports(kind) {
				row.Kinds = append(row.Kinds, string(kind))
			}
		}
		rows = append(rows, row)
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"engines": rows})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-18s %s\n", "ENGINE", "KINDS"); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(deps.Stdout, "%-18s %s\n", row.Name, strings.Join(row.Kinds, ", ")); err != nil {
			return err
		}
	}
	return nil
}

func runEnginesDoctor(deps Deps, args []string) error {
	fs := flag.NewFlagSet("engines doctor", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	asJSON := fs.Bool("json", false, "Emit JSON")
	strict := fs.Bool("strict", false, "Fail when any toolchain is unavailable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("engines doctor accepts no positional arguments")
	}
	reports := deps.Registry.ProbeAll(deps.Env)
	ready := true
	for _, report := range reports {
		if !report.Ready {
			ready = false
		}
	}
	if *asJSON {
		if err := writeJSON(deps.Stdout, map[string]any{"ready": ready, "engines": reports}); err != nil {
			return err
		}
	} else {
		for _, report := range reports {
			if _, err := fmt.Fprintf(deps.Stdout, "engine %s: ready=%t\n", report.Engine, report.Ready); err != nil {
				return err
			}
			for _, tool := range report.Tools {
				if _, err := fmt.Fprintf(deps.Stdout, "  %s: found=%t %s %s\n", tool.Name, tool.Found, tool.Executable, tool.Message); err != nil {
					return err
				}
			}
			for _, note := range report.Notes {
				if _, err := fmt.Fprintf(deps.Stdout, "  note: %s\n", note); err != nil {
					return err
				}
			}
		}
	}
	if *strict && !ready {
		return errors.New("one or more engine toolchains are unavailable")
	}
	return nil
}

func runEnginesQualify(deps Deps, args []string) error {
	fs := flag.NewFlagSet("engines qualify", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	recipeID := fs.String("recipe", "", "Recipe id to qualify")
	gpu := fs.Bool("gpu", false, "Assert a usable GPU is present")
	noGPU := fs.Bool("no-gpu", false, "Assert no GPU is present")
	platform := fs.String("platform", runtime.GOOS+"/"+runtime.GOARCH, "Host platform as OS/ARCH")
	writeReceipt := fs.String("write-receipt", "", "Write a toolchain receipt for this host")
	allowUnqualified := fs.Bool("allow-unqualified", false, "Exit successfully even when the recipe is not qualified")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*recipeID) == "" {
		return errors.New("--recipe is required and positional arguments are not accepted")
	}
	if *gpu && *noGPU {
		return errors.New("--gpu and --no-gpu are mutually exclusive")
	}
	catalog, err := loadCatalog("")
	if err != nil {
		return err
	}
	recipe, err := catalog.Resolve(*recipeID)
	if err != nil {
		return err
	}
	detected := detectGPU(deps, *gpu, *noGPU)
	qualification := modelvariant.Qualify(deps.Registry, recipe, deps.Env, *platform, detected)
	var receipt modelvariant.ToolchainReceipt
	receiptPath := strings.TrimSpace(*writeReceipt)
	if receiptPath != "" {
		plan := modelvariant.Plan{
			Schema: modelvariant.Schema, Recipe: recipe,
			Steps: []modelvariant.Step{{ID: "probe", Operation: string(recipe.Kind), Engine: recipe.Engine, Tool: recipe.Engine}},
		}
		// The receipt is independent of a specific plan, so use a stable
		// placeholder plan identity; the tools and host facts are the evidence.
		plan.PlanSHA256 = strings.Repeat("0", 64)
		built, err := modelvariant.BuildToolchainReceipt(plan, deps.Registry, deps.Env, *platform, detected, deps.Now())
		if err != nil {
			return err
		}
		receipt = built
		if err := writeJSONFile(receiptPath, receipt); err != nil {
			return err
		}
	}
	if *asJSON {
		if receiptPath == "" {
			if err := writeJSON(deps.Stdout, qualification); err != nil {
				return err
			}
		} else if err := writeJSON(deps.Stdout, map[string]any{
			"qualification": qualification, "toolchain_receipt": receipt, "toolchain_receipt_path": receiptPath,
		}); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(deps.Stdout, "engine %s for recipe %s (%s)\nplatform: %s (supported=%t)\ngpu required: %t (detected=%t)\nready: %t\n", qualification.Engine, qualification.RecipeID, qualification.Kind, qualification.Platform, qualification.PlatformSupported, qualification.GPURequired, qualification.GPUDetected, qualification.Ready); err != nil {
			return err
		}
		for _, issue := range qualification.Issues {
			if _, err := fmt.Fprintf(deps.Stdout, "  issue %s: %s\n", issue.Code, issue.Message); err != nil {
				return err
			}
			if issue.Remediation != "" {
				if _, err := fmt.Fprintf(deps.Stdout, "    fix: %s\n", issue.Remediation); err != nil {
					return err
				}
			}
		}
		for _, note := range qualification.Notes {
			if _, err := fmt.Fprintf(deps.Stdout, "  note: %s\n", note); err != nil {
				return err
			}
		}
		if receiptPath != "" {
			if _, err := fmt.Fprintf(deps.Stdout, "toolchain receipt: %s\n", receiptPath); err != nil {
				return err
			}
		}
	}
	if !qualification.Ready && !*allowUnqualified {
		return fmt.Errorf("recipe %s is not qualified on %s", qualification.RecipeID, qualification.Platform)
	}
	return nil
}

func detectGPU(deps Deps, forceGPU, forceNoGPU bool) bool {
	if forceNoGPU {
		return false
	}
	if forceGPU {
		return true
	}
	if value := strings.TrimSpace(deps.Getenv("MODEL_FORGE_GPU_AVAILABLE")); value != "" {
		return strings.EqualFold(value, "true") || value == "1"
	}
	if deps.Env.LookPath == nil {
		return false
	}
	_, err := deps.Env.LookPath("nvidia-smi")
	return err == nil
}

type doctorReport struct {
	Status     string                         `json:"status"`
	DataRoot   string                         `json:"data_root"`
	Writable   bool                           `json:"writable"`
	Catalog    int                            `json:"catalog_recipes"`
	Toolchains []modelvariant.ToolchainReport `json:"toolchains"`
	Ready      bool                           `json:"ready"`
	Warnings   []string                       `json:"warnings,omitempty"`
}

func runDoctor(deps Deps, args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("doctor accepts no positional arguments")
	}
	report, err := buildDoctorReport(deps, *rootFlag)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, report)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "model-forge: %s\ndata root: %s (writable=%t)\nrecipes: %d\n", report.Status, report.DataRoot, report.Writable, report.Catalog); err != nil {
		return err
	}
	for _, toolchain := range report.Toolchains {
		if _, err := fmt.Fprintf(deps.Stdout, "engine %s: ready=%t\n", toolchain.Engine, toolchain.Ready); err != nil {
			return err
		}
	}
	for _, warning := range report.Warnings {
		if _, err := fmt.Fprintf(deps.Stdout, "warning: %s\n", warning); err != nil {
			return err
		}
	}
	if !report.Ready {
		return errors.New("model-forge is not ready")
	}
	return nil
}

func runHealth(deps Deps, args []string) error {
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("health accepts no positional arguments")
	}
	report, err := buildDoctorReport(deps, *rootFlag)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"status": report.Status, "ready": report.Ready, "data_root": report.DataRoot, "recipes": report.Catalog})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "model-forge %s (recipes=%d, data_root=%s)\n", report.Status, report.Catalog, report.DataRoot); err != nil {
		return err
	}
	if !report.Ready {
		return errors.New("model-forge readiness probe failed")
	}
	return nil
}

func buildDoctorReport(deps Deps, rootFlag string) (doctorReport, error) {
	cat, err := loadCatalog("")
	if err != nil {
		return doctorReport{}, err
	}
	root, err := resolveRoot(deps, rootFlag)
	if err != nil {
		return doctorReport{}, err
	}
	report := doctorReport{Status: "pass", DataRoot: root, Catalog: len(cat.Recipes), Ready: true}
	if err := os.MkdirAll(root, 0o700); err != nil {
		report.Status = "fail"
		report.Ready = false
		report.Warnings = append(report.Warnings, "data root is not creatable: "+err.Error())
	} else {
		probe := filepath.Join(root, ".doctor-write-probe")
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			report.Status = "fail"
			report.Ready = false
			report.Warnings = append(report.Warnings, "data root is not writable: "+err.Error())
		} else {
			report.Writable = true
			_ = os.Remove(probe)
		}
	}
	report.Toolchains = deps.Registry.ProbeAll(deps.Env)
	for _, toolchain := range report.Toolchains {
		if !toolchain.Ready {
			report.Warnings = append(report.Warnings, fmt.Sprintf("engine %s is not ready on this host", toolchain.Engine))
		}
	}
	if !report.Writable {
		report.Status = "fail"
	}
	return report, nil
}
