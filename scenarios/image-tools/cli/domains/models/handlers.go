package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	modelsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"

	"image-tools/cli/internal/actor"
	"image-tools/cli/internal/catalog"
	"image-tools/cli/internal/jobstate"
	"image-tools/cli/internal/rpc"
	"image-tools/cli/internal/verdictfmt"
)

type handlers struct {
	core   *cliapp.ScenarioApp
	client modelsconnect.ModelsServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{
		core:   core,
		client: modelsconnect.NewModelsServiceClient(httpClient, baseURL),
	}
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	op := strings.TrimSpace(ctx.Flag("operation"))
	resp, err := rpc.Call("list models", h.client.ListModels, &modelsv1.ListModelsRequest{Operation: op})
	if err != nil {
		return err
	}
	results := make([]string, 0, len(resp.Models))
	for _, m := range resp.Models {
		results = append(results, formatModel(m))
	}
	summary := fmt.Sprintf("Found %d model(s).", len(resp.Models))
	if op != "" {
		summary = fmt.Sprintf("Found %d model(s) for %q.", len(resp.Models), op)
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{summary},
		ResultsHeading: "Models",
		Results:        results,
		RetrievalHints: []string{
			"`models get <id>` — show one model in detail",
			"`models select <operation>` — preview which model would run on this host",
			"`models enable <id>` / `models enable <id> --disable` — toggle a model",
		},
	})
}

func (h *handlers) get(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	resp, err := rpc.Call(fmt.Sprintf("get model %q", id), h.client.GetModel, &modelsv1.GetModelRequest{Id: id})
	if err != nil {
		return err
	}
	if resp.Model == nil {
		return fmt.Errorf("server returned no model")
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Model %s.", resp.Model.Id)},
		ResultsHeading: "Model",
		Results:        []string{formatModelDetail(resp.Model)},
	})
}

func (h *handlers) operations(ctx cliapp.RunContext) error {
	resp, err := rpc.Call("list operations", h.client.ListOperations, &modelsv1.ListOperationsRequest{})
	if err != nil {
		return err
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d operation(s).", len(resp.Operations))},
		ResultsHeading: "Operations",
		Results:        resp.Operations,
	})
}

func (h *handlers) selectModel(ctx cliapp.RunContext) error {
	op := ctx.Positional("operation")
	resp, err := rpc.Call(fmt.Sprintf("select model for %q", op), h.client.SelectModel, &modelsv1.SelectModelRequest{
		Operation:  op,
		OverrideId: strings.TrimSpace(ctx.Flag("override")),
	})
	if err != nil {
		return err
	}
	if resp.Model == nil {
		return fmt.Errorf("server returned no selection")
	}
	results := []string{
		formatModel(resp.Model),
		"verdict: " + verdictfmt.Line(resp.Verdict),
		"reason: " + resp.Reason,
		fmt.Sprintf("gpu_viable: %t", resp.GpuViable),
	}
	results = append(results, verdictfmt.Evidence(resp.Verdict, "evidence: ")...)
	for _, w := range resp.Warnings {
		results = append(results, "warning: "+w)
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Selected %s for %q.", resp.Model.Id, op)},
		ResultsHeading: "Selection",
		Results:        results,
	})
}

