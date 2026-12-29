package models

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Match the Forge PEFT text-row path with the actual pinned tokenizer. The
// optimizer step count is an estimate for one device using epoch scheduling.
const measureProbe = `
import sys, os, json, math
os.environ.update(HF_HUB_OFFLINE="1",TRANSFORMERS_OFFLINE="1",HF_HUB_DISABLE_TELEMETRY="1")
from transformers import AutoTokenizer
model,rows,epochs=sys.argv[1:]
tokenizer=AutoTokenizer.from_pretrained(model,local_files_only=True,trust_remote_code=False)
if not tokenizer.chat_template:
    raise ValueError("missing chat template for held-out evaluation")
tokens=longest=count=0
with open(rows,encoding="utf-8") as data:
    for line in data:
        size=len(tokenizer(json.loads(line)["text"],add_special_tokens=True,truncation=False)["input_ids"])
        if not 2 <= size <= 1024:
            raise ValueError("empty labels or truncated passage")
        count+=1
        longest=max(longest,size)
        tokens+=size
steps=math.ceil(math.ceil(count/16)*float(epochs))
if steps<1:
    raise ValueError("zero steps")
print(json.dumps(dict(objective="continuation",rows=count,tokens=tokens,longest=longest,truncated=0,estimatedOptimizerSteps=steps)))
`

func measure(ctx context.Context, dir string, base writingBase, manifest string, r recipe) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	root := forgeRoot()
	args := []string{"-E", "-P", "-c", measureProbe, filepath.Join(root, "models", base.ID), filepath.Join(filepath.Dir(manifest), "train.jsonl"), encode(r.Parameters.Epochs)}
	out, e := exec.CommandContext(ctx, filepath.Join(root, "toolchain", "venv", "bin", "python"), args...).Output()
	if e != nil || !json.Valid(out) {
		return nil, errors.New("Check the installed Forge tokenizer and chat template. Each training passage must yield 2–1,024 tokens.")
	}
	return out, os.WriteFile(filepath.Join(dir, "tokenization.json"), out, 0600)
}
