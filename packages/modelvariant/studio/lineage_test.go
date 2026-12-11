package studio

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
	"github.com/vrooli/vrooli/packages/modelvariant/variantcatalog"
)

// [REQ:MS-LINEAGE-001]
func TestBuildLineageConnectsOwners(t *testing.T) {
	baseDigest := strings.Repeat("b", 64)
	job := modelvariant.JobRecord{
		JobID: "job-1", State: modelvariant.StateQualified, PlanSHA256: strings.Repeat("a", 64),
		Plan: modelvariant.Plan{
			Role: "code.local",
			Base: modelvariant.ArtifactPin{
				ModelID: "qwen3-4b", Format: "safetensors",
				Files: []modelvariant.FilePin{{Path: "/tmp/base.safetensors", SHA256: baseDigest, Bytes: 100}},
			},
			BaseRuntimeIdentity: &modelvariant.RuntimeIdentity{ArtifactSHA: baseDigest},
			Dataset:             &modelvariant.DatasetPin{ID: "coding-traces", Revision: strings.Repeat("c", 40), Split: "train"},
			Recipe: modelvariant.Recipe{
				ID: "lora-sft", DisplayName: "LoRA SFT", Kind: modelvariant.KindLoRASFT, Engine: "peft-sft",
			},
			Evaluation: modelvariant.EvaluationPin{SuiteID: "coding-heldout", SuiteRevision: strings.Repeat("d", 40), PrimaryMetric: "pass_rate"},
		},
	}
	index := variantcatalog.Index{
		Variants: map[string]variantcatalog.Variant{
			"v1": {ID: "v1", JobID: "job-1", Role: "code.local", State: "promoted", Recipe: "lora-sft"},
		},
		Roles: map[string]string{"code.local": "v1"},
	}
	adapters := []adaptercatalog.Adapter{{
		ID: "adapter-1", Kind: adaptercatalog.KindLoRA, Format: "safetensors",
		BaseModelID: "qwen3-4b", BaseDigest: baseDigest, JobID: "job-1", VariantID: "v1", Ready: true,
	}}
	serving := []ServingItem{{Target: "ollama", Role: "code.local", Model: "qwen3:lora", VariantID: "v1", Applied: true}}

	lineage := BuildLineage([]modelvariant.JobRecord{job}, index, adapters, serving)
	ids := map[string]bool{}
	for _, node := range lineage.Nodes {
		ids[node.ID] = true
	}
	for _, required := range []string{
		"base:qwen3-4b@" + short(baseDigest),
		"dataset:coding-traces@" + short(strings.Repeat("c", 40)),
		"recipe:lora-sft",
		"job:job-1",
		"evaluation:coding-heldout@" + short(strings.Repeat("d", 40)),
		"adapter:adapter-1",
		"variant:v1",
		"serving:ollama:code.local",
	} {
		if !ids[required] {
			t.Fatalf("lineage is missing %s: %+v", required, lineage.Nodes)
		}
	}
	edges := map[string]bool{}
	for _, edge := range lineage.Edges {
		edges[edge.From+" -> "+edge.To] = true
	}
	for _, required := range []string{
		"base:qwen3-4b@" + short(baseDigest) + " -> job:job-1",
		"dataset:coding-traces@" + short(strings.Repeat("c", 40)) + " -> job:job-1",
		"recipe:lora-sft -> job:job-1",
		"job:job-1 -> evaluation:coding-heldout@" + short(strings.Repeat("d", 40)),
		"job:job-1 -> variant:v1",
		"job:job-1 -> adapter:adapter-1",
		"variant:v1 -> serving:ollama:code.local",
	} {
		if !edges[required] {
			t.Fatalf("lineage is missing edge %s: %+v", required, lineage.Edges)
		}
	}

	first, _ := json.Marshal(lineage)
	second, _ := json.Marshal(BuildLineage([]modelvariant.JobRecord{job}, index, adapters, serving))
	if !bytes.Equal(first, second) {
		t.Fatal("lineage is not deterministic")
	}
	var text bytes.Buffer
	if err := renderLineage(&text, lineage); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "LINEAGE") || !strings.Contains(text.String(), "promoted as") {
		t.Fatalf("text lineage = %s", text.String())
	}
}

func TestBuildLineageEmpty(t *testing.T) {
	lineage := BuildLineage(nil, variantcatalog.Index{}, nil, nil)
	if len(lineage.Nodes) != 0 || len(lineage.Edges) != 0 {
		t.Fatalf("empty lineage = %+v", lineage)
	}
	var text bytes.Buffer
	if err := renderLineage(&text, lineage); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "none") {
		t.Fatalf("empty lineage text = %s", text.String())
	}
}