// explain mirrors ModelsService.ExplainResolution: the read-only `--explain`
// surface that prints which model/technique would run for an operation
// (native-vs-derived, backend tier, safety weight) without executing.
func (h *handlers) explain(ctx cliapp.RunContext) error {
	op := ctx.Positional("operation")
	resp, err := rpc.Call(fmt.Sprintf("explain resolution for %q", op), h.client.ExplainResolution, &modelsv1.ExplainResolutionRequest{
		Operation:     op,
		ModelId:       strings.TrimSpace(ctx.Flag("model")),
		AllowByok:     ctx.BoolFlag("byok"),
		QualityPolicy: strings.TrimSpace(ctx.Flag("quality-policy")),
		ForceCpu:      ctx.BoolFlag("force-cpu"),
	})
	if err != nil {
		return err
	}
	if resp.Resolution == nil {
		return fmt.Errorf("server returned no resolution")
	}
	r := resp.Resolution
	results := []string{
		fmt.Sprintf("model: %s (%s)", r.ModelId, r.ModelName),
		"support: " + r.Support,
	}
	if r.Technique != "" {
		results = append(results, "technique: "+r.Technique)
	}
	if r.PipelineClass != "" {
		results = append(results, "pipeline_class: "+r.PipelineClass)
	}
	if r.Tier != "" {
		results = append(results, "tier: "+r.Tier)
	}
	results = append(results,
		"verdict: "+verdictfmt.Line(r.Verdict),
		fmt.Sprintf("gpu_viable: %t", r.GpuViable),
		"safety_weight: "+r.Weight,
	)
	if r.Caveat != "" {
		results = append(results, "caveat: "+r.Caveat)
	}
	for _, w := range r.Warnings {
		results = append(results, "warning: "+w)
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%s would run %q as a %s op.", r.ModelId, op, r.Support)},
		ResultsHeading: "Resolution",
		Results:        results,
	})
}

func (h *handlers) setEnabled(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	enabled := !ctx.BoolFlag("disable")
	resp, err := rpc.Call(fmt.Sprintf("set model %q enabled=%t", id, enabled), h.client.SetModelEnabled, &modelsv1.SetModelEnabledRequest{
		Id:      id,
		Enabled: enabled,
		Actor:   actor.Name(),
		Reason:  strings.TrimSpace(ctx.Flag("reason")),
		Pinned:  ctx.BoolFlag("pin"),
	})
	if err != nil {
		return err
	}
	if resp.Model == nil {
		return fmt.Errorf("server returned no model")
	}
	verb := "Enabled"
	if !enabled {
		verb = "Disabled"
	}
	return cliapp.RenderProtoMutation(ctx, resp, cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("%s model %s.", verb, resp.Model.Id)},
		Changes: []string{formatModel(resp.Model), verdictfmt.Override(resp.Model.Override)},
		NextCommand: []string{
			fmt.Sprintf("`models get %s` — confirm the new state", resp.Model.Id),
			fmt.Sprintf("`models reset %s` — drop the override so it follows the seed again", resp.Model.Id),
		},
	})
}

// reset mirrors ModelsService.ClearModelOverride.
func (h *handlers) reset(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	resp, err := rpc.Call(fmt.Sprintf("reset model %q", id), h.client.ClearModelOverride, &modelsv1.ClearModelOverrideRequest{Id: id})
	if err != nil {
		return err
	}
	if resp.Model == nil {
		return fmt.Errorf("server returned no model")
	}
	return cliapp.RenderProtoMutation(ctx, resp, cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Model %s follows the seed again.", resp.Model.Id)},
		Changes: []string{formatModel(resp.Model)},
	})
}

func (h *handlers) blocklist(ctx cliapp.RunContext) error {
	resp, err := rpc.Call("list blocklist", h.client.ListBlocklist, &modelsv1.ListBlocklistRequest{})
	if err != nil {
		return err
	}
	results := make([]string, 0, len(resp.Entries))
	gates, exclusions := 0, 0
	for _, b := range resp.Entries {
		results = append(results, formatGate(b))
		if b.GetGate() == "exclusion" {
			exclusions++
		} else {
			gates++
		}
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("%d license gate(s): normal local use is allowed; only the listed monetized, hosted or redistributed uses are refused.", gates),
			fmt.Sprintf("%d exclusion(s): kept out of the catalog for a safety, technical or hardware-fit reason.", exclusions),
		},
		ResultsHeading: "Gates",
		Results:        results,
	})
}

