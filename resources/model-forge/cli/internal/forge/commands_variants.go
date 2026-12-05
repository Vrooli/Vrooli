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
	"github.com/vrooli/vrooli/packages/modelvariant/variantcatalog"
)

func variantsCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "variants", Description: "Manage promoted variants and serving-role rollback", Subcommands: []cliapp.Command{
		{Name: "list", Description: "List promoted variants and current roles", Usage: "resource-model-forge variants list [--root PATH] [--json]", Run: func(args []string) error { return runVariantsList(deps, args) }},
		{Name: "show", Description: "Show one promoted variant", Usage: "resource-model-forge variants show <id> [--root PATH] [--json]", Run: func(args []string) error { return runVariantsShow(deps, args) }},
		{Name: "current", Description: "Show the current variant for a role", Usage: "resource-model-forge variants current --role ROLE [--root PATH] [--json]", Run: func(args []string) error { return runVariantsCurrent(deps, args) }},
		{Name: "promote", Description: "Promote a qualified job and write its serving projection", Usage: "resource-model-forge variants promote --job ID [--role ROLE] [--id VARIANT_ID] [--root PATH] [--json]", Run: func(args []string) error { return runVariantsPromote(deps, args) }},
		{Name: "rollback", Description: "Restore the variant a role replaced", Usage: "resource-model-forge variants rollback --role ROLE --reason TEXT [--root PATH] [--json]", Run: func(args []string) error { return runVariantsRollback(deps, args) }},
		{Name: "serve-plan", Description: "Build an owner-specific serving candidate (llama.cpp, Ollama, or AI Gateway)", Usage: "resource-model-forge variants serve-plan --role ROLE --policy PATH [--target llama-cpp|ollama|ai-gateway] [--out DIR] [--variant ID] [--resource-manifest PATH --sync-acceleration] [--json]", Run: func(args []string) error { return runVariantsServePlan(deps, args) }},
		{Name: "serve-verify", Description: "Verify a serving plan without applying or restarting anything", Usage: "resource-model-forge variants serve-verify --plan PATH [--json]", Run: func(args []string) error { return runVariantsServeVerify(deps, args) }},
		{Name: "serve-apply", Description: "Apply a serving plan with an exact before-digest guard", Usage: "resource-model-forge variants serve-apply --plan PATH [--json]", Run: func(args []string) error { return runVariantsServeApply(deps, args) }},
		{Name: "serve-rollback", Description: "Restore the policy backup recorded by a serving plan", Usage: "resource-model-forge variants serve-rollback --plan PATH [--json]", Run: func(args []string) error { return runVariantsServeRollback(deps, args) }},
		{Name: "adapter-manifest", Description: "Produce the image-tools import handoff for a promoted image adapter", Usage: "resource-model-forge variants adapter-manifest --role ROLE --architecture sd15|sdxl|flux [--variant ID] [--out DIR] [--json]", Run: func(args []string) error { return runVariantsAdapterManifest(deps, args) }},
	}}
}

func openCatalog(deps Deps, root string) (*variantcatalog.Store, error) {
	store, err := variantcatalog.NewStore(filepath.Join(root, "catalog", "variants.json"))
	if err != nil {
		return nil, err
	}
	store.Now = deps.Now
	return store, nil
}

func runVariantsList(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants list", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("variants list accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openCatalog(deps, root)
	if err != nil {
		return err
	}
	index, err := store.Load()
	if err != nil {
		return err
	}
	variants, err := store.List()
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, index)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-20s %-12s %-10s %-20s %s\n", "VARIANT", "ROLE", "STATE", "KIND", "RECIPE", "PROMOTED"); err != nil {
		return err
	}
	for _, variant := range variants {
		marker := ""
		if index.Roles[variant.Role] == variant.ID {
			marker = " *"
		}
		if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-20s %-12s %-10s %-20s %s%s\n", variant.ID, variant.Role, variant.State, artifactKindLabel(variant.ArtifactKind), variant.Recipe, variant.PromotedAt.UTC().Format("2006-01-02T15:04:05Z"), marker); err != nil {
			return err
		}
	}
	return nil
}

