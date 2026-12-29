package models

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	cli "github.com/vrooli/vrooli-cli-go"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
)

type hostInventory interface {
	HostInventory(context.Context) (*cliv1.HostInventoryResponse, error)
}

type hostReport struct {
	Bases    []writingBase `json:"bases"`
	RAM      float64       `json:"ramGiB"`
	VRAM     float64       `json:"vramGiB"`
	Disk     float64       `json:"diskGiB"`
	CPU      int           `json:"cpu"`
	Observed string        `json:"observedAt"`
	Platform string        `json:"platform"`
	GPUs     []object      `json:"gpus"`
	Issues   []string      `json:"issues"`
	Ready    bool          `json:"ready"`
}

func observe(ctx context.Context, p hostInventory) hostReport {
	h := hostReport{Bases: writingBases(), Issues: []string{}, GPUs: []object{}, Observed: now()}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	v, e := p.HostInventory(ctx)
	if e != nil || v == nil {
		h.Issues = append(h.Issues, "Host inventory unavailable. Check vrooli host inventory.")
	}
	h.Platform = v.GetOs() + "/" + v.GetArch()
	h.CPU = int(v.GetCpu().GetCores())
	h.RAM = float64(v.GetMemory().GetTotalBytes()) / (1 << 30)
	for _, g := range v.GetGpus() {
		gb := float64(g.GetVramBytes()) / (1 << 30)
		h.VRAM = max(h.VRAM, gb)
		h.GPUs = append(h.GPUs, object{"name": g.GetName(), "vramGiB": gb, "usedGiB": float64(g.GetVramUsedBytes()) / (1 << 30)})
	}
	var stat syscall.Statfs_t
	if syscall.Statfs(forgeRoot(), &stat) == nil {
		h.Disk = float64(stat.Bavail) * float64(stat.Bsize) / (1 << 30)
	}
	if h.Disk == 0 {
		h.Issues = append(h.Issues, "Check the Forge storage volume and available disk space.")
	}
	if h.RAM == 0 {
		h.Issues = append(h.Issues, "RAM is unknown. Check host inventory.")
	}
	if h.VRAM == 0 {
		h.Issues = append(h.Issues, "GPU memory unknown. Verify a supported GPU and driver.")
	}
	if len(h.Bases) == 0 {
		h.Issues = append(h.Issues, "Acquire a reviewed local causal language model with Model Forge.")
	}
	h.Ready = len(h.Issues) == 0
	return h
}

type recipe struct {
	Parameters struct {
		Epochs float64
		Bits   int `json:"quantization_bits"`
	}
	Kind         string
	ID           string
	Engine       string
	Description  string
	Requirements struct {
		RAM       int64 `json:"min_ram_gb"`
		VRAM      int64 `json:"min_vram_gb"`
		Disk      int64 `json:"min_disk_gb"`
		Platforms []string
	}
	Evaluation struct {
		Primary    string  `json:"primary_metric"`
		Delta      float64 `json:"min_delta"`
		Guardrails map[string]float64
	}
}

func recipes(ctx context.Context, run commandRunner) map[string]recipe {
	var data struct{ Recipes map[string]recipe }
	out, e := run(ctx, "recipes", "list", "--json")
	if e != nil || json.Unmarshal(out, &data) != nil {
		return nil
	}
	for id, r := range data.Recipes {
		if !r.compatible(id) {
			delete(data.Recipes, id)
		}
	}
	return data.Recipes
}