func (h *handlers) doctor(ctx cliapp.RunContext) error {
	resp, err := rpc.Call("doctor model catalog", h.client.DoctorCatalog, &modelsv1.DoctorCatalogRequest{})
	if err != nil {
		return err
	}
	status, results := catalog.Findings(resp.Ok, resp.Findings, formatFinding, func(f *modelsv1.CatalogFinding) bool {
		return f.GetSeverity() == modelsv1.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_INFO
	})
	ready := 0
	for _, model := range resp.Models {
		if model.State == modelsv1.ModelLifecycleState_MODEL_LIFECYCLE_STATE_READY {
			ready++
		}
		state := strings.ToLower(strings.TrimPrefix(model.State.String(), "MODEL_LIFECYCLE_STATE_"))
		results = append(results, fmt.Sprintf("%s: %s (%s)", model.ModelId, state, model.Reason))
	}
	if len(results) == 0 {
		results = append(results, "no findings")
	}
	if err := cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{status, fmt.Sprintf("Model lifecycle: %d ready / %d catalog entries.", ready, len(resp.Models))},
		ResultsHeading: "Lifecycle and findings",
		Results:        results,
		RetrievalHints: []string{
			"Enabled weight-backed seed models need direct `source.assets[]` entries with `kind` and `min_bytes`.",
			"`models list` — inspect effective enabled state",
		},
	}); err != nil {
		return err
	}
	if !resp.Ok {
		return fmt.Errorf("model catalog doctor failed")
	}
	return nil
}

func (h *handlers) provision(ctx cliapp.RunContext) error {
	ids := splitModelIDs(ctx.FlagValues("models"))
	hostFit := len(ids) == 0
	resp, err := rpc.Call("provision local models", h.client.ProvisionModels, &modelsv1.ProvisionModelsRequest{ModelIds: ids})
	if err != nil {
		return err
	}
	if resp.JobId == "" {
		return errors.New("server returned no provisioning job")
	}
	if !ctx.BoolFlag("wait") {
		message := fmt.Sprintf("Preparing exactly %d explicitly requested models in job %s.", len(resp.ModelIds), resp.JobId)
		if hostFit {
			message = fmt.Sprintf("Preparing a minimal host-fit model set for enabled capabilities in job %s (%d selected models). Readiness stays incomplete if any enabled capability lacks a host-fit, commercial-clean model.", resp.JobId, len(resp.ModelIds))
		}
		return cliapp.RenderProtoMutation(ctx, resp, cliapp.MutationReport{
			Result:      []string{message},
			NextCommand: []string{fmt.Sprintf("jobs wait %s", resp.JobId)},
		})
	}
	job, waitErr := jobstate.WaitSuccess(context.Background(), h.core, resp.JobId)
	if job == nil {
		return waitErr
	}
	var report provisionEvidence
	if err := json.Unmarshal([]byte(job.GetResultMeta()["provisioning_evidence_v1"]), &report); err != nil {
		return errors.Join(waitErr, fmt.Errorf("read provisioning evidence: %w", err))
	}
	results := report.resultLines(jobstate.DisplayName(job.State), job.Id)
	err = cliapp.RenderProtoMutation(ctx, job, cliapp.MutationReport{Result: results, NextCommand: []string{"image-tools doctor"}})
	return errors.Join(waitErr, err)
}

type provisionEvidence struct {
	Seconds             float64                  `json:"seconds"`
	Ready               bool                     `json:"ready"`
	Mode                string                   `json:"mode"`
	CoverageComplete    bool                     `json:"coverage_complete"`
	CoveredOperations   []string                 `json:"covered_operations"`
	UncoveredOperations []provisionUncoveredOp   `json:"uncovered_operations"`
	ExcludedModels      []provisionExcludedModel `json:"excluded_models"`
	CandidateGaps       []provisionCandidateGap  `json:"candidate_gaps"`
	Models              []provisionModelResult   `json:"models"`
}

type provisionUncoveredOp struct {
	Operation string `json:"operation"`
	Reason    string `json:"reason"`
}

type provisionExcludedModel struct {
	ModelID    string   `json:"model_id"`
	Operations []string `json:"operations"`
	Reason     string   `json:"reason"`
}

type provisionCandidateGap struct {
	ModelID   string `json:"model_id"`
	Operation string `json:"operation"`
	Reason    string `json:"reason"`
}

type provisionModelResult struct {
	Lifecycle struct {
		ModelID string `json:"model_id"`
		State   string `json:"state"`
		Reason  string `json:"reason"`
	} `json:"lifecycle"`
	Seconds float64 `json:"seconds"`
	Error   string  `json:"error"`
}