func runVariantsShow(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants show", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("variants show requires exactly one variant id")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openCatalog(deps, root)
	if err != nil {
		return err
	}
	index, err := store.Load()
	if err != nil {
		return err
	}
	variant, ok := index.Variants[fs.Arg(0)]
	if !ok {
		return fmt.Errorf("variant %q not found", fs.Arg(0))
	}
	if *asJSON {
		return writeJSON(deps.Stdout, variant)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "variant: %s\nrole: %s\nstate: %s\nartifact kind: %s\njob: %s\nrecipe: %s\nplan sha256: %s\npromoted: %s\nprevious: %s\n\n", variant.ID, variant.Role, variant.State, artifactKindLabel(variant.ArtifactKind), variant.JobID, variant.Recipe, variant.PlanSHA256, variant.PromotedAt.UTC().Format("2006-01-02T15:04:05Z"), emptyDash(variant.Previous)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "candidate pass rate: %.4f (base %.4f)\n", variant.Evaluation.CandidateMetrics["pass_rate"], variant.Evaluation.BaseMetrics["pass_rate"]); err != nil {
		return err
	}
	for _, file := range variant.Artifact.Files {
		if _, err := fmt.Fprintf(deps.Stdout, "artifact: %s (%d bytes, sha256 %s)\n", file.Path, file.Bytes, file.SHA256); err != nil {
			return err
		}
	}
	return nil
}

func runVariantsCurrent(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants current", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	role := fs.String("role", "", "Serving role")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *role == "" {
		return errors.New("--role is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openCatalog(deps, root)
	if err != nil {
		return err
	}
	variant, ok, err := store.Current(*role)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("role %q has no current variant", *role)
	}
	if *asJSON {
		return writeJSON(deps.Stdout, variant)
	}
	_, err = fmt.Fprintf(deps.Stdout, "role %s -> %s (job %s, state %s)\n", *role, variant.ID, variant.JobID, variant.State)
	return err
}

func runVariantsPromote(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants promote", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "Qualified job id")
	role := fs.String("role", "", "Optional serving role override")
	variantID := fs.String("id", "", "Optional variant id override")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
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
	current, projection, err := promoteJob(deps, root, *jobID, *role, *variantID)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"variant": current, "serving_projection": projection})
	}
	_, err = fmt.Fprintf(deps.Stdout, "promoted %s for role %s\nprevious: %s\nserving projection: %s\n", current.ID, current.Role, emptyDash(current.Previous), projection)
	return err
}

