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
	"github.com/vrooli/vrooli/packages/modelvariant/datasetbuild"
	"github.com/vrooli/vrooli/packages/modelvariant/ingest"
)

func datasetsCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "datasets", Description: "Ingest sources, build, inspect, and validate immutable training datasets", Subcommands: []cliapp.Command{
		{Name: "validate", Description: "Validate a dataset manifest and its splits", Usage: "resource-model-forge datasets validate --file PATH [--json]", Run: func(args []string) error { return runDatasetValidate(deps, args) }},
		{Name: "verify", Description: "Re-hash split files and the rights receipt", Usage: "resource-model-forge datasets verify --file PATH [--fast] [--json]", Run: func(args []string) error { return runDatasetVerify(deps, args) }},
		{Name: "inspect", Description: "Show the identity, splits, and scrub status of a dataset", Usage: "resource-model-forge datasets inspect --file PATH [--json]", Run: func(args []string) error { return runDatasetInspect(deps, args) }},
		{Name: "pin", Description: "Resolve one split to the exact pin a plan uses", Usage: "resource-model-forge datasets pin --file PATH --split train [--json]", Run: func(args []string) error { return runDatasetPin(deps, args) }},
		{Name: "ingest", Description: "Normalize git history, Agent Manager transcripts, text, or a pinned command into canonical rows", Usage: "resource-model-forge datasets ingest --spec PATH [--out DIR] [--build] [--license-reviewed] [--scrub reject|redact] [--json]", Run: func(args []string) error { return runDatasetIngest(deps, args) }},
		{Name: "build", Description: "Build a deterministic, rights-pinned dataset from a spec", Usage: "resource-model-forge datasets build --spec PATH [--out DIR] [--json]", Run: func(args []string) error { return runDatasetBuild(deps, args) }},
		{Name: "scan", Description: "Scan structured rows for PII and secrets without writing", Usage: "resource-model-forge datasets scan [--show-values] [--json] FILE...", Run: func(args []string) error { return runDatasetScan(deps, args) }},
	}}
}

func runDatasetValidate(deps Deps, args []string) error {
	fs := flag.NewFlagSet("datasets validate", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Dataset manifest JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" {
		return errors.New("--file is required and positional arguments are not accepted")
	}
	manifest, err := loadDataset(*path)
	if err != nil {
		return err
	}
	digest, err := modelvariant.DatasetDigest(manifest)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"status": "pass", "id": manifest.ID, "revision": manifest.Revision, "manifest_sha256": digest, "splits": splitNames(manifest)})
	}
	_, err = fmt.Fprintf(deps.Stdout, "dataset %s@%s is valid\nmanifest sha256: %s\nsplits: %v\n", manifest.ID, manifest.Revision, digest, splitNames(manifest))
	return err
}

func runDatasetVerify(deps Deps, args []string) error {
	fs := flag.NewFlagSet("datasets verify", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Dataset manifest JSON")
	fast := fs.Bool("fast", false, "Skip content hashes and check only shape and byte length")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" {
		return errors.New("--file is required and positional arguments are not accepted")
	}
	manifest, err := loadDataset(*path)
	if err != nil {
		return err
	}
	if err := modelvariant.VerifyDatasetFiles(manifest, !*fast); err != nil {
		return err
	}
	digest, err := modelvariant.DatasetDigest(manifest)
	if err != nil {
		return err
	}
	files, bytes := 0, int64(0)
	for _, split := range manifest.Splits {
		files += len(split.Files)
		for _, file := range split.Files {
			bytes += file.Bytes
		}
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{
			"status": "pass", "id": manifest.ID, "revision": manifest.Revision,
			"manifest_sha256": digest, "files": files, "bytes": bytes, "digests_verified": !*fast,
		})
	}
	_, err = fmt.Fprintf(deps.Stdout, "dataset %s@%s verified: %d files, %d bytes (digests=%t)\nmanifest sha256: %s\n", manifest.ID, manifest.Revision, files, bytes, !*fast, digest)
	return err
}