func (report provisionEvidence) resultLines(state, jobID string) []string {
	readiness := "Requested model set ready"
	if report.Mode == "host_fit_operation_coverage" {
		readiness = "All enabled capabilities ready"
	}
	results := []string{fmt.Sprintf("Provisioning %s in %.2fs (job %s). Plan mode: %s. %s: %t.", state, report.Seconds, jobID, report.Mode, readiness, report.Ready)}
	if report.Mode == "host_fit_operation_coverage" {
		results = append(results, fmt.Sprintf("Enabled capability coverage complete: %t (%d covered, %d uncovered).", report.CoverageComplete, len(report.CoveredOperations), len(report.UncoveredOperations)))
	}
	for _, model := range report.Models {
		line := fmt.Sprintf("%s: %s (%s), %.2fs", model.Lifecycle.ModelID, model.Lifecycle.State, model.Lifecycle.Reason, model.Seconds)
		if model.Error != "" {
			line += " — " + model.Error
		}
		results = append(results, line)
	}
	for _, op := range report.UncoveredOperations {
		results = append(results, fmt.Sprintf("Operation %s: not ready (%s).", op.Operation, op.Reason))
	}
	for _, model := range report.ExcludedModels {
		results = append(results, fmt.Sprintf("Candidate %s excluded (%s); operations: %s.", model.ModelID, model.Reason, strings.Join(model.Operations, ", ")))
	}
	for _, gap := range report.CandidateGaps {
		results = append(results, fmt.Sprintf("Candidate %s cannot serve %s (%s).", gap.ModelID, gap.Operation, gap.Reason))
	}
	return results
}

func (h *handlers) install(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	resp, err := rpc.Call(fmt.Sprintf("install model %q", id), h.client.InstallModel, &modelsv1.InstallModelRequest{Id: id})
	if err != nil {
		return err
	}
	return catalog.Model.Install(ctx, h.core, id, resp)
}

func (h *handlers) remove(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	resp, err := rpc.Call(fmt.Sprintf("remove model %q", id), h.client.RemoveModel, &modelsv1.RemoveModelRequest{Id: id})
	if err != nil {
		return err
	}
	return catalog.Model.Remove(ctx, id, resp)
}

func (h *handlers) addCustom(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	operations := ctx.FlagValues("operation")
	model := &modelsv1.Model{
		Id:         id,
		Name:       strings.TrimSpace(ctx.Flag("name")),
		Operations: operations,
		Backend:    strings.TrimSpace(ctx.Flag("backend")),
	}
	resp, err := rpc.Call(fmt.Sprintf("add custom model %q", id), h.client.AddCustomModel, &modelsv1.AddCustomModelRequest{
		Model:       model,
		LocalPath:   strings.TrimSpace(ctx.Flag("local-path")),
		DownloadUrl: strings.TrimSpace(ctx.Flag("download-url")),
	})
	if err != nil {
		return err
	}
	if resp.Model == nil {
		return fmt.Errorf("server returned no model")
	}
	return cliapp.RenderProtoMutation(ctx, resp, cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Registered custom model %s.", resp.Model.Id)},
		Changes: []string{formatModelDetail(resp.Model)},
		NextCommand: []string{
			fmt.Sprintf("`models get %s` — show the registered entry", resp.Model.Id),
		},
	})
}

