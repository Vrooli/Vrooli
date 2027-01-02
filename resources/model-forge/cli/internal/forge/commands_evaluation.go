package forge

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/evalgen"
	"github.com/vrooli/vrooli/packages/modelvariant/evalrun"
)

func evaluationCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "evaluation", Description: "Generate suites, run held-out evaluations, and gate results", Subcommands: []cliapp.Command{
		{Name: "graders", Description: "List the deterministic grader kinds a suite may use", Run: func(args []string) error { return runEvaluationGraders(deps, args) }},
		{Name: "suite", Description: "Validate a suite, print its case-manifest digest, or generate one from a dataset split", Usage: "resource-model-forge evaluation suite (validate|digest|from-dataset) ...", Run: func(args []string) error { return runEvaluationSuite(deps, args) }},
		{Name: "run", Description: "Evaluate a base and candidate, producing a gate-ready result", Usage: "resource-model-forge evaluation run --suite PATH --job ID --base-url URL --base-model NAME --candidate-url URL --candidate-model NAME --base-digest HEX --candidate-digest HEX --out PATH [--concurrency N] [--json]", Run: func(args []string) error { return runEvaluationRun(deps, args) }},
		{Name: "gate", Description: "Apply the promotion gate without mutating a job", Usage: "resource-model-forge evaluation gate --plan PATH --result PATH [--policy PATH] [--fidelity PATH] [--json]", Run: func(args []string) error { return runEvaluationGate(deps, args) }},
	}}
}

func runEvaluationGraders(deps Deps, args []string) error {
	fs := flag.NewFlagSet("evaluation graders", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("positional arguments are not accepted")
	}
	graders := evalrun.GraderRegistry()
	if *asJSON {
		return writeJSON(deps.Stdout, graders)
	}
	for _, grader := range graders {
		if _, err := fmt.Fprintf(deps.Stdout, "%s\t%s\n", grader.Kind, grader.Description); err != nil {
			return err
		}
	}
	return nil
}

