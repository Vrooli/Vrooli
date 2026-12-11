package modelvariant

import (
	"fmt"
	"io"
	"strings"
)

// RenderModelCard writes a deterministic, human-readable card for one job. It
// includes identity, lineage, capacity, the exact planned invocation, and what
// the record does not prove. It never includes dataset bodies, prompts, or
// credentials.
func RenderModelCard(w io.Writer, record JobRecord, registry *Registry, env EngineEnv) error {
	if err := ValidateRecord(record); err != nil {
		return err
	}
	plan := record.Plan
	var b strings.Builder
	fmt.Fprintf(&b, "# %s / %s\n\n", plan.ExperimentID, plan.ArmID)
	fmt.Fprintf(&b, "**Job:** `%s`  \n", plan.JobID)
	fmt.Fprintf(&b, "**State:** `%s` (attempt %d)  \n", record.State, record.Attempt)
	fmt.Fprintf(&b, "**Role:** `%s`  \n", plan.Role)
	fmt.Fprintf(&b, "**Recipe:** `%s` (%s, engine `%s`)  \n", plan.Recipe.ID, plan.Recipe.Kind, plan.Recipe.Engine)
	fmt.Fprintf(&b, "**Plan digest:** `%s`  \n", plan.PlanSHA256)
	fmt.Fprintf(&b, "**Created:** %s\n\n", plan.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"))

	fmt.Fprintf(&b, "## Intent\n\n%s\n\n", plan.Recipe.Description)
	if len(plan.Recipe.WhenToUse) > 0 {
		b.WriteString("Use it when:\n\n")
		for _, item := range plan.Recipe.WhenToUse {
			fmt.Fprintf(&b, "- %s\n", item)
		}
		b.WriteString("\n")
	}
	if len(plan.Recipe.NotFor) > 0 {
		b.WriteString("Not for:\n\n")
		for _, item := range plan.Recipe.NotFor {
			fmt.Fprintf(&b, "- %s\n", item)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Base artifact\n\n")
	fmt.Fprintf(&b, "- Model: `%s`\n", plan.Base.ModelID)
	fmt.Fprintf(&b, "- Source: `%s` @ `%s`\n", plan.Base.Source, plan.Base.Revision)
	fmt.Fprintf(&b, "- Format / architecture: `%s` / `%s`\n", plan.Base.Format, emptyAsUnknown(plan.Base.Architecture))
	if plan.BaseRuntimeIdentity != nil {
		fmt.Fprintf(&b, "- Observed runtime: `%s` `%s` (%s), artifact `%s`\n",
			plan.BaseRuntimeIdentity.Provider, plan.BaseRuntimeIdentity.Model,
			emptyAsUnknown(plan.BaseRuntimeIdentity.DigestKind), plan.BaseRuntimeIdentity.ArtifactSHA)
	}
	for _, file := range plan.Base.Files {
		fmt.Fprintf(&b, "- File: `%s` (%d bytes, sha256 `%s`)\n", file.Path, file.Bytes, file.SHA256)
	}
	b.WriteString("\n")

	if plan.Dataset != nil {
		b.WriteString("## Training data\n\n")
		fmt.Fprintf(&b, "- Dataset: `%s` @ `%s`, split `%s`\n", plan.Dataset.ID, plan.Dataset.Revision, plan.Dataset.Split)
		fmt.Fprintf(&b, "- Manifest digest: `%s`\n", plan.Dataset.ManifestSHA256)
		for _, file := range plan.Dataset.Files {
			fmt.Fprintf(&b, "- File: `%s` (%d bytes, sha256 `%s`)\n", file.Path, file.Bytes, file.SHA256)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Transform steps\n\n")
	b.WriteString("| Step | Operation | Engine | Tool | Output |\n|---|---|---|---|---|\n")
	for _, step := range plan.Steps {
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | `%s` | `%s` (`%s`) |\n",
			step.ID, step.Operation, step.Engine, step.Tool, step.OutputKind, step.OutputFormat)
	}
	b.WriteString("\n")

	b.WriteString("## Reproduction\n\n")
	if registry != nil {
		for _, step := range plan.Steps {
			invocation, err := registry.BuildStep(plan, step)
			if err != nil {
				fmt.Fprintf(&b, "Step `%s` cannot be resolved on this host: `%v`.\n\n", step.ID, err)
				continue
			}
			fmt.Fprintf(&b, "Step `%s`:\n\n```bash\n%s", step.ID, shellQuote(invocation.Executable))
			for _, arg := range invocation.Args {
				fmt.Fprintf(&b, " %s", shellQuote(arg))
			}
			b.WriteString("\n```\n\n")
			for _, note := range invocation.Notes {
				fmt.Fprintf(&b, "> %s\n\n", note)
			}
		}
	} else {
		b.WriteString("No engine registry was supplied, so the exact argv is not rendered.\n\n")
	}

	b.WriteString("## Capacity envelope\n\n")
	fmt.Fprintf(&b, "- RAM peak: %d bytes\n", plan.Capacity.RAMPeakBytes)
	fmt.Fprintf(&b, "- VRAM peak: %d bytes\n", plan.Capacity.VRAMPeakBytes)
	fmt.Fprintf(&b, "- GPU required: %t\n", plan.Capacity.GPURequired)
	for _, path := range plan.Capacity.DiskPaths {
		fmt.Fprintf(&b, "- Disk `%s` (%s): %d bytes peak\n", path.Path, path.Role, path.PeakBytes)
	}
	b.WriteString("\n> These are plan estimates. They are not proof that the job was admitted or measured.\n\n")

	if record.Result != nil && record.Result.Evaluation != nil {
		evaluation := record.Result.Evaluation
		b.WriteString("## Held-out evaluation\n\n")
		fmt.Fprintf(&b, "- Suite: `%s` @ `%s`, split `%s`\n", evaluation.SuiteID, evaluation.SuiteRevision, evaluation.Split)
		fmt.Fprintf(&b, "- Grader revision: `%s`\n", evaluation.GraderRevision)
		fmt.Fprintf(&b, "- Base digest: `%s`\n", evaluation.BaseDigest)
		fmt.Fprintf(&b, "- Candidate digest: `%s`\n", evaluation.CandidateDigest)
		fmt.Fprintf(&b, "- Grader decision: `%s`\n\n", evaluation.Decision)
		b.WriteString("| Metric | Base | Candidate | Delta |\n|---|---:|---:|---:|\n")
		metrics := map[string]bool{}
		for name := range evaluation.BaseMetrics {
			metrics[name] = true
		}
		for name := range evaluation.CandidateMetrics {
			metrics[name] = true
		}
		for _, name := range sortedKeys(metrics) {
			base := evaluation.BaseMetrics[name]
			candidate := evaluation.CandidateMetrics[name]
			fmt.Fprintf(&b, "| `%s` | %.6g | %.6g | %+.6g |\n", name, base, candidate, candidate-base)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Rights and obligations\n\n")
	fmt.Fprintf(&b, "- Base license: `%s` (%s)\n", plan.BaseRights.License, plan.BaseRights.Classification)
	fmt.Fprintf(&b, "- Candidate license: `%s` (%s)\n", plan.Rights.License, plan.Rights.Classification)
	if plan.DatasetRights != nil {
		fmt.Fprintf(&b, "- Dataset license: `%s` (%s)\n", plan.DatasetRights.License, plan.DatasetRights.Classification)
	}
	for _, obligation := range plan.Rights.Obligations {
		fmt.Fprintf(&b, "- Obligation: %s\n", obligation)
	}
	b.WriteString("\n")

	b.WriteString("## Lineage\n\n")
	for _, component := range plan.Rights.Lineage {
		fmt.Fprintf(&b, "- `%s` `%s` @ `%s`", component.Kind, component.Identity, component.Revision)
		if component.SHA256 != "" {
			fmt.Fprintf(&b, " (sha256 `%s`)", component.SHA256)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")

	b.WriteString("## What this does not prove\n\n")
	b.WriteString("- The plan is not a completed transform; only the ledger events show what actually ran.\n")
	b.WriteString("- Capacity values are estimates unless a separate admission/measurement receipt exists.\n")
	b.WriteString("- A successful evaluation does not establish rights for monetized, hosted, or redistributed use.\n")
	b.WriteString("- A derivative must be re-evaluated on the exact serving runtime and role before promotion.\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func emptyAsUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	if !strings.ContainsAny(value, " \t\n'\"\\$`&|;<>()*?[]{}!") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}