func (h *handlers) inspect(ctx cliapp.RunContext) error {
	source := strings.TrimSpace(ctx.Positional("source"))
	resp, err := rpc.Call(fmt.Sprintf("inspect %q", source), h.client.InspectModelSource, &modelsv1.InspectModelSourceRequest{Source: source})
	if err != nil {
		return err
	}
	m := resp
	arch := m.GetArchitecture()
	lines := []string{
		fmt.Sprintf("source:        %s", m.GetSource()),
		fmt.Sprintf("layout:        %s", layoutLabel(m.GetLayout())),
		fmt.Sprintf("architecture:  %s (%s confidence — %s)", arch.GetArchitecture(), arch.GetConfidence(), arch.GetEvidence()),
		fmt.Sprintf("license:       %s", m.GetLicense()),
		fmt.Sprintf("nsfw:          %t", m.GetNsfw()),
		fmt.Sprintf("size:          ~%d MB", m.GetSizeBytes()>>20),
		fmt.Sprintf("offers ops:    %s", strings.Join(m.GetOfferedOperations(), ", ")),
	}
	if m.GetProposed() != nil {
		lines = append(lines, fmt.Sprintf("proposed id:   %s", m.GetProposed().GetId()))
	}
	if fam := m.GetRuntimeFamily(); fam != "" {
		lines = append(lines, fmt.Sprintf("adapter:       %s (found from pipeline class %s)", fam, m.GetPipelineClass()))
	}
	next := fmt.Sprintf("`models import %s` — register + install; it is selectable as untested once installed", source)
	if arch.GetConfidence() == "none" {
		next = fmt.Sprintf("`models import %s --architecture <sd15|sdxl|flux>` — confirm the architecture, then install", source)
	}
	for _, need := range m.GetNeeds() {
		lines = append(lines, "needs:         "+need)
	}
	lines = append(lines, "", "next: "+next)
	return cliapp.RenderProtoList(ctx, m, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Inspected %s.", source)},
		ResultsHeading: "Import preview",
		Results:        lines,
	})
}

func (h *handlers) importModel(ctx cliapp.RunContext) error {
	source := strings.TrimSpace(ctx.Positional("source"))
	resp, err := rpc.Call(fmt.Sprintf("import %q", source), h.client.ImportModel, &modelsv1.ImportModelRequest{
		Source:                 source,
		Id:                     strings.TrimSpace(ctx.Flag("id")),
		Name:                   strings.TrimSpace(ctx.Flag("name")),
		Architecture:           strings.TrimSpace(ctx.Flag("architecture")),
		Operations:             ctx.FlagValues("operation"),
		AttestCommercialRights: ctx.BoolFlag("attest-commercial-rights"),
	})
	if err != nil {
		return err
	}
	if resp.Model == nil {
		return fmt.Errorf("server returned no model")
	}
	return catalog.Model.Import(ctx, resp.Model.GetId(), formatModelDetail(resp.Model), resp)
}

// layoutLabel renders a ModelLayout enum as a short human label.
func layoutLabel(l modelsv1.ModelLayout) string {
	switch l {
	case modelsv1.ModelLayout_MODEL_LAYOUT_SINGLE_FILE:
		return "single-file checkpoint"
	case modelsv1.ModelLayout_MODEL_LAYOUT_DIFFUSERS_REPO:
		return "diffusers repo"
	default:
		return "unknown"
	}
}

func (h *handlers) search(ctx cliapp.RunContext) error {
	query := strings.ToLower(strings.TrimSpace(ctx.Positional("query")))
	resp, err := rpc.Call("search models", h.client.ListModels, &modelsv1.ListModelsRequest{})
	if err != nil {
		return err
	}
	matches := make([]*modelsv1.Model, 0, len(resp.Models))
	for _, m := range resp.Models {
		if modelMatches(m, query) {
			matches = append(matches, m)
		}
	}
	filtered := &modelsv1.ListModelsResponse{Models: matches}
	results := make([]string, 0, len(matches))
	for _, m := range matches {
		results = append(results, formatModel(m))
	}
	return cliapp.RenderProtoList(ctx, filtered, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d model(s) matching %q.", len(matches), ctx.Positional("query"))},
		ResultsHeading: "Models",
		Results:        results,
		RetrievalHints: []string{
			"`models get <id>` — show one model in detail",
		},
	})
}

// modelMatches reports whether query (already lower-cased) is a substring of the
// model's id, name, or any operation it serves.
func modelMatches(m *modelsv1.Model, query string) bool {
	if m == nil {
		return false
	}
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(m.Id), query) || strings.Contains(strings.ToLower(m.Name), query) {
		return true
	}
	for _, op := range m.Operations {
		if strings.Contains(strings.ToLower(op), query) {
			return true
		}
	}
	return false
}