func runDatasetInspect(deps Deps, args []string) error {
	fs := flag.NewFlagSet("datasets inspect", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Dataset manifest JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" {
		return errors.New("--file is required and positional arguments are not accepted")
	}
	manifest, err := loadDataset(*path)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, manifest)
	}
	digest, _ := modelvariant.DatasetDigest(manifest)
	if _, err := fmt.Fprintf(deps.Stdout, "Dataset: %s @ %s\nSource: %s\nLicense: %s\nManifest sha256: %s\n\n", manifest.ID, manifest.Revision, manifest.Source, manifest.License, digest); err != nil {
		return err
	}
	for _, name := range splitNames(manifest) {
		split := manifest.Splits[name]
		if _, err := fmt.Fprintf(deps.Stdout, "Split %s: %d files\n", name, len(split.Files)); err != nil {
			return err
		}
		for _, file := range split.Files {
			if _, err := fmt.Fprintf(deps.Stdout, "  %s (%d bytes, sha256 %s)\n", file.Path, file.Bytes, file.SHA256); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprintf(deps.Stdout, "\nScrub: pii=%t secrets=%t dedup=%t license_reviewed=%t reviewer=%s\n", manifest.Scrub.PIIRemoved, manifest.Scrub.SecretsRemoved, manifest.Scrub.Deduplicated, manifest.Scrub.LicenseReviewed, manifest.Scrub.Reviewer); err != nil {
		return err
	}
	return nil
}

func runDatasetPin(deps Deps, args []string) error {
	fs := flag.NewFlagSet("datasets pin", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Dataset manifest JSON")
	split := fs.String("split", "train", "Split to pin")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" {
		return errors.New("--file is required and positional arguments are not accepted")
	}
	manifest, err := loadDataset(*path)
	if err != nil {
		return err
	}
	pin, err := modelvariant.BuildDatasetPin(manifest, *split)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, pin)
	}
	_, err = fmt.Fprintf(deps.Stdout, "dataset: %s@%s split=%s\nmanifest sha256: %s\nrights: %s (sha256 %s)\nfiles: %d\n", pin.ID, pin.Revision, pin.Split, pin.ManifestSHA256, pin.RightsRef, pin.RightsSHA256, len(pin.Files))
	return err
}

