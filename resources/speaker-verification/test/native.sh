#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
runtime=$(vrooli resource status speaker-verification --json |
    jq -er '.resource | select(.artifact_verification == "verified") | .raw.artifact_path')
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export SPEAKER_VERIFICATION_PROFILE_DIR="$scratch/profiles" SPEAKER_VERIFICATION_TEMP_DIR="$scratch/tmp"
export SPEAKER_VERIFICATION_MODEL_CACHE="$scratch/cache" HF_HOME="$scratch/hf"
export SPEAKER_VERIFICATION_DEVICE=cpu CUDA_VISIBLE_DEVICES=-1 HF_HUB_OFFLINE=1
export OMP_NUM_THREADS=2 PYTHONNOUSERSITE=1 PYTHONDONTWRITEBYTECODE=1
export PYTHONPATH="$PWD/server:$runtime/wheels"
"$runtime/runtime/bin/python3.12" -B -c '
import server, unittest
suite = unittest.defaultTestLoader.discover("test", pattern="test_profiles.py")
result = unittest.TextTestRunner().run(suite)
raise SystemExit(int(not result.testsRun or not result.wasSuccessful() or bool(result.skipped)))
'