// promoteJob records a qualified job in the variant catalog and writes its
// serving projection. It is shared by direct promotion and experiment winners.
func promoteJob(deps Deps, root, jobID, role, variantID string) (variantcatalog.Variant, string, error) {
	journal, err := openStore(deps, root)
	if err != nil {
		return variantcatalog.Variant{}, "", err
	}
	job, err := journal.Get(context.Background(), jobID)
	if err != nil {
		return variantcatalog.Variant{}, "", err
	}
	if job.State != modelvariant.StateQualified {
		return variantcatalog.Variant{}, "", fmt.Errorf("job %s is %s; promote requires qualified", jobID, job.State)
	}
	if job.Result == nil || job.Result.Artifact == nil || job.Result.Evaluation == nil {
		return variantcatalog.Variant{}, "", errors.New("qualified job is missing its artifact or evaluation result")
	}
	decision, err := modelvariant.Gate(*job.Result.Evaluation, job.Plan, modelvariant.GatePolicyFor(job.Plan))
	if err != nil {
		return variantcatalog.Variant{}, "", err
	}
	if !decision.Pass {
		return variantcatalog.Variant{}, "", fmt.Errorf("job %s no longer passes the gate: %s", jobID, modelvariant.GateReasonSummary(decision))
	}
	promoteRole := strings.TrimSpace(role)
	if promoteRole == "" {
		promoteRole = job.Plan.Role
	}
	promoteID := strings.TrimSpace(variantID)
	if promoteID == "" {
		promoteID = job.Plan.JobID
	}
	artifactKind := "model"
	if strings.EqualFold(strings.TrimSpace(job.Plan.Output.Kind), "adapter") {
		artifactKind = "adapter"
	}
	if artifactKind == "adapter" && adaptercatalog.TextAdapterRecipe(job.Plan.Recipe) {
		adapterStore, err := openAdapterStore(deps, root)
		if err != nil {
			return variantcatalog.Variant{}, "", err
		}
		adapter, err := adaptercatalog.FromPlan(job.Plan, *job.Result.Artifact, adaptercatalog.FromPlanOptions{
			VariantID: promoteID, Now: deps.Now(), VerifyArtifact: true,
		})
		if err != nil {
			return variantcatalog.Variant{}, "", fmt.Errorf("register adapter %s: %w", promoteID, err)
		}
		if _, err := adapterStore.Register(context.Background(), adapter); err != nil {
			return variantcatalog.Variant{}, "", fmt.Errorf("register adapter %s: %w", promoteID, err)
		}
	}
	variant := variantcatalog.Variant{
		ID: promoteID, JobID: job.Plan.JobID, PlanSHA256: job.Plan.PlanSHA256,
		ExperimentID: job.Plan.ExperimentID, ArmID: job.Plan.ArmID, Role: promoteRole,
		Recipe: job.Plan.Recipe.ID, ArtifactKind: artifactKind,
		Artifact: *job.Result.Artifact, Evaluation: *job.Result.Evaluation,
		RuntimeTargets: job.Plan.RuntimeTargets,
	}
	catalog, err := openCatalog(deps, root)
	if err != nil {
		return variantcatalog.Variant{}, "", err
	}
	index, err := catalog.Load()
	if err != nil {
		return variantcatalog.Variant{}, "", err
	}
	if existing, ok := index.Variants[promoteID]; ok {
		if existing.JobID != variant.JobID || existing.Role != variant.Role {
			return variantcatalog.Variant{}, "", fmt.Errorf(
				"variant %q already exists for job %s role %s; choose a new --id to promote job %s",
				promoteID, existing.JobID, existing.Role, variant.JobID)
		}
		// Re-promoting the same job for the same role is a no-op. It is
		// common when an experiment winner is already the current variant.
	} else if _, err := catalog.Promote(variant); err != nil {
		return variantcatalog.Variant{}, "", err
	}
	current, ok, err := catalog.Current(promoteRole)
	if err != nil || !ok {
		return variantcatalog.Variant{}, "", fmt.Errorf("read promoted variant: %w", err)
	}
	projection, err := writeServingProjection(deps, root, current)
	if err != nil {
		return variantcatalog.Variant{}, "", err
	}
	return current, projection, nil
}

func runVariantsRollback(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants rollback", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	role := fs.String("role", "", "Serving role")
	reason := fs.String("reason", "", "Why the rollback happened")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *role == "" || *reason == "" {
		return errors.New("--role and --reason are required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	catalog, err := openCatalog(deps, root)
	if err != nil {
		return err
	}
	index, err := catalog.Rollback(*role, *reason)
	if err != nil {
		return err
	}
	current, ok, err := catalog.Current(*role)
	if err != nil || !ok {
		return fmt.Errorf("read restored variant: %w", err)
	}
	projection, err := writeServingProjection(deps, root, current)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"index": index, "current": current, "serving_projection": projection})
	}
	_, err = fmt.Fprintf(deps.Stdout, "rolled back role %s to %s\nserving projection: %s\n", *role, current.ID, projection)
	return err
}