func runDatasetIngest(deps Deps, args []string) error {
	fs := flag.NewFlagSet("datasets ingest", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	specPath := fs.String("spec", "", "Ingest spec JSON")
	outDir := fs.String("out", "", "Optional canonical rows output directory override")
	doBuild := fs.Bool("build", false, "Build the dataset immediately after ingestion")
	datasetOut := fs.String("dataset-out", "", "Optional dataset build output directory override")
	licenseReviewed := fs.Bool("license-reviewed", false, "Attest that the source license was reviewed")
	scrubMode := fs.String("scrub", "", "Override the build scrub mode: reject or redact")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *specPath == "" {
		return errors.New("--spec is required and positional arguments are not accepted")
	}
	var spec ingest.Spec
	if err := readJSON(*specPath, &spec); err != nil {
		return err
	}
	if strings.TrimSpace(*outDir) != "" {
		spec.OutputDir = *outDir
	}
	report, err := ingest.Run(context.Background(), spec, deps.Now())
	if err != nil {
		return err
	}
	if report.RowsAdded == 0 && (*doBuild || spec.Build != nil) {
		if *asJSON {
			return writeJSON(deps.Stdout, map[string]any{
				"ingest": report, "build_skipped": "no new rows in this incremental run",
			})
		}
		_, err := fmt.Fprintf(deps.Stdout, "ingested %s: no new rows; dataset build skipped\nrows: %s (%d retained)\n", report.ID, report.RowsPath, report.RowsRetained)
		return err
	}
	var buildSpec *datasetbuild.Spec
	var manifest *modelvariant.DatasetManifest
	var buildReport *datasetbuild.Report
	specPathOut := ""
	if *doBuild || spec.Build != nil {
		built, err := datasetSpecFromIngest(spec, report, *datasetOut, *licenseReviewed, *scrubMode)
		if err != nil {
			return err
		}
		specPathOut = filepath.Join(spec.OutputDir, "dataset-spec.json")
		if err := writeJSONFile(specPathOut, built); err != nil {
			return err
		}
		buildSpec = &built
	}
	if *doBuild {
		builtManifest, builtReport, err := datasetbuild.Build(*buildSpec, deps.Now())
		if err != nil {
			return err
		}
		manifest = &builtManifest
		buildReport = &builtReport
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{
			"ingest": report, "dataset_spec": buildSpec, "dataset_spec_path": specPathOut,
			"manifest": manifest, "build_report": buildReport,
		})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "ingested %s: %d new rows in %d bytes (%d total)\nrows: %s\nrows sha256: %s\n", report.ID, report.RowsAdded, report.Bytes, report.Rows, report.RowsPath, report.RowsSHA256); err != nil {
		return err
	}
	if report.Duplicates > 0 || report.Skipped > 0 {
		if _, err := fmt.Fprintf(deps.Stdout, "deduplicated: %d, skipped: %d\n", report.Duplicates, report.Skipped); err != nil {
			return err
		}
	}
	for _, source := range report.Sources {
		if _, err := fmt.Fprintf(deps.Stdout, "  %s: %d rows from %s\n", source.Kind, source.Rows, source.Path); err != nil {
			return err
		}
	}
	if specPathOut != "" {
		if _, err := fmt.Fprintf(deps.Stdout, "dataset spec: %s\n", specPathOut); err != nil {
			return err
		}
	}
	if manifest != nil {
		if _, err := fmt.Fprintf(deps.Stdout, "dataset %s@%s built at %s\nmanifest sha256: %s\n", manifest.ID, manifest.Revision, buildReport.ManifestPath, buildReport.ManifestSHA256); err != nil {
			return err
		}
		for _, name := range splitNames(*manifest) {
			split := buildReport.Splits[name]
			if _, err := fmt.Fprintf(deps.Stdout, "  %s: %d rows, %d groups\n", name, split.Rows, split.Groups); err != nil {
				return err
			}
		}
		if len(buildReport.Redactions) > 0 {
			if _, err := fmt.Fprintf(deps.Stdout, "  redactions: %s\n", datasetbuild.DescribeFindingsFromCounts(buildReport.Redactions)); err != nil {
				return err
			}
		}
	}
	return nil
}

func datasetSpecFromIngest(spec ingest.Spec, report ingest.Report, datasetOut string, licenseReviewed bool, scrubMode string) (datasetbuild.Spec, error) {
	build := spec.Build
	if build == nil {
		build = &ingest.BuildRequest{}
	}
	outputDir := strings.TrimSpace(datasetOut)
	if outputDir == "" {
		outputDir = strings.TrimSpace(build.OutputDir)
	}
	if outputDir == "" {
		outputDir = filepath.Join(spec.OutputDir, "dataset")
	}
	ratios := build.Split
	if len(ratios) == 0 {
		ratios = map[string]float64{"train": 0.8, "dev": 0.1, "heldout": 0.1}
	}
	mode := strings.TrimSpace(scrubMode)
	if mode == "" {
		mode = strings.TrimSpace(build.ScrubMode)
	}
	if mode == "" {
		mode = "reject"
	}
	reviewed := build.LicenseReviewed || licenseReviewed
	if !reviewed {
		return datasetbuild.Spec{}, errors.New("building after ingest requires license review: pass --license-reviewed or set build.license_reviewed in the spec")
	}
	reviewer := strings.TrimSpace(build.Reviewer)
	if reviewer == "" {
		reviewer = "operator"
	}
	return datasetbuild.Spec{
		Schema: datasetbuild.SpecSchema, ID: spec.ID, Revision: spec.Revision,
		Source: spec.Source, License: spec.License, Rights: spec.Rights,
		OutputDir: outputDir,
		Sources: []datasetbuild.Source{{
			Path: report.RowsPath, Format: "jsonl", GroupFields: []string{"group"},
		}},
		Split: datasetbuild.SplitSpec{Ratios: ratios, Strategy: "group_hash", Salt: spec.ID},
		Scrub: datasetbuild.ScrubSpec{
			Mode: mode, Replacement: build.ScrubReplacement, LicenseReviewed: reviewed, Reviewer: reviewer,
		},
		Provenance: spec.Provenance,
		Notes:      append([]string(nil), spec.Notes...),
	}, nil
}

