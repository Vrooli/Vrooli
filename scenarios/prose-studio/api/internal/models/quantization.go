package models

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Forge checks the recipe, platform and trainer executable. A PEFT trainer
// alone does not prove that the installed Python can load native NF4 kernels.
// Resolve the same library as the trainer without creating a CUDA context.
const quantizationProbe = `
import ctypes, os, torch
from importlib.metadata import distribution
if os.environ.get("BNB_CUDA_VERSION") or not torch.version.cuda:
    raise ValueError("unsupported CUDA override or no CUDA build")
package = distribution("bitsandbytes")
suffix = torch.version.cuda.replace(".", "")
library = ctypes.CDLL(str(package.locate_file("bitsandbytes/libbitsandbytes_cuda"+suffix+".so")))
for dtype in ("fp16","bf16"):
    for operation in ("quantize","dequantize"):
        getattr(library, "c"+operation+"_blockwise_"+dtype+"_nf4")
`

const quantizationIssue = "QLoRA needs a qualified Forge PEFT trainer and a matching CUDA bitsandbytes backend."

type qualification struct {
	Recipe string `json:"recipe_id"`
	Engine string
	Kind   string
	GPU    bool `json:"gpu_detected"`
	Ready  bool
	Tools  []struct {
		Executable string
		Found      bool
	}
}

func (q qualification) localTrainer(root string) bool {
	if !q.Ready || !q.GPU || q.Recipe != "qlora-sft" || q.Engine != "peft-sft" || q.Kind != "qlora_sft" {
		return false
	}
	if len(q.Tools) != 1 || !q.Tools[0].Found {
		return false
	}
	want, err := filepath.EvalSymlinks(filepath.Join(root, "toolchain", "venv", "bin", "peft-trainer"))
	return err == nil && q.Tools[0].Executable == want
}

func quantizationReady(ctx context.Context, run commandRunner) bool {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := run(ctx, "engines", "qualify", "--recipe", "qlora-sft", "--json")
	var q qualification
	if err != nil || json.Unmarshal(raw, &q) != nil || !q.localTrainer(forgeRoot()) {
		return false
	}
	// The managed launcher checks the trainer script digest before --help.
	help, err := exec.CommandContext(ctx, q.Tools[0].Executable, "--help").Output()
	if err != nil || !strings.Contains(string(help), "qlora_sft") || !strings.Contains(string(help), "--quantization-bits") {
		return false
	}
	python := filepath.Join(forgeRoot(), "toolchain", "venv", "bin", "python")
	return exec.CommandContext(ctx, python, "-E", "-P", "-c", quantizationProbe).Run() == nil
}