func formatModel(m *modelsv1.Model) string {
	if m == nil {
		return "(nil)"
	}
	state := "disabled"
	if m.Enabled {
		state = "enabled"
	}
	tags := installLabel(m)
	if m.Custom {
		tags += " custom"
	}
	return fmt.Sprintf("%s %s — %s [tier=%s backend=%s ops=%s %s %s]",
		verdictfmt.Badge(m.Verdict), m.Id, m.Name, m.Tier, m.Backend, strings.Join(m.Operations, ","), state, tags)
}

// installLabel renders the on-disk install state in one token.
func installLabel(m *modelsv1.Model) string {
	if m.GetInstall().GetInstalled() {
		return "installed"
	}
	return "not-installed"
}

func formatModelDetail(m *modelsv1.Model) string {
	if m == nil {
		return "(nil)"
	}
	lines := []string{formatModel(m)}
	lines = append(lines, "  verdict: "+verdictfmt.Line(m.Verdict))
	for _, v := range m.Verdicts {
		lines = append(lines, fmt.Sprintf("    %s: %s", v.Operation, verdictfmt.Line(v)))
		lines = append(lines, verdictfmt.Evidence(v, "      evidence: ")...)
	}
	if o := verdictfmt.Override(m.Override); o != "" {
		lines = append(lines, "  "+o)
	}
	if m.Hardware != nil {
		lines = append(lines, fmt.Sprintf("  hardware: cpu_capable=%t gpu_required=%t min_vram_gb=%d min_ram_gb=%d",
			m.Hardware.CpuCapable, m.Hardware.GpuRequired, m.Hardware.MinVramGb, m.Hardware.MinRamGb))
	}
	if l := m.CapabilityLabels; l != nil {
		lines = append(lines, fmt.Sprintf("  license: %s (commercial_use=%s) nsfw_capable=%t",
			l.License, commercialUseLabel(l.CommercialUse), l.NsfwCapable))
	}
	if len(m.DefaultFor) > 0 {
		lines = append(lines, "  default_for: "+strings.Join(m.DefaultFor, ","))
	}
	if inst := m.GetInstall(); inst.GetInstalled() {
		lines = append(lines, fmt.Sprintf("  install: installed at %s (size_bytes=%d checksum=%s installed_at=%s)",
			inst.GetPath(), inst.GetSizeBytes(), inst.GetChecksum(), inst.GetInstalledAt()))
	} else {
		lines = append(lines, "  install: not installed (run `models install "+m.Id+"`)")
	}
	return strings.Join(lines, "\n")
}

func commercialUseLabel(c modelsv1.CommercialUse) string {
	switch c {
	case modelsv1.CommercialUse_COMMERCIAL_USE_YES:
		return "yes"
	case modelsv1.CommercialUse_COMMERCIAL_USE_NO:
		return "no"
	case modelsv1.CommercialUse_COMMERCIAL_USE_CONDITIONAL:
		return "conditional"
	default:
		return "unspecified"
	}
}

// formatGate renders one blocklist entry with what it actually restricts.
func formatGate(b *modelsv1.BlocklistEntry) string {
	if b.GetGate() == "exclusion" {
		return fmt.Sprintf("%s — excluded (%s): %s [%s]", b.GetId(), b.GetExclusionKind(), b.GetReason(), b.GetLicense())
	}
	return fmt.Sprintf("%s — license gate, refuses %s only: %s [%s]", b.GetId(), strings.Join(b.GetGatedUses(), ", "), b.GetReason(), b.GetLicense())
}

func formatFinding(f *modelsv1.CatalogFinding) string {
	if f == nil {
		return "(nil)"
	}
	subject := f.GetModelId()
	if subject == "" {
		subject = f.GetOperation()
	}
	if subject == "" {
		subject = "catalog"
	}
	return fmt.Sprintf("%s %s %s — %s",
		findingSeverityLabel(f.GetSeverity()), f.GetCode(), subject, f.GetMessage())
}

func findingSeverityLabel(s modelsv1.CatalogFindingSeverity) string {
	switch s {
	case modelsv1.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_ERROR:
		return "error"
	case modelsv1.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_WARNING:
		return "warning"
	case modelsv1.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_INFO:
		return "info"
	default:
		return "unknown"
	}
}