func runVariantsServePlan(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants serve-plan", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	role := fs.String("role", "", "Variant role whose current variant should be planned")
	variantID := fs.String("variant", "", "Optional explicit variant id")
	target := fs.String("target", "llama-cpp", "Serving target: llama-cpp, ollama, ai-gateway")
	policyPath := fs.String("policy", "", "Live owner policy or gateway catalog path")
	outDir := fs.String("out", "", "Directory for the plan/candidate/backup")
	resourceManifest := fs.String("resource-manifest", "", "Owner resource manifest to sync (Ollama acceleration claim)")
	syncAcceleration := fs.Bool("sync-acceleration", false, "Apply the Ollama acceleration claim step with the policy")
	accelerationBytes := fs.Int64("acceleration-bytes", 0, "Explicit acceleration claim step in bytes (default derives from --vram-gb)")
	modelID := fs.String("model-id", "", "Exact serving model id or Ollama tag")
	residentBytes := fs.Int64("resident-bytes", 0, "Measured resident bytes (llama.cpp default: artifact bytes)")
	contextTokens := fs.Int("context-tokens", 0, "Context window to record (0 preserves or defaults)")
	family := fs.String("family", "", "Candidate model family override (for example qwen2)")
	slots := fs.Int("slots", 0, "Runtime slots to record (llama.cpp default: 1)")
	createRole := fs.Bool("create-role", false, "Add the role when the policy does not define it")

	baseModel := fs.String("base-model", "", "Existing policy model to clone when the role has none")
	diskGB := fs.Float64("disk-gb", 0, "Measured disk footprint for an Ollama candidate")
	ramGB := fs.Float64("ram-gb", 0, "Measured RAM footprint for an Ollama candidate")
	vramGB := fs.Float64("vram-gb", 0, "Measured VRAM footprint for an Ollama candidate")
	preference := fs.Int("preference", 0, "Preference for a newly created role")
	requiredCapabilities := fs.String("required-capabilities", "", "Comma-separated capabilities for a newly created role")
	modelCapabilities := fs.String("capabilities", "", "Comma-separated capabilities for the candidate model entry")
	caveats := fs.String("caveats", "", "Comma-separated caveats for the candidate model entry")
	description := fs.String("description", "", "Description for a newly created role")
	artifactID := fs.String("artifact-id", "", "Rights artifact id (Ollama)")
	license := fs.String("license", "", "Candidate license (defaults to the projection rights)")
	classification := fs.String("classification", "", "Rights classification (defaults to the projection rights)")
	obligations := fs.String("obligations", "", "Comma-separated rights obligations (Ollama)")
	evidenceURL := fs.String("evidence-url", "", "Rights evidence URL (defaults to the projection rights)")
	rightsRef := fs.String("rights-ref", "", "Rights receipt path (defaults to the projection rights)")
	rightsSHA := fs.String("rights-sha256", "", "Rights receipt digest (defaults to the projection rights)")
	observedAt := fs.String("observed-at", "", "Inventory observation date YYYY-MM-DD (default: today)")

	gatewayRole := fs.String("gateway-role", "", "Gateway inference role to add the candidate to")
	provider := fs.String("provider", "ollama", "Candidate provider id")
	resourceRole := fs.String("resource-role", "", "Provider role the gateway delegates to")
	resourcePolicy := fs.String("resource-policy", "", "Optional provider model-policy file used to verify the resource role")
	reason := fs.String("reason", "", "Candidate reason shown to the gateway owner")
	position := fs.Int("position", -1, "Insert position in the gateway candidate list (-1 appends)")

	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*policyPath) == "" {
		return errors.New("--policy is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openCatalog(deps, root)
	if err != nil {
		return err
	}
	index, err := store.Load()
	if err != nil {
		return err
	}
	var variant variantcatalog.Variant
	if strings.TrimSpace(*variantID) != "" {
		found, ok := index.Variants[*variantID]
		if !ok {
			return fmt.Errorf("variant %q not found", *variantID)
		}
		variant = found
	} else {
		if strings.TrimSpace(*role) == "" {
			return errors.New("--role or --variant is required")
		}
		id := index.Roles[*role]
		if id == "" {
			return fmt.Errorf("role %q has no current variant", *role)
		}
		variant = index.Variants[id]
	}
	if strings.TrimSpace(*role) != "" && *role != variant.Role {
		return fmt.Errorf("variant %q is promoted for role %q, not %q", variant.ID, variant.Role, *role)
	}
	projection := projectionForVariant(variant)
	outputDir := strings.TrimSpace(*outDir)
	if outputDir == "" {
		outputDir = filepath.Join(root, "catalog", "serving", safeDirName(variant.Role)+"-"+*target)
	}
	var plan serving.Plan
	switch *target {
	case serving.TargetLlamaCPP:
		plan, err = serving.PlanLlamaCPP(*policyPath, projection, serving.LlamaOptions{
			Role: variant.Role, ModelID: *modelID, OutputDir: outputDir,
			ResidentBytes: *residentBytes, ContextTokens: *contextTokens, Slots: *slots,
			CreateRole: *createRole, Now: deps.Now,
		})
	case serving.TargetOllama:
		capabilities := splitCSV(*requiredCapabilities)
		plan, err = serving.PlanOllama(context.Background(), *policyPath, projection, serving.OllamaOptions{
			Role: variant.Role, ModelID: *modelID, OutputDir: outputDir, BaseModel: *baseModel,
			ContextTokens: *contextTokens, Family: *family, DiskGB: *diskGB, RAMGB: *ramGB, VRAMGB: *vramGB,
			Preference: *preference, RequiredCapabilities: capabilities, Capabilities: splitCSV(*modelCapabilities), Caveats: splitCSV(*caveats), Description: *description,
			ArtifactID: *artifactID, License: *license, Classification: *classification,
			Obligations: splitObligations(*obligations), EvidenceURL: *evidenceURL, RightsRef: *rightsRef, RightsSHA256: *rightsSHA,
			ObservedAt: *observedAt, CreateRole: *createRole, Now: deps.Now,
			ResourceManifestPath: *resourceManifest, SyncAcceleration: *syncAcceleration,
			AccelerationAmountBytes: *accelerationBytes,
		}, deps.OllamaInventory)
	case serving.TargetAIGateway:
		gateway := strings.TrimSpace(*gatewayRole)
		if gateway == "" {
			return errors.New("--gateway-role is required for --target ai-gateway")
		}
		if strings.TrimSpace(*resourceRole) == "" {
			return errors.New("--resource-role is required for --target ai-gateway")
		}
		var insertAt *int
		if *position >= 0 {
			value := *position
			insertAt = &value
		}
		plan, err = serving.PlanGateway(*policyPath, projection, serving.GatewayOptions{
			Role: gateway, Provider: *provider, ResourceRole: *resourceRole,
			ResourcePolicyPath: *resourcePolicy, Reason: *reason, Position: insertAt,
			OutputDir: outputDir, Now: deps.Now,
		})
	default:
		return fmt.Errorf("unsupported serving target %q; use llama-cpp, ollama, or ai-gateway", *target)
	}
	if err != nil {
		return err
	}
	planPath := filepath.Join(outputDir, "serving-plan.json")
	if err := writeJSONFile(planPath, plan); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"plan": plan, "plan_path": planPath})
	}
	subject := plan.ModelID
	if subject == "" {
		subject = plan.Provider + "/" + plan.ResourceRole
	}
	if _, err := fmt.Fprintf(deps.Stdout, "serving plan for %s -> %s (%s, role %s)\npolicy: %s\ncandidate: %s\nbackup: %s\nplan: %s\n", variant.ID, subject, plan.Target, plan.Role, plan.PolicyPath, plan.CandidatePath, plan.BackupPath, planPath); err != nil {
		return err
	}
	for _, warning := range plan.Warnings {
		if _, err := fmt.Fprintf(deps.Stdout, "  warning: %s\n", warning); err != nil {
			return err
		}
	}
	return nil
}