func runDatasetBuild(deps Deps, args []string) error {
	fs := flag.NewFlagSet("datasets build", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	specPath := fs.String("spec", "", "Dataset build spec JSON")
	outDir := fs.String("out", "", "Optional output directory override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *specPath == "" {
		return errors.New("--spec is required and positional arguments are not accepted")
	}
	var spec datasetbuild.Spec
	if err := readJSON(*specPath, &spec); err != nil {
		return err
	}
	if strings.TrimSpace(*outDir) != "" {
		spec.OutputDir = *outDir
	}
	manifest, report, err := datasetbuild.Build(spec, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"manifest": manifest, "report": report})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "dataset %s@%s built at %s\nmanifest sha256: %s\nrows: %d read, %d written, %d duplicates\n", manifest.ID, manifest.Revision, report.ManifestPath, report.ManifestSHA256, report.RowsRead, report.RowsWritten, report.Duplicates); err != nil {
		return err
	}
	for _, name := range splitNames(manifest) {
		split := report.Splits[name]
		if _, err := fmt.Fprintf(deps.Stdout, "  %s: %d rows, %d groups, %d bytes\n", name, split.Rows, split.Groups, split.Bytes); err != nil {
			return err
		}
	}
	if len(report.Redactions) > 0 {
		if _, err := fmt.Fprintf(deps.Stdout, "  redactions: %s\n", datasetbuild.DescribeFindingsFromCounts(report.Redactions)); err != nil {
			return err
		}
	}
	for _, note := range report.Rebalanced {
		if _, err := fmt.Fprintf(deps.Stdout, "  rebalanced: %s\n", note); err != nil {
			return err
		}
	}
	return nil
}

func runDatasetScan(deps Deps, args []string) error {
	fs := flag.NewFlagSet("datasets scan", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	showValues := fs.Bool("show-values", false, "Print matched values (default: kinds and positions only)")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	paths := fs.Args()
	if len(paths) == 0 {
		return errors.New("datasets scan requires at least one file path")
	}
	findings, err := datasetbuild.ScanFiles(paths)
	if err != nil {
		return err
	}
	if !*showValues {
		for index := range findings {
			findings[index].Value = ""
		}
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"findings": findings, "counts": datasetbuild.CountFindings(findings)})
	}
	if len(findings) == 0 {
		_, err := fmt.Fprintln(deps.Stdout, "no sensitive spans detected")
		return err
	}
	_, err = fmt.Fprintf(deps.Stdout, "%s\n", datasetbuild.DescribeFindings(findings))
	if err != nil {
		return err
	}
	for _, finding := range findings {
		if *showValues {
			if _, err := fmt.Fprintf(deps.Stdout, "  %s at %d..%d: %q\n", finding.Kind, finding.Start, finding.End, finding.Value); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(deps.Stdout, "  %s at %d..%d\n", finding.Kind, finding.Start, finding.End); err != nil {
				return err
			}
		}
	}
	return nil
}

func loadDataset(path string) (modelvariant.DatasetManifest, error) {
	var manifest modelvariant.DatasetManifest
	if err := readJSON(path, &manifest); err != nil {
		return modelvariant.DatasetManifest{}, err
	}
	if err := modelvariant.ValidateDataset(manifest); err != nil {
		return modelvariant.DatasetManifest{}, err
	}
	return manifest, nil
}

func splitNames(manifest modelvariant.DatasetManifest) []string {
	names := make([]string, 0, len(manifest.Splits))
	for name := range manifest.Splits {
		names = append(names, name)
	}
	// Stable order for humans and digests.
	for i := 1; i < len(names); i++ {
		for j := i; j > 0 && names[j] < names[j-1]; j-- {
			names[j], names[j-1] = names[j-1], names[j]
		}
	}
	return names
}
