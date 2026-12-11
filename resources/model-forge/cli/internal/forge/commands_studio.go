package forge

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant/studio"
)

func studioCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "studio", Description: "Read-only operator view of jobs, experiments, variants, serving plans, and repairs", Subcommands: []cliapp.Command{
		{Name: "report", Description: "Render the transformation plane as text, JSON, or a self-contained HTML dashboard", Usage: "resource-model-forge studio report [--root PATH] [--format text|json|html] [--out PATH]", Run: func(args []string) error { return runStudioReport(deps, args) }},
		{Name: "drilldown", Description: "Align one experiment's held-out cases across its arms", Usage: "resource-model-forge studio drilldown --id ID [--root PATH] [--json]", Run: func(args []string) error { return runStudioDrilldown(deps, args) }},
	}}
}

func runStudioReport(deps Deps, args []string) error {
	fs := flag.NewFlagSet("studio report", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	format := fs.String("format", "text", "Output format: text, json, or html")
	outPath := fs.String("out", "", "Write the report to this path instead of stdout")
	asJSON := fs.Bool("json", false, "Shortcut for --format json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("studio report accepts no positional arguments")
	}
	if *asJSON {
		*format = "json"
	}
	formatValue := strings.ToLower(strings.TrimSpace(*format))
	if formatValue != "text" && formatValue != "json" && formatValue != "html" {
		return fmt.Errorf("unsupported studio format %q; use text, json, or html", *format)
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	report, err := studio.Build(context.Background(), root, deps.Now())
	if err != nil {
		return err
	}
	var body bytes.Buffer
	switch formatValue {
	case "json":
		if err := writeJSON(&body, report); err != nil {
			return err
		}
	case "html":
		if err := studio.RenderHTML(&body, report); err != nil {
			return err
		}
	default:
		if err := studio.RenderText(&body, report); err != nil {
			return err
		}
	}
	destination := strings.TrimSpace(*outPath)
	if destination == "" {
		_, err := deps.Stdout.Write(body.Bytes())
		return err
	}
	if err := writeBytesAtomic(destination, body.Bytes()); err != nil {
		return err
	}
	if formatValue == "json" {
		return writeJSON(deps.Stdout, map[string]any{"report": report, "path": destination})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "studio report written to %s\n", destination); err != nil {
		return err
	}
	return nil
}

func writeBytesAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		mode = info.Mode().Perm()
	}
	temp, err := os.CreateTemp(dir, ".studio-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func runStudioDrilldown(deps Deps, args []string) error {
	fs := flag.NewFlagSet("studio drilldown", flag.ContinueOnError)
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
	drilldown, err := studio.LoadDrilldown(context.Background(), root, *id, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, drilldown)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "experiment %s\nprimary: %s (lower is better: %t)\ncomparison: %s\n\n", drilldown.ExperimentID, drilldown.PrimaryMetric, drilldown.LowerIsBetter, shortDigest(drilldown.ComparisonDigest)); err != nil {
		return err
	}
	for _, arm := range drilldown.Arms {
		total, passed := 0, 0
		for _, evalCase := range drilldown.Cases {
			for _, caseArm := range evalCase.Arms {
				if caseArm.ArmID == arm.ArmID {
					total++
					if caseArm.Passed {
						passed++
					}
				}
			}
		}
		value := arm.Metrics[drilldown.PrimaryMetric]
		if _, err := fmt.Fprintf(deps.Stdout, "arm %-16s job %-28s %s=%-.4g cases=%d/%d eligible=%t\n", arm.ArmID, arm.JobID, drilldown.PrimaryMetric, value, passed, total, arm.Eligible); err != nil {
			return err
		}
		if arm.Statistics != nil {
			ci := ""
			if len(arm.Statistics.DeltaCI95) == 2 {
				ci = fmt.Sprintf(" CI95=[%.4g, %.4g]", arm.Statistics.DeltaCI95[0], arm.Statistics.DeltaCI95[1])
			}
			if _, err := fmt.Fprintf(deps.Stdout, "  cases W/L/T=%d/%d/%d delta=%.4g%s\n", arm.Statistics.Wins, arm.Statistics.Losses, arm.Statistics.Ties, arm.Statistics.Delta, ci); err != nil {
				return err
			}
		}
		if arm.Error != "" {
			if _, err := fmt.Fprintf(deps.Stdout, "  error: %s\n", arm.Error); err != nil {
				return err
			}
		}
	}
	if len(drilldown.Cases) == 0 {
		_, err := fmt.Fprintln(deps.Stdout, "no per-case evidence was recorded")
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "\n%-24s %-10s %s\n", "CASE", "BASE", "ARMS"); err != nil {
		return err
	}
	for _, evalCase := range drilldown.Cases {
		parts := make([]string, 0, len(evalCase.Arms))
		for _, arm := range evalCase.Arms {
			mark := "fail"
			if arm.Passed {
				mark = "pass"
			}
			parts = append(parts, arm.ArmID+"="+mark)
		}
		base := "fail"
		if evalCase.BasePassed {
			base = "pass"
		}
		if _, err := fmt.Fprintf(deps.Stdout, "%-24s %-10s %s\n", evalCase.CaseID, base, strings.Join(parts, " ")); err != nil {
			return err
		}
	}
	return nil
}