func runEvaluationSuite(deps Deps, args []string) error {
	if len(args) == 0 {
		return errors.New("evaluation suite requires validate, digest, or from-dataset")
	}
	action := args[0]
	if action == "from-dataset" {
		return runEvaluationSuiteFromDataset(deps, args[1:])
	}
	fs := flag.NewFlagSet("evaluation suite "+action, flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	path := fs.String("file", "", "Evaluation suite JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" {
		return errors.New("--file is required and positional arguments are not accepted")
	}
	suite, err := readSuite(*path)
	if err != nil {
		return err
	}
	digest, err := evalrun.CaseManifestDigest(suite)
	if err != nil {
		return err
	}
	switch action {
	case "validate":
		if *asJSON {
			return writeJSON(deps.Stdout, map[string]any{
				"status": "pass", "id": suite.ID, "revision": suite.Revision, "split": suite.Split,
				"primary_metric": suite.PrimaryMetric, "cases": len(suite.Cases), "case_manifest_sha256": digest,
			})
		}
		_, err := fmt.Fprintf(deps.Stdout, "suite %s@%s is valid\nsplit: %s\ncases: %d\ncase manifest sha256: %s\n", suite.ID, suite.Revision, suite.Split, len(suite.Cases), digest)
		return err
	case "digest":
		if *asJSON {
			return writeJSON(deps.Stdout, map[string]any{"id": suite.ID, "revision": suite.Revision, "case_manifest_sha256": digest})
		}
		_, err := fmt.Fprintln(deps.Stdout, digest)
		return err
	default:
		return fmt.Errorf("unknown evaluation suite action %q", action)
	}
}

func runEvaluationSuiteFromDataset(deps Deps, args []string) error {
	fs := flag.NewFlagSet("evaluation suite from-dataset", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	datasetPath := fs.String("dataset", "", "Pinned dataset manifest JSON")
	split := fs.String("split", "heldout", "Dataset split to turn into cases")
	outPath := fs.String("out", "", "Write the generated suite here")
	id := fs.String("id", "", "Optional suite id (default derives from the dataset and split)")
	grader := fs.String("grader", "contains", "Grader: exact, contains, regex, numeric, json_schema, command, slop, rewrite_v1, rewrite_v2")
	graderValue := fs.String("grader-value", "", "Optional fixed grader value instead of the row's expected text")
	schema := fs.String("schema", "", "JSON Schema for the json_schema grader")
	tolerance := fs.Float64("tolerance", 0, "Numeric grader tolerance")
	ignoreCase := fs.Bool("ignore-case", false, "Case-insensitive exact/contains grading")
	commandJSON := fs.String("command-json", "", "Command grader argv as a JSON string array")
	inputField := fs.String("input-field", "", "Dotted row field for the input")
	expectedField := fs.String("expected-field", "", "Dotted row field for the expected answer")
	maxCases := fs.Int("max-cases", 200, "Maximum generated cases")
	maxInput := fs.Int("max-input-chars", 8000, "Truncate inputs above this many bytes")
	maxExpected := fs.Int("max-expected-chars", 4000, "Truncate expected text above this many bytes")
	systemPrompt := fs.String("system-prompt", "", "System prompt shared by every generated case")
	maxTokens := fs.Int("max-tokens", 0, "Optional generation max tokens")
	temperature := fs.Float64("temperature", -1, "Optional generation temperature")
	tags := fs.String("tags", "", "Comma-separated tags added to every case")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *datasetPath == "" {
		return errors.New("--dataset is required and positional arguments are not accepted")
	}
	if *outPath == "" && !*asJSON {
		return errors.New("--out is required unless --json is set")
	}
	manifest, err := loadDataset(*datasetPath)
	if err != nil {
		return err
	}
	var command []string
	if strings.TrimSpace(*commandJSON) != "" {
		if err := json.Unmarshal([]byte(*commandJSON), &command); err != nil || len(command) == 0 {
			return errors.New("--command-json must be a non-empty JSON string array")
		}
	}
	tagList := make([]string, 0)
	for _, tag := range strings.Split(*tags, ",") {
		if trimmed := strings.TrimSpace(tag); trimmed != "" {
			tagList = append(tagList, trimmed)
		}
	}
	spec := evalgen.Spec{
		ID: *id, Split: *split, Grader: *grader, GraderValue: *graderValue, Schema: *schema,
		Tolerance: *tolerance, IgnoreCase: *ignoreCase, Command: command,
		InputField: *inputField, ExpectedField: *expectedField,
		MaxCases: *maxCases, MaxInputChars: *maxInput, MaxExpectedChars: *maxExpected,
		SystemPrompt: *systemPrompt, MaxTokens: *maxTokens, Tags: tagList,
	}
	if *temperature >= 0 {
		value := *temperature
		spec.Temperature = &value
	}
	suite, report, err := evalgen.Build(manifest, spec, deps.Now())
	if err != nil {
		return err
	}
	if *outPath != "" {
		if err := writeJSONFile(*outPath, suite); err != nil {
			return err
		}
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"suite": suite, "report": report, "out": *outPath})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "generated suite %s@%s from %s split %s\ncases: %d\ncase manifest sha256: ", suite.ID, suite.Revision, manifest.ID, *split, len(suite.Cases)); err != nil {
		return err
	}
	digest, err := evalrun.CaseManifestDigest(suite)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(deps.Stdout, digest); err != nil {
		return err
	}
	if *outPath != "" {
		_, err = fmt.Fprintf(deps.Stdout, "suite: %s\n", filepath.Clean(*outPath))
	}
	if report.Truncated > 0 {
		_, err = fmt.Fprintf(deps.Stdout, "truncated cases: %d\n", report.Truncated)
	}
	return err
}

func runEvaluationRun(deps Deps, args []string) error {
	fs := flag.NewFlagSet("evaluation run", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	suitePath := fs.String("suite", "", "Evaluation suite JSON")
	jobID := fs.String("job", "", "Job id the result belongs to")
	baseURL := fs.String("base-url", "", "Base OpenAI-compatible endpoint")
	baseModel := fs.String("base-model", "", "Base model name")
	baseKey := fs.String("base-api-key-env", "", "Optional env var holding the base API key")
	baseHeaders := fs.String("base-headers-json", "", "Optional base HTTP headers as a JSON object")
	baseCommand := fs.String("base-command-json", "", "Base command argv as a JSON array")
	candidateURL := fs.String("candidate-url", "", "Candidate OpenAI-compatible endpoint")
	candidateModel := fs.String("candidate-model", "", "Candidate model name")
	candidateKey := fs.String("candidate-api-key-env", "", "Optional env var holding the candidate API key")
	candidateHeaders := fs.String("candidate-headers-json", "", "Optional candidate HTTP headers as a JSON object")
	candidateCommand := fs.String("candidate-command-json", "", "Candidate command argv as a JSON array")
	baseDigest := fs.String("base-digest", "", "Base artifact digest")
	candidateDigest := fs.String("candidate-digest", "", "Candidate artifact digest")
	outPath := fs.String("out", "", "Write the evaluation result here")
	concurrency := fs.Int("concurrency", 4, "Parallel cases")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *suitePath == "" || *jobID == "" || *baseDigest == "" || *candidateDigest == "" || *outPath == "" {
		return errors.New("--suite, --job, --base-digest, --candidate-digest, and --out are required")
	}
	suite, err := readSuite(*suitePath)
	if err != nil {
		return err
	}
	baseTarget, err := targetFromFlags("base", *baseURL, *baseModel, *baseKey, *baseHeaders, *baseCommand)
	if err != nil {
		return err
	}
	candidateTarget, err := targetFromFlags("candidate", *candidateURL, *candidateModel, *candidateKey, *candidateHeaders, *candidateCommand)
	if err != nil {
		return err
	}
	result, err := evalrun.Run(context.Background(), suite, *jobID, baseTarget, candidateTarget, *baseDigest, *candidateDigest, evalrun.Options{
		Concurrency: *concurrency,
		Now:         deps.Now,
		Getenv:      deps.Getenv,
	})
	if err != nil {
		return err
	}
	if err := writeJSONFile(*outPath, result); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, result)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "evaluation %s: %s\ncases: %d\ncandidate pass_rate: %.4f\nbase pass_rate: %.4f\nresult: %s\n", result.JobID, result.Decision, len(result.Cases), result.CandidateMetrics["pass_rate"], result.BaseMetrics["pass_rate"], *outPath); err != nil {
		return err
	}
	for _, reason := range result.Reasons {
		if _, err := fmt.Fprintf(deps.Stdout, "  reason: %s\n", reason); err != nil {
			return err
		}
	}
	return nil
}