func splitCSV(value string) []string {
	return splitList(value, ",")
}

// splitObligations accepts semicolon-separated prose so a single obligation can
// contain commas without being split into fragments.
func splitObligations(value string) []string {
	if strings.Contains(value, ";") {
		return splitList(value, ";")
	}
	return splitList(value, ",")
}

func splitList(value, separator string) []string {
	out := make([]string, 0)
	for _, item := range strings.Split(value, separator) {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func runVariantsServeVerify(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants serve-verify", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	planPath := fs.String("plan", "", "Serving plan JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *planPath == "" {
		return errors.New("--plan is required and positional arguments are not accepted")
	}
	var plan serving.Plan
	if err := readJSON(*planPath, &plan); err != nil {
		return err
	}
	verification, err := serving.Verify(plan, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		if !verification.Ready {
			return fmt.Errorf("serving plan is not ready: %s", strings.Join(verification.Warnings, "; "))
		}
		return writeJSON(deps.Stdout, verification)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "serving plan %s -> %s (%s)\nready: %t\npolicy matches: %t\ncandidate matches: %t\ncandidate valid: %t\nartifact matches: %t\nrollback ready: %t\ncompanions ready: %t\n", plan.VariantID, plan.Target, plan.Role, verification.Ready, verification.PolicyMatches, verification.CandidateMatch, verification.CandidateValid, verification.ArtifactMatches, verification.RollbackReady, verification.CompanionsReady); err != nil {
		return err
	}
	for _, warning := range verification.Warnings {
		if _, err := fmt.Fprintf(deps.Stdout, "  warning: %s\n", warning); err != nil {
			return err
		}
	}
	if !verification.Ready {
		return errors.New("serving plan is not ready")
	}
	return nil
}

func runVariantsServeApply(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants serve-apply", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	planPath := fs.String("plan", "", "Serving plan JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*planPath) == "" {
		return errors.New("--plan is required and positional arguments are not accepted")
	}
	var plan serving.Plan
	if err := readJSON(*planPath, &plan); err != nil {
		return err
	}
	intentPath := filepath.Join(filepath.Dir(*planPath), "apply-intent.json")
	if err := writeJSONFile(intentPath, map[string]any{
		"schema": "model-variant-serving-apply-intent/v1", "plan": *planPath,
		"policy": plan.PolicyPath, "before_sha256": plan.BeforeSHA256, "created_at": deps.Now(),
	}); err != nil {
		return err
	}
	receipt, err := serving.Apply(plan, deps.Now())
	if err != nil {
		return err
	}
	receiptPath := filepath.Join(filepath.Dir(*planPath), "apply-receipt.json")
	if err := writeJSONFile(receiptPath, receipt); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"receipt": receipt, "receipt_path": receiptPath})
	}
	_, err = fmt.Fprintf(deps.Stdout, "applied serving policy %s\nbackup: %s\nreceipt: %s\n", plan.PolicyPath, plan.BackupPath, receiptPath)
	return err
}