func planning(op string, run commandRunner, w http.ResponseWriter, r *http.Request) {
	book := recipes(r.Context(), run)
	if op == "recipes" {
		_, quantized := book["qlora-sft"]
		items := recipeChoices(book, quantized && quantizationReady(r.Context(), run))
		writeJSON(w, 200, object{"items": items})
		return
	}
	h := observe(r.Context(), cli.New())
	if !h.supports(book["lora-sft"]) && !(h.supports(book["qlora-sft"]) && quantizationReady(r.Context(), run)) {
		h.Issues = append(h.Issues, "No compatible Forge training recipe fits this platform, RAM, disk and single-device GPU memory.")
	}
	if info, err := os.Stat(filepath.Join(forgeRoot(), "toolchain", "venv", "bin", "python")); err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		h.Issues = append(h.Issues, "Install the reviewed Model Forge training environment.")
	}
	if os.Getenv("PROSE_STUDIO_TRAINING") == "off" {
		h.Issues = append(h.Issues, "The installation owner disabled training.")
	}
	h.Ready = len(h.Issues) == 0
	writeJSON(w, 200, h)
}

func (h hostReport) supports(r recipe) bool {
	return slices.Contains(r.Requirements.Platforms, h.Platform) && h.fits(r.Requirements.RAM<<30, r.Requirements.VRAM<<30, r.Requirements.Disk<<30)
}

func (h hostReport) fits(ram, vram, disk int64) bool {
	return ram > 0 && vram > 0 && disk > 0 && h.RAM*(1<<30) >= float64(ram) && h.VRAM*(1<<30) >= float64(vram) && h.Disk*(1<<30) >= float64(disk)
}

type peaks struct {
	RAM  int64 `json:"ram_peak_bytes"`
	VRAM int64 `json:"vram_peak_bytes"`
	Disk int64 `json:"disk_peak_bytes"`
}

func (p peaks) declaration(dir string) object {
	return object{"ram_peak_bytes": p.RAM, "vram_peak_bytes": p.VRAM, "gpu_required": true, "disk_paths": []object{{"path": dir, "role": "candidate-output", "peak_bytes": p.Disk}}}
}

func planCapacity(ctx context.Context, run commandRunner, file string, entry recipe) (peaks, error) {
	var data struct{ Estimate peaks }
	out, e := run(ctx, "plans", "estimate-capacity", "--file", file, "--json")
	if e != nil || json.Unmarshal(out, &data) != nil || data.Estimate.RAM <= 0 || data.Estimate.VRAM <= 0 || data.Estimate.Disk <= 0 {
		return peaks{}, errors.New("Forge could not estimate capacity for this plan")
	}
	return peaks{max(data.Estimate.RAM, entry.Requirements.RAM<<30), max(data.Estimate.VRAM, entry.Requirements.VRAM<<30), max(data.Estimate.Disk, entry.Requirements.Disk<<30)}, nil
}

func (r recipe) compatible(id string) bool {
	if !r.validMethod(id) {
		return false
	}
	return r.ID == id && r.Engine == "peft-sft" &&
		r.Parameters.Epochs > 0 && r.Requirements.RAM > 0 && r.Requirements.VRAM > 0 && r.Requirements.Disk > 0 &&
		r.validEvaluation()
}

func (r recipe) validMethod(id string) bool {
	switch id {
	case "lora-sft":
		return r.Kind == "lora_sft" && r.Parameters.Bits == 0
	case "qlora-sft":
		return r.Kind == "qlora_sft" && r.Parameters.Bits == 4
	}
	return false
}

func (r recipe) validEvaluation() bool {
	return r.Evaluation.Primary == "pass_rate" && r.Evaluation.Delta > 0 && len(r.Evaluation.Guardrails) > 0
}

func recipeChoices(book map[string]recipe, quantized bool) []object {
	items := []object{}
	for _, id := range []string{"lora-sft", "qlora-sft"} {
		entry, ok := book[id]
		reason := ""
		name := "LoRA"
		if id == "qlora-sft" {
			name = "QLoRA"
			if !quantized {
				reason = quantizationIssue
			}
		}
		if !ok {
			reason = "Install a compatible Forge recipe and trainer."
		}
		items = append(items, object{"id": id, "name": name, "description": entry.Description, "available": reason == "", "reason": reason, "revision": checksum(encode(entry)), "objective": "continuation", "minimum": entry.Requirements, "evaluation": entry.Evaluation})
	}
	return items
}