func targetFromFlags(name, url, model, keyEnv, headersJSON, commandJSON string) (evalrun.Target, error) {
	commandJSON = strings.TrimSpace(commandJSON)
	if commandJSON != "" {
		var argv []string
		if err := json.Unmarshal([]byte(commandJSON), &argv); err != nil || len(argv) == 0 {
			return evalrun.Target{}, fmt.Errorf("%s-command-json must be a non-empty JSON string array", name)
		}
		return evalrun.Target{Kind: "command", Command: argv}, nil
	}
	if strings.TrimSpace(url) == "" || strings.TrimSpace(model) == "" {
		return evalrun.Target{}, fmt.Errorf("%s requires --%s-url and --%s-model, or --%s-command-json", name, name, name, name)
	}
	headers := map[string]string{}
	if strings.TrimSpace(headersJSON) != "" {
		if err := json.Unmarshal([]byte(headersJSON), &headers); err != nil {
			return evalrun.Target{}, fmt.Errorf("%s-headers-json must be a JSON object of strings: %w", name, err)
		}
	}
	return evalrun.Target{Kind: "openai_chat", BaseURL: url, Model: model, APIKeyEnv: keyEnv, Headers: headers}, nil
}

func readSuite(path string) (evalrun.Suite, error) {
	var suite evalrun.Suite
	if err := readJSON(path, &suite); err != nil {
		return evalrun.Suite{}, err
	}
	if err := evalrun.ValidateSuite(suite); err != nil {
		return evalrun.Suite{}, err
	}
	return suite, nil
}

func runEvaluationGate(deps Deps, args []string) error {
	fs := flag.NewFlagSet("evaluation gate", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	planPath := fs.String("plan", "", "Plan JSON")
	resultPath := fs.String("result", "", "Evaluation result JSON")
	policyPath := fs.String("policy", "", "Optional gate policy JSON")
	fidelityPath := fs.String("fidelity", "", "Optional artifact fidelity receipt for a preservation recipe")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *planPath == "" || *resultPath == "" {
		return errors.New("--plan and --result are required and positional arguments are not accepted")
	}
	plan, err := readPlan(*planPath)
	if err != nil {
		return err
	}
	var evaluation modelvariant.EvaluationResult
	if err := readJSON(*resultPath, &evaluation); err != nil {
		return err
	}
	if strings.TrimSpace(*fidelityPath) != "" {
		fidelity, err := loadFidelityEvidence(*fidelityPath)
		if err != nil {
			return err
		}
		evaluation.Fidelity = fidelity
	}
	policy := modelvariant.GatePolicyFor(plan)
	if *policyPath != "" {
		if err := readJSON(*policyPath, &policy); err != nil {
			return err
		}
	}
	decision, err := modelvariant.Gate(evaluation, plan, policy)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, decision)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "gate pass=%t\n", decision.Pass); err != nil {
		return err
	}
	for name, delta := range decision.Deltas {
		if _, err := fmt.Fprintf(deps.Stdout, "  %s: %+.6g\n", name, delta); err != nil {
			return err
		}
	}
	for _, reason := range decision.Reasons {
		if _, err := fmt.Fprintf(deps.Stdout, "  reason: %s\n", reason); err != nil {
			return err
		}
	}
	return nil
}

func loadFidelityEvidence(path string) (*modelvariant.FidelityEvidence, error) {
	var receipt struct {
		Schema             string  `json:"schema"`
		OK                 bool    `json:"ok"`
		SourceSHA256       string  `json:"source_sha256"`
		GGUFSHA256         string  `json:"gguf_sha256"`
		TensorCountChecked int     `json:"tensor_count_checked"`
		MaxAbsError        float64 `json:"max_abs_error"`
		Template           struct {
			OK bool `json:"ok"`
		} `json:"template"`
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		return nil, err
	}
	return &modelvariant.FidelityEvidence{
		Schema: receipt.Schema, OK: receipt.OK,
		SourceSHA256: receipt.SourceSHA256, GGUFSHA256: receipt.GGUFSHA256,
		TensorCountChecked: receipt.TensorCountChecked, MaxAbsError: receipt.MaxAbsError,
		TemplateOK: receipt.Template.OK, ReceiptPath: path,
	}, nil
}