func runVariantsServeRollback(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants serve-rollback", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	planPath := fs.String("plan", "", "Serving plan JSON")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*planPath) == "" {
		return errors.New("--plan is required and positional arguments are not accepted")
	}
	var plan serving.Plan
	if err := readJSON(*planPath, &plan); err != nil {
		return err
	}
	intentPath := filepath.Join(filepath.Dir(*planPath), "rollback-intent.json")
	if err := writeJSONFile(intentPath, map[string]any{
		"schema": "model-variant-serving-rollback-intent/v1", "plan": *planPath,
		"policy": plan.PolicyPath, "backup": plan.BackupPath, "created_at": deps.Now(),
	}); err != nil {
		return err
	}
	receipt, err := serving.Rollback(plan, deps.Now())
	if err != nil {
		return err
	}
	receiptPath := filepath.Join(filepath.Dir(*planPath), "rollback-receipt.json")
	if err := writeJSONFile(receiptPath, receipt); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"receipt": receipt, "receipt_path": receiptPath})
	}
	_, err = fmt.Fprintf(deps.Stdout, "restored serving policy %s\nbackup: %s\nreceipt: %s\n", plan.PolicyPath, plan.BackupPath, receiptPath)
	return err
}

func runVariantsAdapterManifest(deps Deps, args []string) error {
	fs := flag.NewFlagSet("variants adapter-manifest", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	role := fs.String("role", "", "Variant role whose current variant should be handed off")
	variantID := fs.String("variant", "", "Optional explicit variant id")
	architecture := fs.String("architecture", "", "Compatible base architecture: sd15, sdxl, flux, ...")
	id := fs.String("id", "", "Adapter id for image-tools (default derives from the variant)")
	name := fs.String("name", "", "Adapter display name")
	scaleMin := fs.Float64("scale-min", 0, "Minimum conditioning scale")
	scaleMax := fs.Float64("scale-max", 0, "Maximum conditioning scale")
	scaleDefault := fs.Float64("scale-default", 0, "Default conditioning scale")
	outDir := fs.String("out", "", "Directory for the handoff file")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openCatalog(deps, root)
	if err != nil {
		return err
	}
	index, err := store.Load()
	if err != nil {
		return err
	}
	var variant variantcatalog.Variant
	if strings.TrimSpace(*variantID) != "" {
		found, ok := index.Variants[*variantID]
		if !ok {
			return fmt.Errorf("variant %q not found", *variantID)
		}
		variant = found
	} else {
		if strings.TrimSpace(*role) == "" {
			return errors.New("--role or --variant is required")
		}
		foundID := index.Roles[*role]
		if foundID == "" {
			return fmt.Errorf("role %q has no current variant", *role)
		}
		variant = index.Variants[foundID]
	}
	if strings.TrimSpace(*role) != "" && *role != variant.Role {
		return fmt.Errorf("variant %q is promoted for role %q, not %q", variant.ID, variant.Role, *role)
	}
	outputDir := strings.TrimSpace(*outDir)
	if outputDir == "" {
		outputDir = filepath.Join(root, "catalog", "serving", safeDirName(variant.Role)+"-image-tools")
	}
	handoff, path, err := serving.PlanImageAdapter(projectionForVariant(variant), serving.ImageAdapterOptions{
		ID: *id, Name: *name, Architecture: *architecture,
		ScaleMin: *scaleMin, ScaleMax: *scaleMax, ScaleDefault: *scaleDefault,
		OutputDir: outputDir, Now: deps.Now,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"handoff": handoff, "path": path})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "image adapter handoff for %s (%s)\nid: %s\narchitecture: %s\nhandoff: %s\nimport: %s\n", variant.ID, handoff.Adapter.Kind, handoff.Adapter.ID, handoff.Adapter.Architecture, path, strings.Join(handoff.Import.Command, " ")); err != nil {
		return err
	}
	for _, note := range handoff.Notes {
		if _, err := fmt.Fprintf(deps.Stdout, "  note: %s\n", note); err != nil {
			return err
		}
	}
	return nil
}

func projectionForVariant(variant variantcatalog.Variant) serving.Projection {
	return serving.Projection{
		Schema: "model-variant-serving-projection/v1", Role: variant.Role, VariantID: variant.ID,
		JobID: variant.JobID, PlanSHA256: variant.PlanSHA256, Artifact: variant.Artifact,
		ArtifactKind:   variant.ArtifactKind,
		RuntimeTargets: variant.RuntimeTargets, Evaluation: variant.Evaluation,
		PromotionRef: variant.ReceiptRef,
		Note:         "Apply this through the serving resource's policy review. Model Forge does not edit serving policy or route traffic.",
	}
}

func writeServingProjection(deps Deps, root string, variant variantcatalog.Variant) (string, error) {
	projection := projectionForVariant(variant)
	path := filepath.Join(root, "catalog", "serving", safeDirName(variant.Role)+".json")
	if err := writeJSONFile(path, projection); err != nil {
		return "", err
	}
	return path, nil
}

func artifactKindLabel(value string) string {
	if strings.TrimSpace(value) == "" {
		return "model"
	}
	return value
}

func safeDirName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "role"
	}
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
	}
	name := strings.Trim(builder.String(), ".-")
	if name == "" {
		return "role"
	}
	return name
}
