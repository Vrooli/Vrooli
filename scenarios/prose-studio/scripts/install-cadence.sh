#!/usr/bin/env bash
# Local research only. Cadence-9B by abhisheke203, CC BY-NC 4.0.
# https://huggingface.co/abhisheke203/cadence-9b
set -euo pipefail
scripts=$(cd "$(dirname "$0")" && pwd)
bin=${OLLAMA_BIN:-ollama}
command -v "$bin" >/dev/null || { echo "Set OLLAMA_BIN to the installed Ollama executable" >&2; exit 1; }
export OLLAMA_HOST=http://127.0.0.1:11434
mkdir -p "${XDG_CACHE_HOME:-$HOME/.cache}/prose-studio"
cd "${XDG_CACHE_HOME:-$HOME/.cache}/prose-studio"
if [[ ! -f cadence.gguf ]]; then
    curl -fLSs --retry 3 -C - -o cadence.gguf.part https://huggingface.co/bartowski/abhisheke203_cadence-9b-GGUF/resolve/22d452aa4e02a8218afda394e4ad8e0e96ddeb3c/abhisheke203_cadence-9b-Q4_K_M.gguf
    mv cadence.gguf.part cadence.gguf
fi
echo 'ebb8d6629eae29c6b7cf0c7815392a6d01bda37e379de4d56e192001aa199d94  cadence.gguf' | sha256sum -c -
python3 "$scripts/cadence_gguf.py"
echo "e8cf9320efe445de3924811a9d5a5e44ce99766f3e5ec60e21da6e8b77f89431  cadence-split.gguf" | sha256sum -c -
cat >Cadence.Modelfile <<'MODEL'
FROM ./cadence-split.gguf
LICENSE """Cadence-9B by abhisheke203 https://huggingface.co/abhisheke203/cadence-9b
CC BY-NC 4.0 https://creativecommons.org/licenses/by-nc/4.0/
Q4_K_M quantization by bartowski, tensor index split for Ollama. Noncommercial use only."""
PARAMETER temperature 0.9
PARAMETER top_p 1.0
PARAMETER min_p 0.05
PARAMETER repeat_penalty 1.02
PARAMETER num_ctx 16384
MODEL
"$bin" create cadence:9b-nc -f Cadence.Modelfile
