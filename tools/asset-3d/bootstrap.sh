#!/usr/bin/env bash
# Idempotent runtime bootstrap for tools/asset-3d.
# Creates cached Python runtimes outside the repository, and optionally downloads
# the Dust research model (CC-BY-NC-4.0) or pinned TripoSR (MIT) weights.
set -euo pipefail

CACHE="${ASSET3D_CACHE:-$HOME/.vrooli/cache/asset-3d}"
DATA="${ASSET3D_DATA:-$HOME/.vrooli/data/vrooli/asset-3d}"
DOWNLOAD_DUST=0
DOWNLOAD_TRIPOSR=0
for arg in "$@"; do
  case "$arg" in
    --with-dust-model) DOWNLOAD_DUST=1 ;;
    --with-triposr) DOWNLOAD_TRIPOSR=1 ;;
    -h|--help)
      echo "usage: tools/asset-3d/bootstrap.sh [--with-dust-model] [--with-triposr]"
      echo "  --with-dust-model  download Sandflow/dust-research-v1-2b (~5.1 GB, CC-BY-NC-4.0)"
      echo "  --with-triposr     download stabilityai/TripoSR checkpoint (~1.7 GB, MIT)"
      exit 0
      ;;
    *) echo "unknown option: $arg" >&2; exit 2 ;;
  esac
done

if ! command -v uv >/dev/null 2>&1; then
  echo "uv is required (https://docs.astral.sh/uv/). Install uv and rerun." >&2
  exit 1
fi
mkdir -p "$CACHE" "$DATA/models"

SAND3D_PY="$CACHE/sand3d-venv/bin/python"
if [ ! -x "$SAND3D_PY" ]; then
  echo "[asset-3d] creating Sand3D runtime (Python 3.13 + bpy + sand3d)"
  uv venv --python 3.13 "$CACHE/sand3d-venv"
fi
uv pip install --python "$SAND3D_PY" "sand3d==1.7.0" "trimesh==5.2.2" >/dev/null
echo "[asset-3d] Sand3D runtime ready: $SAND3D_PY"

# Dust inference runtime. Prefer a real Python 3.12 with system packages if present;
# install torch + torchvision together so their ABI versions match.
DUST_PY="$CACHE/dust-venv/bin/python"
if [ ! -x "$DUST_PY" ]; then
  echo "[asset-3d] creating Dust inference runtime (Python 3.12 + torch + transformers)"
  if [ -x /usr/bin/python3.12 ] && python3 -c 'import torch, torchvision' >/dev/null 2>&1; then
    uv venv --python /usr/bin/python3.12 --system-site-packages "$CACHE/dust-venv"
  else
    uv venv --python 3.12 "$CACHE/dust-venv"
  fi
fi
uv pip install --python "$DUST_PY" "transformers==5.27.1" "accelerate" "safetensors" "pillow" >/dev/null
# If the venv's torch and torchvision ABI disagree, install a matching pair.
if ! "$DUST_PY" -c 'import torch, torchvision, transformers' >/dev/null 2>&1; then
  echo "[asset-3d] aligning torch/torchvision in Dust runtime"
  uv pip install --python "$DUST_PY" "torch" "torchvision" >/dev/null
fi
"$DUST_PY" -c 'import torch, torchvision, transformers; print(f"[asset-3d] Dust runtime ready: torch {torch.__version__}, transformers {transformers.__version__}, cuda={torch.cuda.is_available()}")'

if [ "$DOWNLOAD_DUST" -eq 1 ]; then
  DUST_DIR="$DATA/models/dust-research-v1-2b"
  if [ -f "$DUST_DIR/config.json" ] && [ -f "$DUST_DIR/model.safetensors" ]; then
    echo "[asset-3d] Dust model already present: $DUST_DIR"
  else
    echo "[asset-3d] downloading Sandflow/dust-research-v1-2b (CC-BY-NC-4.0; ~5.1 GB)"
    if command -v hf >/dev/null 2>&1; then
      hf download Sandflow/dust-research-v1-2b --local-dir "$DUST_DIR"
    elif [ -x "$CACHE/dust-venv/bin/hf" ]; then
      "$CACHE/dust-venv/bin/hf" download Sandflow/dust-research-v1-2b --local-dir "$DUST_DIR"
    else
      echo "hf CLI not found; install huggingface_hub or download https://huggingface.co/Sandflow/dust-research-v1-2b manually to $DUST_DIR" >&2
      exit 1
    fi
  fi
fi

if [ "$DOWNLOAD_TRIPOSR" -eq 1 ]; then
  TRI_DIR="$DATA/models/triposr"
  if [ -f "$TRI_DIR/config.yaml" ] && [ -f "$TRI_DIR/model.ckpt" ]; then
    echo "[asset-3d] TripoSR weights already present: $TRI_DIR"
  else
    echo "[asset-3d] downloading stabilityai/TripoSR (MIT; ~1.7 GB)"
    if command -v hf >/dev/null 2>&1; then
      hf download stabilityai/TripoSR --local-dir "$TRI_DIR"
    else
      echo "hf CLI not found; download https://huggingface.co/stabilityai/TripoSR manually to $TRI_DIR" >&2
      exit 1
    fi
  fi
fi

python3 "$(dirname "$0")/asset3d.py" doctor
