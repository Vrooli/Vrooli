#!/usr/bin/env bash
# Provision the isolated Python engine environment for model-forge.
#
# The environment reuses the host's CUDA torch build through
# --system-site-packages, then installs the pinned packages in toolchain.lock.
# It writes thin wrapper executables so the plan can pin one exact executable
# per engine. Re-run after changing toolchain.lock or moving the repository.
set -euo pipefail

here="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
data_root="${RESOURCE_DATA_DIR:-$HOME/.local/share/vrooli/resources/model-forge}"
toolchain_dir="${MODEL_FORGE_TOOLCHAIN_DIR:-$data_root/toolchain/venv}"
python="${MODEL_FORGE_SYSTEM_PYTHON:-python3}"

if [ ! -f "$here/toolchain.lock" ]; then
  echo "toolchain.lock is missing next to $0" >&2
  exit 1
fi

if [ ! -x "$toolchain_dir/bin/python" ]; then
  mkdir -p "$(dirname "$toolchain_dir")"
  if "$python" -m virtualenv --version >/dev/null 2>&1; then
    "$python" -m virtualenv --system-site-packages "$toolchain_dir"
  else
    "$python" -m venv --system-site-packages "$toolchain_dir"
  fi
fi

"$toolchain_dir/bin/python" -m pip install --quiet --disable-pip-version-check -r "$here/toolchain.lock"
"$toolchain_dir/bin/python" -c "import torch,transformers,peft,bitsandbytes,datasets,diffusers;print('torch',torch.__version__,'cuda',torch.cuda.is_available(),'transformers',transformers.__version__,'peft',peft.__version__,'bitsandbytes',bitsandbytes.__version__,'datasets',datasets.__version__,'diffusers',diffusers.__version__)"

wrap() {
  local name="$1" script="$2" expected
  expected="$(sha256_file "$here/$script")"
  cat > "$toolchain_dir/bin/$name" <<EOF
#!/usr/bin/env bash
set -euo pipefail
script="$here/$script"
expected="$expected"
if command -v sha256sum >/dev/null 2>&1; then
  actual="\$(sha256sum "\$script" | awk '{print \$1}')"
else
  actual="\$(shasum -a 256 "\$script" | awk '{print \$1}')"
fi
if [ "\$actual" != "\$expected" ]; then
  echo "$name: tool script drift: \$script changed (expected \$expected, got \$actual); re-run tools/provision_toolchain.sh and re-pin the plan" >&2
  exit 3
fi
exec "$toolchain_dir/bin/python" "\$script" "\$@"
EOF
  chmod 0755 "$toolchain_dir/bin/$name"
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

wrap peft-trainer peft_train.py
wrap image-lora-trainer image_lora_train.py
wrap heretic abliterate.py
wrap merge-tool merge_adapter.py
wrap eval-chat eval_chat_server.py
wrap verify-gguf verify_gguf_export.py

converter="${MODEL_FORGE_GGUF_CONVERTER:-$data_root/toolchain/llama.cpp-b12224/convert_hf_to_gguf.py}"
quantizer="${MODEL_FORGE_LLAMA_QUANTIZE:-$data_root/toolchain/llama.cpp-b12224/build/bin/llama-quantize}"

cat <<EOF
model-forge toolchain ready: $toolchain_dir

export MODEL_FORGE_PEFT_TRAINER="$toolchain_dir/bin/peft-trainer"
export MODEL_FORGE_IMAGE_LORA_TRAINER="$toolchain_dir/bin/image-lora-trainer"
export MODEL_FORGE_HERETIC="$toolchain_dir/bin/heretic"
export MODEL_FORGE_MERGE_TOOL="$toolchain_dir/bin/merge-tool"
export MODEL_FORGE_EVAL_CHAT="$toolchain_dir/bin/eval-chat"
export MODEL_FORGE_VERIFY_GGUF="$toolchain_dir/bin/verify-gguf"
EOF
if [ -f "$converter" ]; then
  echo "export MODEL_FORGE_GGUF_CONVERTER=\"$converter\""
else
  echo "# GGUF converter not found at $converter; export MODEL_FORGE_GGUF_CONVERTER before an export" >&2
fi
if [ -x "$quantizer" ]; then
  echo "export MODEL_FORGE_LLAMA_QUANTIZE=\"$quantizer\""
else
  echo "# llama-quantize not built at $quantizer; quantized GGUF export is unavailable until it is built" >&2
fi
