"""Local TripoSR runner (MIT weights) used when Image Tools' image_to_object route is unavailable.

Requires a Python runtime with torch, trimesh, omegaconf, einops, scikit-image,
transformers and huggingface_hub, plus the pinned source profile from
~/.vrooli/opt/triposr-source/adapter/source and weights in --model-dir
(config.yaml + model.ckpt). This script mirrors Image Tools' validated sidecar
contract: square gray-composited foreground, outward winding repair, inspected GLB.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
import time
from pathlib import Path


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with open(path, "rb") as stream:
        for block in iter(lambda: stream.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--source-dir", required=True)
    parser.add_argument("--model-dir", required=True)
    parser.add_argument("--image", required=True)
    parser.add_argument("--out-glb", required=True)
    parser.add_argument("--receipt", required=True)
    parser.add_argument("--device", choices=("cuda", "cpu"), default="cuda")
    parser.add_argument("--resolution", type=int, choices=(128, 256), default=256)
    args = parser.parse_args()

    started = time.time()
    receipt = {"schema": "vrooli.asset-3d.triposr/v1", "status": "failed", "license": "MIT"}
    try:
        import numpy as np
        import torch
        import trimesh
        from PIL import Image

        source_dir = Path(args.source_dir).resolve()
        sys.path.insert(0, str(source_dir))
        from tsr.system import TSR

        model_dir = Path(args.model_dir)
        if not (model_dir / "config.yaml").is_file() or not (model_dir / "model.ckpt").is_file():
            raise FileNotFoundError(f"TripoSR weights need config.yaml and model.ckpt in {model_dir}")
        if args.device == "cuda" and not torch.cuda.is_available():
            raise RuntimeError("CUDA requested but unavailable")
        device = "cuda:0" if args.device == "cuda" else "cpu"

        img = Image.open(args.image).convert("RGBA")
        arr = np.asarray(img)
        alpha = arr[..., 3]
        foreground = alpha >= 128
        if not foreground.any():
            foreground = np.ones(alpha.shape, dtype=bool)
        ys, xs = np.nonzero(foreground)
        x0, x1, y0, y1 = int(xs.min()), int(xs.max()) + 1, int(ys.min()), int(ys.max()) + 1
        rgb = arr[y0:y1, x0:x1, :3].astype(np.float32) / 255.0
        a = alpha[y0:y1, x0:x1].astype(np.float32) / 255.0
        comp = rgb * a[..., None] + (1 - a[..., None]) * 0.5
        side = max(comp.shape[0], comp.shape[1])
        square = np.full((side, side, 3), 0.5, dtype=np.float32)
        oy, ox = (side - comp.shape[0]) // 2, (side - comp.shape[1]) // 2
        square[oy:oy + comp.shape[0], ox:ox + comp.shape[1]] = comp
        target = max(1, int(np.ceil(side / 0.85)))
        canvas = np.full((target, target, 3), 0.5, dtype=np.float32)
        off = (target - side) // 2
        canvas[off:off + side, off:off + side] = square
        prepared = Image.fromarray(np.clip(canvas * 255.0, 0, 255).astype(np.uint8), "RGB")

        model = TSR.from_pretrained(str(model_dir), config_name="config.yaml", weight_name="model.ckpt")
        model.renderer.set_chunk_size(8192)
        model.to(device)
        with torch.inference_mode():
            codes = model([prepared], device=device)
            meshes = model.extract_mesh(codes, has_vertex_color=True, resolution=args.resolution)
        if len(meshes) != 1 or not isinstance(meshes[0], trimesh.Trimesh):
            raise RuntimeError("TripoSR returned an unexpected mesh count or type")
        mesh = meshes[0]
        # Repair consistently-inward closed components.
        faces = np.asarray(mesh.faces)
        if mesh.is_watertight and float(mesh.volume) < 0:
            faces = faces[:, [0, 2, 1]]
            mesh = trimesh.Trimesh(vertices=mesh.vertices, faces=faces, vertex_colors=getattr(mesh.visual, "vertex_colors", None), process=False)
        out = Path(args.out_glb)
        out.parent.mkdir(parents=True, exist_ok=True)
        data = mesh.export(file_type="glb")
        out.write_bytes(data if isinstance(data, bytes) else bytes(data))
        receipt.update({
            "status": "ok",
            "output": str(out),
            "output_bytes": out.stat().st_size,
            "output_sha256": hashlib.sha256(out.read_bytes()).hexdigest(),
            "vertices": int(len(mesh.vertices)),
            "triangles": int(len(mesh.faces)),
            "source_commit": "107cefdc244c39106fa830359024f6a2f1c78871",
            "model_revision": "5b521936b01fbe1890f6f9baed0254ab6351c04a",
            "checkpoint_sha256": sha256_file(model_dir / "model.ckpt"),
            "input_sha256": sha256_file(Path(args.image)),
            "device": device,
            "resolution": args.resolution,
            "latency_s": round(time.time() - started, 2),
        })
    except Exception as exc:  # noqa: BLE001
        receipt.update({"status": "failed", "error": f"{type(exc).__name__}: {exc}", "latency_s": round(time.time() - started, 2)})
    Path(args.receipt).parent.mkdir(parents=True, exist_ok=True)
    Path(args.receipt).write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(receipt))
    return 0 if receipt["status"] == "ok" else 1


if __name__ == "__main__":
    raise SystemExit(main())
