#!/usr/bin/env python3
"""Asset-3D: batch image/text -> 3D asset pipeline with cross-technology transfer.

Data-driven registries live in packages/asset-3d/ (routes, targets, styles,
starter batches). Staging/light recipes live in
templates/video/craft/3d/staging.json. This tool orchestrates:

  plan -> generate-images -> generate-3d -> normalize -> transfer -> verify

All runtime outputs go to the caller's --out directory; nothing is written
inside the repository source tree. See tools/asset-3d/README.md.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
REGISTRY_DIR = ROOT / "packages" / "asset-3d"
REGISTRY_CLI = REGISTRY_DIR / "bin" / "registry.mjs"
PRESETS_FILE = REGISTRY_DIR / "presets.json"
STAGING_FILE = ROOT / "templates" / "video" / "craft" / "3d" / "staging.json"
BACKENDS = HERE / "backends"
BLENDER_WORKER = BACKENDS / "blender_worker.py"
DUST_SCRIPT = BACKENDS / "dust_generate.py"
SAND3D_SCRIPT = BACKENDS / "run_sand3d.py"
TRIPOSR_SCRIPT = BACKENDS / "triposr_local.py"

sys.path.insert(0, str(HERE))
import transfers  # noqa: E402


def _env_path(name: str, default: Path) -> Path:
    value = os.environ.get(name)
    return Path(value).expanduser() if value else default


NODE = shutil.which("node") or os.environ.get("ASSET3D_NODE", "node")
BLENDER = os.environ.get("ASSET3D_BLENDER") or shutil.which("blender") or "/usr/bin/blender"
SAND3D_PYTHON = _env_path("ASSET3D_SAND3D_PYTHON", Path.home() / ".vrooli/cache/asset-3d/sand3d-venv/bin/python")
DUST_PYTHON = _env_path("ASSET3D_DUST_PYTHON", Path.home() / ".vrooli/cache/asset-3d/dust-venv/bin/python")
DUST_MODEL = _env_path("ASSET3D_DUST_MODEL", Path.home() / ".vrooli/data/vrooli/asset-3d/models/dust-research-v1-2b")
TRIPOSR_PYTHON = _env_path("ASSET3D_TRIPOSR_PYTHON", DUST_PYTHON)
TRIPOSR_SOURCE = _env_path("ASSET3D_TRIPOSR_SOURCE", Path.home() / ".vrooli/opt/triposr-source/adapter/source")
TRIPOSR_MODEL = _env_path("ASSET3D_TRIPOSR_MODEL", Path.home() / ".vrooli/data/vrooli/asset-3d/models/triposr")
IMAGE_TOOLS = os.environ.get("ASSET3D_IMAGE_TOOLS") or shutil.which("image-tools") or "image-tools"
DEFAULT_TARGETS = ["blender", "threejs", "cpp", "minecraft", "roblox"]
DEFAULT_LODS = [{"id": "lod1", "ratio": 0.5}, {"id": "lod2", "ratio": 0.25}]


def now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def sha256_file(path: str | Path) -> str:
    return transfers.sha256_file(path)


def file_info(path: Path, base: Path | None = None) -> dict:
    rec = {"path": str(path.relative_to(base) if base else path), "bytes": path.stat().st_size, "sha256": sha256_file(path)}
    return rec


def load_json(path: str | Path) -> Any:
    return json.loads(Path(path).read_text(encoding="utf-8"))


def write_json(path: str | Path, value: Any) -> None:
    transfers.write_json(path, value)


def run_registry(args: list[str], json_output: bool = True) -> Any:
    if not shutil.which(NODE) and not Path(NODE).exists():
        raise RuntimeError("node is required for packages/asset-3d/bin/registry.mjs")
    proc = subprocess.run([NODE, str(REGISTRY_CLI), *args], capture_output=True, text=True, timeout=120)
    if proc.returncode != 0:
        raise RuntimeError(f"registry {' '.join(args)} failed: {(proc.stderr or proc.stdout).strip()[-1200:]}")
    if json_output:
        return json.loads(proc.stdout)
    return proc.stdout


def run_cmd(cmd: list[str], *, env: dict | None = None, cwd: str | Path | None = None, timeout: float = 600, label: str = "") -> subprocess.CompletedProcess:
    proc = subprocess.run([str(c) for c in cmd], capture_output=True, text=True, env=env, cwd=str(cwd) if cwd else None, timeout=timeout)
    if proc.returncode != 0:
        tail = (proc.stderr or proc.stdout or "").strip()[-2000:]
        raise RuntimeError(f"{label or cmd[0]} failed (exit {proc.returncode}): {tail}")
    return proc


def blender_env() -> dict:
    env = dict(os.environ)
    env.pop("PYTHONPATH", None)
    env["PYTHONNOUSERSITE"] = "1"
    if Path("/usr/lib/python3/dist-packages/numpy").exists():
        env.setdefault("PYTHONHOME", "/usr")
    return env


def sandbox_env() -> dict:
    env = {
        "PATH": "/usr/bin:/bin",
        "LANG": "C.UTF-8",
        "PYTHONDONTWRITEBYTECODE": "1",
        "PYTHONIOENCODING": "utf-8",
        "OMP_NUM_THREADS": "1",
    }
    for key in ("HOME", "TMPDIR"):
        env[key] = str(Path(tempfile.gettempdir()))
    return env


def load_staging() -> dict:
    if not STAGING_FILE.is_file():
        raise RuntimeError(f"staging recipes missing: {STAGING_FILE}")
    doc = load_json(STAGING_FILE)
    if doc.get("schema") != "vrooli.video.3d-staging/v1":
        raise RuntimeError("staging.json schema must be vrooli.video.3d-staging/v1")
    ids = set()
    for recipe in doc.get("recipes", []):
        rid = recipe.get("id")
        if not rid or rid in ids:
            raise RuntimeError(f"staging recipe id invalid/duplicate: {rid}")
        ids.add(rid)
    return doc


def recipe_for_asset(asset: dict, staging: dict | None = None) -> dict:
    staging = staging or load_staging()
    recipes = staging["recipes"]
    wanted = asset.get("staging_recipe")
    if wanted:
        for r in recipes:
            if r["id"] == wanted:
                return r
        raise RuntimeError(f"unknown staging recipe {wanted}")
    tags = {asset.get("suit", ""), asset.get("kind", "")}
    for r in recipes:
        if tags & set(r.get("suits", [])):
            return r
    return recipes[0]


def resolve_recipe(recipe_id: str | None, asset: dict, staging: dict | None = None) -> dict:
    staging = staging or load_staging()
    if not recipe_id:
        return recipe_for_asset(asset, staging)
    for r in staging["recipes"]:
        if r["id"] == recipe_id:
            return r
    raise RuntimeError(f"unknown staging recipe {recipe_id}")


def load_presets() -> dict:
    return load_json(PRESETS_FILE)


def load_batch_source(source: str) -> dict:
    path = Path(source).expanduser()
    if path.is_file():
        doc = load_json(path)
        if "batches" in doc:
            raise SystemExit(f"{source} is a presets bundle; pass a batch id or a single-batch JSON file")
        if "assets" not in doc:
            raise SystemExit(f"{source} does not look like a batch (missing assets array)")
        return doc
    presets = load_presets()
    for batch in presets.get("batches", []):
        if batch["id"] == source:
            return batch
    raise SystemExit(f"unknown batch {source!r}; use a preset id or a batch JSON path")


def select_asset_entries(batch: dict, names: str | None, limit: int | None) -> list[dict]:
    assets = list(batch.get("assets", []))
    if names:
        wanted = [n.strip() for n in names.split(",") if n.strip()]
        known = {a["id"] for a in assets}
        missing = [n for n in wanted if n not in known]
        if missing:
            raise SystemExit(f"unknown asset(s) {', '.join(missing)}; available: {', '.join(sorted(known))}")
        assets = [a for a in assets if a["id"] in wanted]
    if limit is not None:
        assets = assets[:limit]
    if not assets:
        raise SystemExit("no assets selected")
    return assets


def load_batch_dir(batch_dir: str | Path) -> tuple[Path, dict]:
    path = Path(batch_dir).expanduser().resolve()
    batch_file = path / "batch.json"
    if not batch_file.is_file():
        raise SystemExit(f"batch directory has no batch.json: {path} (run plan first)")
    return path, load_json(batch_file)


def asset_dir_of(batch_dir: Path, entry: dict) -> Path:
    return batch_dir / entry["dir"]


def selected_assets_from_batch(batch_dir: Path, batch: dict, names: str | None) -> list[dict]:
    assets = list(batch.get("assets", []))
    if names:
        wanted = [n.strip() for n in names.split(",") if n.strip()]
        known = {a["id"] for a in assets}
        missing = [n for n in wanted if n not in known]
        if missing:
            raise SystemExit(f"unknown asset(s) {', '.join(missing)}; available: {', '.join(sorted(known))}")
        assets = [a for a in assets if a["id"] in wanted]
    return assets


def route_summary(route: dict) -> dict:
    return {
        "id": route["id"],
        "name": route["name"],
        "input": route["input"],
        "backend": route["invocation"]["backend"],
        "license": route["license"],
        "provenance": route.get("provenance", []),
        "quality_gates": route.get("quality_gates", []),
        "fallback_route": route.get("fallback_route"),
        "source": "packages/asset-3d/routes.json",
    }


# ---------------------------------------------------------------------------
# plan
# ---------------------------------------------------------------------------


def cmd_plan(args) -> int:
    batch_src = load_batch_source(args.batch)
    entries = select_asset_entries(batch_src, args.assets, args.limit)
    out = Path(args.out).expanduser().resolve()
    out.mkdir(parents=True, exist_ok=True)
    policy = args.license_policy
    targets = [t.strip() for t in args.targets.split(",") if t.strip()] if args.targets else None
    if targets:
        # validate target ids against the registry
        run_registry(["targets-for", "--ids", ",".join(targets)])
    created_at = now_iso()
    batch_meta = {
        "schema": "vrooli.asset-3d.batch/v1",
        "id": batch_src["id"],
        "title": batch_src.get("title", batch_src["id"]),
        "description": batch_src.get("description", ""),
        "source": args.batch,
        "seed": args.seed,
        "license_policy": policy,
        "created_at": created_at,
        "assets": [],
    }
    existing_batch = load_json(out / "batch.json") if (out / "batch.json").is_file() else None
    if existing_batch and existing_batch.get("assets"):
        kept = {a["id"]: a for a in existing_batch["assets"]}
    else:
        kept = {}
    for index, entry in enumerate(entries):
        seed = int(args.seed) + index
        aid = entry["id"]
        adir = out / aid
        (adir / "source").mkdir(parents=True, exist_ok=True)
        style_id = args.style or entry.get("style") or batch_src.get("default_style")
        compose_cmd = ["compose", "--brief", entry["brief"], "--seed", str(seed)]
        if style_id:
            compose_cmd += ["--style", style_id]
        elif entry.get("suit"):
            compose_cmd += ["--suit", entry["suit"]]
        if entry.get("largest_dimension_mm") is not None:
            compose_cmd += ["--largest-dimension-mm", str(entry["largest_dimension_mm"])]
        card = run_registry(compose_cmd)
        target_list = targets or entry.get("targets") or batch_src.get("default_targets") or DEFAULT_TARGETS
        if entry.get("source_mesh"):
            route_input = "mesh"
        elif entry.get("source_program"):
            route_input = "program"
        elif args.skip_images:
            route_input = "text"
        else:
            route_input = "image"
        choose_cmd = ["choose-route", "--input", route_input, "--license-policy", policy]
        if args.route:
            choose_cmd += ["--route", args.route]
        selection = run_registry(choose_cmd)
        route = selection["selected"]
        if route_input in ("image", "text") and not entry.get("style"):
            pass
        brief_record = {
            "schema": "vrooli.asset-3d.brief/v1",
            "id": aid,
            "title": entry.get("title", aid),
            "kind": entry.get("kind", "prop"),
            "suit": entry.get("suit", ""),
            "brief": entry["brief"],
            "batch": batch_src["id"],
            "seed": seed,
            "license_policy": policy,
            "largest_dimension_mm": card["largest_dimension_mm"],
            "staging_recipe": entry.get("staging_recipe"),
            "targets": target_list,
            "style_card": card,
            "route": route_summary(route),
            "source_image": entry.get("source_image"),
            "source_mesh": entry.get("source_mesh"),
            "source_program": entry.get("source_program"),
        }
        write_json(adir / "brief.json", brief_record)
        asset_file = adir / "asset.json"
        existing = load_json(asset_file) if asset_file.is_file() else {}
        manifest = {
            "schema": "vrooli.asset-3d/v1",
            "id": aid,
            "title": brief_record["title"],
            "kind": brief_record["kind"],
            "suit": brief_record["suit"],
            "batch": batch_src["id"],
            "brief": entry["brief"],
            "largest_dimension_mm": card["largest_dimension_mm"],
            "created_at": existing.get("created_at", created_at),
            "updated_at": created_at,
            "seed": seed,
            "license_policy": policy,
            "style_card": card,
            "route": brief_record["route"],
            "license": route["license"],
            "targets_requested": target_list,
            "staging_recipe": brief_record["staging_recipe"],
            "source": existing.get("source", {}),
            "generation": existing.get("generation", {}),
            "normalized": existing.get("normalized", {}),
            "staging": existing.get("staging", {}),
            "targets": existing.get("targets", {}),
            "verification": existing.get("verification", {}),
        }
        write_json(asset_file, manifest)
        rec = kept.get(aid, {"id": aid, "title": manifest["title"], "dir": aid})
        rec.update({"title": manifest["title"], "dir": aid, "route": route["id"], "targets": target_list})
        batch_meta["assets"].append(rec)
    # Keep previously planned assets that were not in this selection.
    selected_ids = {a["id"] for a in batch_meta["assets"]}
    for aid, rec in kept.items():
        if aid not in selected_ids and (out / aid / "asset.json").is_file():
            batch_meta["assets"].append(rec)
    batch_meta["updated_at"] = created_at
    write_json(out / "batch.json", batch_meta)
    summary = {"batch": batch_src["id"], "out": str(out), "assets": [a["id"] for a in batch_meta["assets"]], "license_policy": policy}
    print(json.dumps(summary, indent=2) if args.json else f"planned {len(batch_meta['assets'])} asset(s) in {out} ({policy} license policy)")
    return 0


# ---------------------------------------------------------------------------
# generate-images
# ---------------------------------------------------------------------------


def cmd_generate_images(args) -> int:
    batch_dir, batch = load_batch_dir(args.batch_dir)
    entries = selected_assets_from_batch(batch_dir, batch, args.assets)
    results = []
    for entry in entries:
        adir = asset_dir_of(batch_dir, entry)
        asset = load_json(adir / "asset.json")
        brief = load_json(adir / "brief.json")
        route = asset.get("route", {})
        if route.get("input") != "image" and not brief.get("source_image"):
            results.append({"id": asset["id"], "status": "skipped", "reason": f"route input is {route.get('input')}"})
            continue
        image_path = adir / "source" / "image.png"
        if image_path.is_file() and not args.force:
            asset.setdefault("source", {})["image"] = file_info(image_path, adir)
            write_json(adir / "asset.json", asset)
            results.append({"id": asset["id"], "status": "existing", "image": str(image_path)})
            continue
        source_image = brief.get("source_image")
        if source_image:
            src = Path(source_image).expanduser()
            if not src.is_file():
                raise SystemExit(f"{asset['id']}: source_image not found: {src}")
            image_path.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, image_path)
            receipt = {"schema": "vrooli.asset-3d.image-source/v1", "mode": "existing", "source": str(src), "sha256": sha256_file(image_path)}
            write_json(adir / "source" / "image-source.json", receipt)
            asset.setdefault("source", {})["image"] = file_info(image_path, adir)
            write_json(adir / "asset.json", asset)
            results.append({"id": asset["id"], "status": "copied", "image": str(image_path)})
            continue
        card = asset["style_card"]
        seed = int(asset.get("seed", 1))
        receipt_path = adir / "source" / "image-generation.receipt.json"
        cmd = [
            IMAGE_TOOLS, "ai", "generate",
            "--prompt", card["prompt"],
            "--negative", card["negative_prompt"],
            "--seed", str(seed),
            "--width", str(args.width),
            "--height", str(args.height),
            "--wait",
            "--out", str(image_path),
            "--json",
            "--fallback-policy", "local_only",
        ]
        if args.image_model:
            cmd += ["--model", args.image_model]
        if args.steps:
            cmd += ["--steps", str(args.steps)]
        if args.dry_run:
            results.append({"id": asset["id"], "status": "dry_run", "command": cmd})
            continue
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=args.timeout, env={**os.environ, "IMAGE_TOOLS_APP": "asset-3d"})
        receipt = {
            "schema": "vrooli.asset-3d.image-generation/v1",
            "command": cmd,
            "exit_code": proc.returncode,
            "stdout": proc.stdout[-20000:],
            "stderr": proc.stderr[-10000:],
            "written_at": now_iso(),
        }
        write_json(receipt_path, receipt)
        if proc.returncode != 0 or not image_path.is_file():
            raise SystemExit(f"{asset['id']}: image generation failed (exit {proc.returncode}); see {receipt_path}")
        asset.setdefault("source", {})["image"] = file_info(image_path, adir)
        write_json(adir / "asset.json", asset)
        results.append({"id": asset["id"], "status": "generated", "image": str(image_path)})
    print(json.dumps(results, indent=2) if args.json else "\n".join(f"{r['id']}: {r['status']}" + (f" ({r.get('reason')})" if r.get("reason") else "") for r in results))
    return 0


# ---------------------------------------------------------------------------
# generate-3d
# ---------------------------------------------------------------------------


def _run_sand3d_program(asset_dir: Path, program: Path, out_glb: Path, receipt: Path, form: str, asset: dict) -> None:
    if not Path(SAND3D_PYTHON).is_file():
        raise SystemExit(
            f"sand3d runtime missing at {SAND3D_PYTHON}; create it with tools/asset-3d/bootstrap.sh "
            "(or set ASSET3D_SAND3D_PYTHON)"
        )
    work = asset_dir / "work" / "sand3d-run"
    if work.exists():
        shutil.rmtree(work)
    work.mkdir(parents=True, exist_ok=True)
    cmd = [
        str(SAND3D_PYTHON), str(SAND3D_SCRIPT),
        "--program", str(program),
        "--out", str(out_glb),
        "--form", form,
        "--receipt", str(receipt),
    ]
    proc = subprocess.run(cmd, capture_output=True, text=True, env=sandbox_env(), cwd=str(work), timeout=240)
    (asset_dir / "work").mkdir(parents=True, exist_ok=True)
    (asset_dir / "work" / "sand3d-run.log").write_text((proc.stdout or "") + "\n" + (proc.stderr or ""), encoding="utf-8")
    if proc.returncode != 0 or not out_glb.is_file():
        detail = ""
        if receipt.is_file():
            detail = str(load_json(receipt))
        raise SystemExit(f"{asset['id']}: Sand3D execution failed: {detail or (proc.stderr or proc.stdout)[-1200:]}")
    if out_glb.read_bytes()[:4] != b"glTF":
        raise SystemExit(f"{asset['id']}: Sand3D output is not a GLB")


def _dust_generate(asset_dir: Path, asset: dict, brief: dict, args) -> None:
    if not Path(DUST_PYTHON).is_file():
        raise SystemExit(
            f"Dust runtime missing at {DUST_PYTHON}; create it with tools/asset-3d/bootstrap.sh "
            "and download a Dust model (or set ASSET3D_DUST_PYTHON / ASSET3D_DUST_MODEL)"
        )
    model_dir = Path(args.dust_model or DUST_MODEL)
    if not (model_dir / "config.json").is_file():
        raise SystemExit(f"Dust model not found at {model_dir}; run tools/asset-3d/bootstrap.sh or set ASSET3D_DUST_MODEL")
    program = asset_dir / "source" / "program.py"
    receipt_path = asset_dir / "source" / "generation.dust.receipt.json"
    card = asset["style_card"]
    route = asset["route"]
    cmd = [
        str(DUST_PYTHON), str(DUST_SCRIPT),
        "--model", str(model_dir),
        "--form", card.get("form", "parts"),
        "--max-new-tokens", str(args.max_new_tokens),
        "--temperature", str(args.temperature),
        "--seed", str(asset.get("seed", 0)),
        "--out-program", str(program),
        "--out-receipt", str(receipt_path),
    ]
    if card.get("joints"):
        cmd.append("--joints")
    if card.get("largest_dimension_mm"):
        cmd += ["--largest-dimension-mm", str(card["largest_dimension_mm"])]
    if route.get("input") == "image":
        image = asset_dir / "source" / "image.png"
        if not image.is_file():
            raise SystemExit(f"{asset['id']}: missing source/image.png for image route; run generate-images first")
        cmd += ["--image", str(image)]
    else:
        cmd += ["--text", brief["brief"]]
    env = dict(os.environ)
    proc = subprocess.run(cmd, capture_output=True, text=True, env=env, timeout=args.dust_timeout)
    (asset_dir / "work").mkdir(parents=True, exist_ok=True)
    (asset_dir / "work" / "dust.log").write_text((proc.stdout or "") + "\n" + (proc.stderr or ""), encoding="utf-8")
    if proc.returncode != 0 or not program.is_file():
        detail = str(load_json(receipt_path)) if receipt_path.is_file() else (proc.stderr or proc.stdout)[-1200:]
        raise SystemExit(f"{asset['id']}: Dust generation failed: {detail}")
    asset.setdefault("generation", {})["dust"] = file_info(receipt_path, asset_dir)
    asset["source"]["program"] = file_info(program, asset_dir)


def image_to_object_command(image: Path, zip_path: Path, mesh_resolution: int | None) -> list[str]:
    cmd = [
        IMAGE_TOOLS, "ai", "image-to-object", str(image),
        "--out", str(zip_path), "--wait", "--json", "--fallback-policy", "local_only",
    ]
    if mesh_resolution:
        cmd += ["--mesh-resolution", str(mesh_resolution)]
    return cmd


def _triposr_generate(asset_dir: Path, asset: dict, brief: dict, args) -> None:
    image = asset_dir / "source" / "image.png"
    if not image.is_file():
        raise SystemExit(f"{asset['id']}: missing source/image.png for TripoSR route")
    model_dir = Path(args.triposr_model or TRIPOSR_MODEL)
    source_dir = Path(args.triposr_source or TRIPOSR_SOURCE)
    raw_glb = asset_dir / "source" / "raw.glb"
    receipt_path = asset_dir / "source" / "generation.triposr.receipt.json"
    if Path(TRIPOSR_PYTHON).is_file() and source_dir.is_dir() and (model_dir / "model.ckpt").is_file():
        cmd = [
            str(TRIPOSR_PYTHON), str(TRIPOSR_SCRIPT),
            "--source-dir", str(source_dir),
            "--model-dir", str(model_dir),
            "--image", str(image),
            "--out-glb", str(raw_glb),
            "--receipt", str(receipt_path),
            "--device", args.triposr_device,
        ]
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=600)
        (asset_dir / "work").mkdir(parents=True, exist_ok=True)
        (asset_dir / "work" / "triposr.log").write_text((proc.stdout or "") + "\n" + (proc.stderr or ""), encoding="utf-8")
        if proc.returncode == 0 and raw_glb.is_file():
            asset.setdefault("generation", {})["triposr"] = file_info(receipt_path, asset_dir)
            asset["source"]["raw_mesh"] = file_info(raw_glb, asset_dir)
            return
        detail = str(load_json(receipt_path)) if receipt_path.is_file() else (proc.stderr or proc.stdout)[-1200:]
    else:
        detail = "local TripoSR runtime or weights are not installed"
    # Fallback through Image Tools' governed image_to_object job.
    zip_path = asset_dir / "source" / "image_to_object.zip"
    cmd = image_to_object_command(image, zip_path, args.mesh_resolution)
    proc = subprocess.run(cmd, capture_output=True, text=True, timeout=900, env={**os.environ, "IMAGE_TOOLS_APP": "asset-3d"})
    receipt = {"schema": "vrooli.asset-3d.triposr/v1", "mode": "image-tools", "command": cmd, "exit_code": proc.returncode, "stdout": proc.stdout[-20000:], "stderr": proc.stderr[-10000:], "local_runner_detail": detail}
    write_json(receipt_path, receipt)
    if proc.returncode != 0 or not zip_path.is_file():
        raise SystemExit(f"{asset['id']}: TripoSR failed; local runner detail: {detail}; see {receipt_path}")
    import zipfile
    with zipfile.ZipFile(zip_path) as archive:
        if "model.glb" not in archive.namelist():
            raise SystemExit(f"{asset['id']}: image_to_object ZIP has no model.glb")
        raw_glb.write_bytes(archive.read("model.glb"))
        if "manifest.json" in archive.namelist():
            write_json(asset_dir / "source" / "image_to_object.manifest.json", json.loads(archive.read("manifest.json")))
    asset.setdefault("generation", {})["triposr"] = file_info(receipt_path, asset_dir)
    asset["source"]["raw_mesh"] = file_info(raw_glb, asset_dir)


def cmd_generate_3d(args) -> int:
    batch_dir, batch = load_batch_dir(args.batch_dir)
    entries = selected_assets_from_batch(batch_dir, batch, args.assets)
    results = []
    for entry in entries:
        adir = asset_dir_of(batch_dir, entry)
        asset = load_json(adir / "asset.json")
        brief = load_json(adir / "brief.json")
        route = asset["route"]
        if args.route:
            selection = run_registry(["choose-route", "--input", route.get("input", "image"), "--license-policy", asset.get("license_policy", "local"), "--route", args.route])
            route = route_summary(selection["selected"])
            asset["route"] = route
            asset["license"] = route["license"]
        backend = route["backend"]
        existing_raw = asset.get("source", {}).get("raw_mesh")
        if existing_raw and (adir / existing_raw["path"]).is_file() and not args.force:
            results.append({"id": asset["id"], "status": "existing", "route": route["id"], "backend": backend})
            continue
        (adir / "source").mkdir(parents=True, exist_ok=True)
        if backend == "dust":
            _dust_generate(adir, asset, brief, args)
            program = adir / "source" / "program.py"
            raw_glb = adir / "source" / "raw.glb"
            exec_receipt = adir / "source" / "execution.sand3d.receipt.json"
            form = asset["style_card"].get("form", "parts")
            _run_sand3d_program(adir, program, raw_glb, exec_receipt, form, asset)
            asset.setdefault("generation", {})["sand3d_execution"] = file_info(exec_receipt, adir)
            asset["source"]["raw_mesh"] = file_info(raw_glb, adir)
        elif backend == "procedural":
            program = adir / "source" / "program.py"
            if brief.get("source_program"):
                src = Path(brief["source_program"]).expanduser()
                if not src.is_file():
                    raise SystemExit(f"{asset['id']}: source_program not found: {src}")
                shutil.copy2(src, program)
            if not program.is_file():
                raise SystemExit(f"{asset['id']}: procedural route requires source/program.py or a source_program path")
            asset.setdefault("source", {})["program"] = file_info(program, adir)
            raw_glb = adir / "source" / "raw.glb"
            exec_receipt = adir / "source" / "execution.sand3d.receipt.json"
            form = asset["style_card"].get("form", "parts")
            _run_sand3d_program(adir, program, raw_glb, exec_receipt, form, asset)
            asset.setdefault("generation", {})["sand3d_execution"] = file_info(exec_receipt, adir)
            asset["source"]["raw_mesh"] = file_info(raw_glb, adir)
        elif backend == "existing":
            source = brief.get("source_mesh")
            if not source:
                candidates = sorted((adir / "source").glob("model.*"))
                source = str(candidates[0]) if candidates else None
            if not source:
                raise SystemExit(f"{asset['id']}: existing-mesh route requires brief.source_mesh or source/model.*")
            src = Path(source).expanduser()
            if not src.is_file():
                raise SystemExit(f"{asset['id']}: source mesh not found: {src}")
            suffix = src.suffix.lower() or ".glb"
            dest = adir / "source" / f"raw{suffix}"
            if src.resolve() != dest.resolve():
                shutil.copy2(src, dest)
            asset["source"]["raw_mesh"] = file_info(dest, adir)
        elif backend == "triposr":
            _triposr_generate(adir, asset, brief, args)
        else:
            raise SystemExit(f"{asset['id']}: unknown backend {backend}")
        asset["updated_at"] = now_iso()
        write_json(adir / "asset.json", asset)
        results.append({"id": asset["id"], "status": "generated", "route": route["id"], "backend": backend, "raw_mesh": asset["source"]["raw_mesh"]["path"]})
    print(json.dumps(results, indent=2) if args.json else "\n".join(f"{r['id']}: {r['status']} ({r.get('route')})" for r in results))
    return 0


# ---------------------------------------------------------------------------
# normalize
# ---------------------------------------------------------------------------


def _run_blender_worker(spec: dict, work_dir: Path, timeout: float = 300) -> dict:
    worker = BLENDER
    if not Path(worker).is_file() and not shutil.which(worker):
        raise SystemExit(f"Blender is required for this stage but was not found ({worker})")
    work_dir.mkdir(parents=True, exist_ok=True)
    result_out = work_dir / "blender-result.json"
    if result_out.exists():
        result_out.unlink()
    spec = dict(spec)
    spec["result_out"] = str(result_out)
    spec_path = work_dir / "blender-spec.json"
    write_json(spec_path, spec)
    cmd = [str(worker), "--background", "--python", str(BLENDER_WORKER), "--", str(spec_path)]
    proc = subprocess.run(cmd, capture_output=True, text=True, env=blender_env(), timeout=timeout)
    (work_dir / "blender.log").write_text((proc.stdout or "") + "\n" + (proc.stderr or ""), encoding="utf-8")
    if proc.returncode != 0 or not result_out.is_file():
        raise SystemExit(f"Blender worker failed (exit {proc.returncode}): {(proc.stderr or proc.stdout)[-2000:]}")
    result = load_json(result_out)
    if result.get("status") != "ok":
        raise SystemExit(f"Blender worker returned {result}")
    return result


def cmd_normalize(args) -> int:
    stage_doc = load_staging()
    batch_dir, batch = load_batch_dir(args.batch_dir)
    entries = selected_assets_from_batch(batch_dir, batch, args.assets)
    results = []
    for entry in entries:
        adir = asset_dir_of(batch_dir, entry)
        asset = load_json(adir / "asset.json")
        raw = asset.get("source", {}).get("raw_mesh")
        if not raw:
            raise SystemExit(f"{asset['id']}: no raw mesh; run generate-3d first")
        raw_path = adir / raw["path"]
        if not raw_path.is_file():
            raise SystemExit(f"{asset['id']}: raw mesh missing at {raw_path}")
        if asset.get("normalized", {}).get("glb") and not args.force:
            results.append({"id": asset["id"], "status": "existing", "glb": asset["normalized"]["glb"]})
            continue
        recipe = resolve_recipe(args.recipe or asset.get("staging_recipe"), asset, stage_doc)
        target_mm = float(asset.get("largest_dimension_mm") or asset["style_card"]["largest_dimension_mm"])
        spec = {
            "mode": "normalize",
            "input": str(raw_path),
            "out_dir": str(adir),
            "target_meters": target_mm / 1000.0,
            "asset_id": asset["id"],
            "license": asset.get("license", {}),
            "seed": asset.get("seed", 1),
            "lods": DEFAULT_LODS,
            "inspection_out": str(adir / "mesh" / "inspection.json"),
            "preview": {
                "out_path": str(adir / "mesh" / "preview.png"),
                "recipe": recipe,
            },
        }
        result = _run_blender_worker(spec, adir / "work" / "normalize", timeout=args.timeout)
        glb = adir / "mesh" / "model.glb"
        preview = adir / "mesh" / "preview.png"
        inspection = result.get("inspection", {})
        lods = []
        for lod in inspection.get("lods", []):
            p = adir / lod["path"]
            if p.is_file():
                rec = file_info(p, adir)
                rec["id"] = lod["id"]
                rec["ratio"] = lod["ratio"]
                lods.append(rec)
        normalized = {
            "glb": "mesh/model.glb",
            "sha256": sha256_file(glb),
            "bytes": glb.stat().st_size,
            "units": "m",
            "largest_dimension_m": target_mm / 1000.0,
            "inspection": {k: v for k, v in inspection.items() if k != "lods"},
            "inspection_file": "mesh/inspection.json",
            "lods": lods,
            "preview": file_info(preview, adir) if preview.is_file() else None,
        }
        asset["normalized"] = normalized
        asset["staging"] = {"recipe_id": recipe["id"], "source": "templates/video/craft/3d/staging.json", "recipe": recipe}
        asset["updated_at"] = now_iso()
        write_json(adir / "asset.json", asset)
        results.append({"id": asset["id"], "status": "normalized", "glb": "mesh/model.glb", "triangles": inspection.get("triangles"), "preview": "mesh/preview.png" if preview.is_file() else None})
    print(json.dumps(results, indent=2) if args.json else "\n".join(f"{r['id']}: {r['status']}" for r in results))
    return 0


# ---------------------------------------------------------------------------
# transfer
# ---------------------------------------------------------------------------


def cmd_transfer(args) -> int:
    stage_doc = load_staging()
    batch_dir, batch = load_batch_dir(args.batch_dir)
    entries = selected_assets_from_batch(batch_dir, batch, args.assets)
    requested_targets = [t.strip() for t in args.to.split(",") if t.strip()] if args.to else None
    results = []
    for entry in entries:
        adir = asset_dir_of(batch_dir, entry)
        asset = load_json(adir / "asset.json")
        norm = asset.get("normalized", {})
        if not norm.get("glb"):
            raise SystemExit(f"{asset['id']}: normalize first (no mesh/model.glb in asset.json)")
        canonical = adir / norm["glb"]
        if not canonical.is_file():
            raise SystemExit(f"{asset['id']}: normalized GLB missing at {canonical}")
        targets_ids = requested_targets or asset.get("targets_requested") or DEFAULT_TARGETS
        target_records = run_registry(["targets-for", "--ids", ",".join(targets_ids)])
        target_by_id = {t["id"]: t for t in target_records}
        recipe = resolve_recipe(args.recipe or asset.get("staging", {}).get("recipe_id") or asset.get("staging_recipe"), asset, stage_doc)
        work_dir = adir / "work" / "transfer"
        if work_dir.exists():
            shutil.rmtree(work_dir)
        work_dir.mkdir(parents=True, exist_ok=True)
        targets_root = adir / "targets"
        for tid in targets_ids:
            tdir = targets_root / tid
            if tdir.exists():
                shutil.rmtree(tdir)
            tdir.mkdir(parents=True, exist_ok=True)
        # Prepare target-tool work through one Blender launch.
        spec: dict[str, Any] = {"mode": "prepare_targets", "input": str(canonical), "asset_id": asset["id"], "seed": asset.get("seed", 1)}
        exports = {}
        roblox_obj_copy = None
        for fmt in ("obj", "fbx", "stl"):
            if fmt in target_by_id:
                ext = "obj" if fmt == "obj" else fmt
                exports[fmt] = str(targets_root / fmt / f"model.{ext}")
        if "roblox" in target_by_id:
            roblox_obj = targets_root / "roblox" / "model.obj"
            if "obj" in exports:
                roblox_obj_copy = roblox_obj
            else:
                exports["obj"] = str(roblox_obj)
        if exports:
            spec["exports"] = exports
        if "cpp" in target_by_id:
            if args.max_cpp_vertices:
                max_vertices = args.max_cpp_vertices
            else:
                max_vertices = int(target_by_id["cpp"].get("options", {}).get("max_vertices", 24000))
            spec["cpp"] = {"out": str(work_dir / "cpp_mesh.json"), "max_vertices": max_vertices}
        voxel_targets = [tid for tid in ("minecraft", "roblox") if tid in target_by_id]
        if voxel_targets:
            if args.voxel_resolution:
                resolution = int(args.voxel_resolution)
            else:
                resolution = max(int(target_by_id[tid].get("options", {}).get("voxel_resolution", 24)) for tid in voxel_targets)
            spec["voxels"] = {"out": str(work_dir / "voxels.json"), "resolution": resolution}
        if "blender" in target_by_id:
            bdir = targets_root / "blender"
            spec["scene"] = {
                "blend": str(bdir / "scene.blend"),
                "manifest": str(bdir / "scene_manifest.json"),
                "preview": str(bdir / "preview.png"),
                "recipe": recipe,
                "title": asset.get("title", asset["id"]),
                "asset_id": asset["id"],
                "source_glb": str(canonical),
            }
        if any(k in spec for k in ("exports", "cpp", "voxels", "scene")):
            _run_blender_worker(spec, work_dir, timeout=args.timeout)
        if roblox_obj_copy is not None:
            roblox_obj_copy.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(exports["obj"], roblox_obj_copy)
        target_entries = dict(asset.get("targets", {}))
        for tid in targets_ids:
            tdir = targets_root / tid
            record = target_by_id[tid]
            extra_receipt: dict = {}
            if tid == "blender":
                files = [tdir / "scene.blend", tdir / "scene_manifest.json", tdir / "preview.png"]
                write_json(tdir / "scene_recipe.json", recipe)
                (tdir / "README.md").write_text(
                    f"# Blender scene — {asset.get('title', asset['id'])}\n\n`scene.blend` contains the normalized GLB staged with `{recipe['id']}` from `templates/video/craft/3d/staging.json`.\n`scene_manifest.json` records camera, lights, bounds and source recipe. `preview.png` is rendered from the same scene.\n",
                    encoding="utf-8",
                )
                files += [tdir / "scene_recipe.json", tdir / "README.md"]
            elif tid == "threejs":
                files = transfers.write_threejs(asset, canonical, tdir, record)
            elif tid == "cpp":
                mesh_data = load_json(work_dir / "cpp_mesh.json")
                files, compile_receipt = transfers.write_cpp(asset, mesh_data, tdir, record)
                extra_receipt["compile"] = compile_receipt
                extra_receipt["decimated"] = mesh_data.get("decimated")
                extra_receipt["source_vertex_count"] = mesh_data.get("source_vertex_count")
                extra_receipt["source_triangle_count"] = mesh_data.get("source_triangle_count")
            elif tid == "minecraft":
                voxels_data = load_json(work_dir / "voxels.json")
                files = transfers.write_minecraft(asset, voxels_data, tdir, record, record.get("options"))
                extra_receipt["voxel_resolution"] = voxels_data.get("resolution")
                extra_receipt["voxel_count"] = len(voxels_data.get("voxels", []))
            elif tid == "roblox":
                voxels_data = load_json(work_dir / "voxels.json")
                files = transfers.write_roblox(asset, voxels_data, tdir, record, record.get("options"), canonical_glb=canonical)
                if not (tdir / "model.obj").is_file():
                    raise SystemExit(f"{asset['id']}: roblox model.obj was not exported")
                files.append(tdir / "model.obj")
                extra_receipt["voxel_resolution"] = voxels_data.get("resolution")
                extra_receipt["voxel_count"] = len(voxels_data.get("voxels", []))
            elif tid == "gltf":
                dest = tdir / "model.glb"
                shutil.copy2(canonical, dest)
                files = [dest]
            elif tid in ("obj", "fbx", "stl"):
                files = [tdir / f"model.{tid}"]
            else:
                raise SystemExit(f"no writer for target {tid}")
            missing = [str(p) for p in files if not Path(p).is_file()]
            if missing:
                raise SystemExit(f"{asset['id']} target {tid}: missing outputs {missing}")
            records = [file_info(Path(p), tdir) for p in files]
            receipt = {
                "schema": "vrooli.asset-3d.target-receipt/v1",
                "asset_id": asset["id"],
                "target": tid,
                "written_at": now_iso(),
                "canonical_glb": {"path": norm["glb"], "sha256": norm.get("sha256")},
                "options": record.get("options", {}) if tid in ("minecraft", "roblox", "cpp") else {},
                "files": records,
                "limits": record.get("limits", []),
                "verification": {},
                **extra_receipt,
            }
            if tid == "blender":
                receipt["staging_recipe"] = recipe["id"]
            write_json(tdir / "receipt.json", receipt)
            target_entries[tid] = {
                "status": "complete",
                "dir": f"targets/{tid}",
                "receipt": f"targets/{tid}/receipt.json",
                "files": records,
                "staging_recipe": recipe["id"] if tid == "blender" else None,
                "voxel_count": extra_receipt.get("voxel_count"),
                "compile_status": (extra_receipt.get("compile") or {}).get("status"),
            }
        asset["targets"] = target_entries
        asset["updated_at"] = now_iso()
        write_json(adir / "asset.json", asset)
        results.append({"id": asset["id"], "status": "transferred", "targets": targets_ids})
    print(json.dumps(results, indent=2) if args.json else "\n".join(f"{r['id']}: {r['status']} -> {', '.join(r['targets'])}" for r in results))
    return 0


# ---------------------------------------------------------------------------
# verify
# ---------------------------------------------------------------------------


def _decode_png(path: Path) -> tuple[bool, str]:
    if not path.is_file():
        return False, f"preview PNG missing: {path.name}"
    try:
        from PIL import Image
        with Image.open(path) as img:
            img.verify()
        return True, "ok"
    except Exception as exc:  # noqa: BLE001
        return False, f"preview PNG invalid: {exc}"


def _verify_target(asset_dir: Path, tid: str, target_entry: dict) -> list[str]:
    errors = []
    tdir = asset_dir / "targets" / tid
    if not tdir.is_dir():
        return [f"target directory missing: targets/{tid}"]
    for rec in target_entry.get("files", []):
        p = tdir / rec["path"]
        if not p.is_file():
            errors.append(f"target {tid}: missing {rec['path']}")
            continue
        if p.stat().st_size != rec["bytes"]:
            errors.append(f"target {tid}: size mismatch for {rec['path']}")
        if sha256_file(p) != rec["sha256"]:
            errors.append(f"target {tid}: hash mismatch for {rec['path']}")
    if any("missing" in e or "mismatch" in e for e in errors):
        return errors
    if tid == "blender":
        blend = tdir / "scene.blend"
        if not blend.is_file() or blend.stat().st_size < 1000:
            errors.append("target blender: scene.blend missing or too small")
        elif blend.read_bytes()[:7] != b"BLENDER" and blend.read_bytes()[:4] != b"\x28\xb5\x2f\xfd":
            errors.append("target blender: scene.blend has an unrecognized header")
        manifest_path = tdir / "scene_manifest.json"
        try:
            manifest = load_json(manifest_path)
            if manifest.get("schema") != "vrooli.asset-3d.blender-scene/v1":
                errors.append("target blender: scene_manifest schema mismatch")
            if manifest.get("staging", {}).get("recipe_id") is None:
                errors.append("target blender: scene_manifest missing staging recipe")
        except Exception as exc:  # noqa: BLE001
            errors.append(f"target blender: scene_manifest invalid: {exc}")
        ok, msg = _decode_png(tdir / "preview.png")
        if not ok:
            errors.append("target blender: " + msg)
    elif tid == "threejs":
        glb = tdir / "model.glb"
        if not glb.is_file() or glb.read_bytes()[:4] != b"glTF":
            errors.append("target threejs: model.glb invalid")
        module = tdir / "asset.module.js"
        if not module.is_file() or "export const asset" not in module.read_text(errors="replace"):
            errors.append("target threejs: asset.module.js missing metadata export")
        else:
            node = shutil.which("node") or (NODE if Path(NODE).exists() else None)
            if node:
                proc = subprocess.run([node, "--check", str(module)], capture_output=True, text=True)
                if proc.returncode != 0:
                    errors.append(f"target threejs: module syntax error: {proc.stderr.strip()[:300]}")
        html = tdir / "preview.html"
        html_text = html.read_text(errors="replace") if html.is_file() else ""
        if not html.is_file() or "GLTFLoader" not in html_text or "asset.module.js" not in html_text:
            errors.append("target threejs: preview.html missing model loader")
    elif tid == "cpp":
        header = tdir / "mesh_asset.hpp"
        if not header.is_file() or "kPositions" not in header.read_text(errors="replace"):
            errors.append("target cpp: mesh_asset.hpp missing arrays")
        ok, msg = transfers.compile_cpp_check(tdir)
        if not ok:
            errors.append(f"target cpp: {msg}")
    elif tid == "minecraft":
        errors.extend("target minecraft: " + e for e in transfers.verify_minecraft(tdir))
    elif tid == "roblox":
        errors.extend("target roblox: " + e for e in transfers.verify_roblox(tdir))
    elif tid in ("gltf", "obj", "fbx", "stl"):
        errors.extend(f"target {tid}: {e}" for e in transfers.verify_interchange(tid, tdir))
    return errors


def cmd_verify(args) -> int:
    batch_dir, batch = load_batch_dir(args.batch_dir)
    entries = selected_assets_from_batch(batch_dir, batch, args.assets)
    report = {"schema": "vrooli.asset-3d.verification/v1", "generated_at": now_iso(), "batch": batch.get("id"), "assets": {}}
    all_ok = True
    for entry in entries:
        adir = asset_dir_of(batch_dir, entry)
        asset = load_json(adir / "asset.json")
        errors = []
        warnings = []
        checked = 0
        if asset.get("schema") != "vrooli.asset-3d/v1":
            errors.append("asset.json schema must be vrooli.asset-3d/v1")
        if not asset.get("route", {}).get("license"):
            errors.append("asset.json missing route license")
        if asset.get("license_policy") == "commercial" and asset.get("license", {}).get("commercial_use") != "yes":
            errors.append("commercial license policy cannot use a non-commercial route")
        for key, record in (asset.get("source", {}) or {}).items():
            if not isinstance(record, dict) or "path" not in record:
                continue
            p = adir / record["path"]
            checked += 1
            if not p.is_file():
                errors.append(f"source.{key} missing: {record['path']}")
            elif record.get("sha256") and sha256_file(p) != record["sha256"]:
                errors.append(f"source.{key} hash mismatch: {record['path']}")
        norm = asset.get("normalized", {}) or {}
        if norm.get("glb"):
            glb = adir / norm["glb"]
            checked += 1
            if not glb.is_file():
                errors.append(f"normalized GLB missing: {norm['glb']}")
            else:
                if sha256_file(glb) != norm.get("sha256"):
                    errors.append("normalized GLB hash mismatch")
                if glb.read_bytes()[:4] != b"glTF":
                    errors.append("normalized GLB has invalid magic")
            if norm.get("preview"):
                checked += 1
                ok, msg = _decode_png(adir / norm["preview"]["path"])
                if not ok:
                    errors.append(msg)
            for lod in norm.get("lods", []):
                checked += 1
                lp = adir / lod["path"]
                if not lp.is_file():
                    errors.append(f"LOD missing: {lod['path']}")
                elif sha256_file(lp) != lod.get("sha256"):
                    errors.append(f"LOD hash mismatch: {lod['path']}")
        else:
            errors.append("asset has no normalized GLB (run normalize)")
        requested = asset.get("targets_requested") or []
        targets = asset.get("targets", {}) or {}
        for tid in requested:
            if tid not in targets or targets[tid].get("status") != "complete":
                if not args.partial:
                    errors.append(f"requested target not complete: {tid}")
            else:
                errors.extend(_verify_target(adir, tid, targets[tid]))
                checked += len(targets[tid].get("files", []))
        ok = not errors
        all_ok = all_ok and ok
        report["assets"][asset["id"]] = {"ok": ok, "errors": errors, "warnings": warnings, "checked_files": checked}
        asset["verification"] = {"ok": ok, "checked_at": report["generated_at"], "errors": errors}
        write_json(adir / "asset.json", asset)
    report["ok"] = all_ok
    write_json(batch_dir / "verification.json", report)
    print(json.dumps(report, indent=2) if args.json else ("ok: all assets verified" if all_ok else json.dumps(report, indent=2)))
    return 0 if all_ok else 1


# ---------------------------------------------------------------------------
# run + doctor + passthrough
# ---------------------------------------------------------------------------


def cmd_run(args) -> int:
    class NS:
        pass
    if args.batch_dir:
        out = Path(args.batch_dir).expanduser().resolve()
        batch_file = out / "batch.json"
        if not batch_file.is_file():
            raise SystemExit(f"no batch.json in {out}")
        if args.batch:
            out = Path(args.out or args.batch_dir).expanduser().resolve()
    else:
        if not args.batch or not args.out:
            raise SystemExit("run requires --batch <id|path> and --out <dir> (or --batch-dir <planned dir>)")
        out = Path(args.out).expanduser().resolve()
    stage_ns = NS()
    if not args.batch_dir or args.replan:
        stage_ns.batch = args.batch
        stage_ns.out = str(out)
        stage_ns.assets = args.assets
        stage_ns.limit = args.limit
        stage_ns.seed = args.seed
        stage_ns.license_policy = args.license_policy
        stage_ns.route = args.route
        stage_ns.style = args.style
        stage_ns.targets = args.targets
        stage_ns.skip_images = args.skip_images
        stage_ns.json = False
        cmd_plan(stage_ns)
    batch_dir, batch = load_batch_dir(out)
    assets_names = args.assets
    if not args.skip_images:
        ns = NS()
        ns.batch_dir = str(out)
        ns.assets = assets_names
        ns.width = args.width
        ns.height = args.height
        ns.image_model = args.image_model
        ns.steps = args.steps
        ns.dry_run = args.dry_run
        ns.timeout = args.image_timeout
        ns.force = args.force
        ns.json = False
        cmd_generate_images(ns)
    ns = NS()
    ns.batch_dir = str(out)
    ns.assets = assets_names
    ns.route = args.route if not args.batch_dir else None
    ns.force = args.force
    ns.max_new_tokens = args.max_new_tokens
    ns.temperature = args.temperature
    ns.dust_timeout = args.dust_timeout
    ns.dust_model = args.dust_model
    ns.triposr_model = args.triposr_model
    ns.triposr_source = args.triposr_source
    ns.triposr_device = args.triposr_device
    ns.mesh_resolution = args.mesh_resolution
    ns.json = False
    cmd_generate_3d(ns)
    ns = NS()
    ns.batch_dir = str(out)
    ns.assets = assets_names
    ns.recipe = args.recipe
    ns.force = args.force
    ns.timeout = args.blender_timeout
    ns.json = False
    cmd_normalize(ns)
    ns = NS()
    ns.batch_dir = str(out)
    ns.assets = assets_names
    ns.to = args.to
    ns.recipe = args.recipe
    ns.voxel_resolution = args.voxel_resolution
    ns.max_cpp_vertices = args.max_cpp_vertices
    ns.timeout = args.blender_timeout
    ns.json = False
    cmd_transfer(ns)
    ns = NS()
    ns.batch_dir = str(out)
    ns.assets = assets_names
    ns.partial = False
    ns.json = False
    return cmd_verify(ns)


def cmd_doctor(args) -> int:
    checks = []

    def add(name, ok, detail, required=False):
        checks.append({"name": name, "ok": bool(ok), "detail": detail, "required": required})

    try:
        out = run_registry(["validate"], json_output=False)
        add("registry", True, out.strip(), True)
    except Exception as exc:  # noqa: BLE001
        add("registry", False, str(exc), True)
    add("blender", Path(BLENDER).is_file() or bool(shutil.which(str(BLENDER))), str(BLENDER), True)
    add("sand3d_runtime", Path(SAND3D_PYTHON).is_file(), str(SAND3D_PYTHON), False)
    add("dust_runtime", Path(DUST_PYTHON).is_file(), str(DUST_PYTHON), False)
    add("dust_model", (DUST_MODEL / "config.json").is_file() and (DUST_MODEL / "model.safetensors").is_file(), str(DUST_MODEL), False)
    add("image_tools", bool(shutil.which(IMAGE_TOOLS) or Path(IMAGE_TOOLS).is_file()), IMAGE_TOOLS, False)
    add("cpp_compiler", bool(shutil.which("g++") or shutil.which("clang++")), shutil.which("g++") or shutil.which("clang++") or "missing", False)
    add("node", bool(shutil.which(NODE) or Path(NODE).exists()), NODE, True)
    try:
        staging = load_staging()
        add("staging_recipes", len(staging.get("recipes", [])) > 0, f"{len(staging.get('recipes', []))} recipes from {STAGING_FILE.relative_to(ROOT)}", True)
    except Exception as exc:  # noqa: BLE001
        add("staging_recipes", False, str(exc), True)
    ok = all(c["ok"] for c in checks if c["required"])
    print(json.dumps({"ok": ok, "checks": checks}, indent=2) if args.json else "\n".join(("PASS" if c["ok"] else "FAIL") + f" {c['name']}: {c['detail']}" for c in checks))
    return 0 if ok else 1


def cmd_registry_passthrough(args) -> int:
    mapping = {"targets": "list-targets", "routes": "list-routes", "styles": "list-styles", "batches": "list-batches"}
    cmd = mapping.get(args.registry_cmd, args.registry_cmd)
    extra = list(args.rest)
    proc = subprocess.run([NODE, str(REGISTRY_CLI), cmd, *extra], text=True)
    return proc.returncode


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("plan", help="create a batch workspace and seeded brief/style/route records")
    p.add_argument("--batch", required=True, help="preset batch id or batch JSON path")
    p.add_argument("--out", required=True)
    p.add_argument("--seed", type=int, default=7)
    p.add_argument("--license-policy", choices=("local", "commercial"), default="local")
    p.add_argument("--route")
    p.add_argument("--style")
    p.add_argument("--targets", help="comma-separated target ids")
    p.add_argument("--assets", help="comma-separated asset ids")
    p.add_argument("--limit", type=int)
    p.add_argument("--skip-images", action="store_true")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_plan)

    p = sub.add_parser("generate-images", help="generate source object images via image-tools")
    p.add_argument("--batch-dir", required=True)
    p.add_argument("--assets")
    p.add_argument("--width", type=int, default=1024)
    p.add_argument("--height", type=int, default=1024)
    p.add_argument("--image-model")
    p.add_argument("--steps", type=int)
    p.add_argument("--timeout", type=float, default=900)
    p.add_argument("--force", action="store_true")
    p.add_argument("--dry-run", action="store_true")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_generate_images)

    p = sub.add_parser("generate-3d", help="run Dust/TripoSR/procedural/existing to produce source/raw.glb")
    p.add_argument("--batch-dir", required=True)
    p.add_argument("--assets")
    p.add_argument("--route")
    p.add_argument("--force", action="store_true")
    p.add_argument("--max-new-tokens", type=int, default=2048)
    p.add_argument("--temperature", type=float, default=0.0)
    p.add_argument("--dust-timeout", type=float, default=1800)
    p.add_argument("--dust-model")
    p.add_argument("--triposr-model")
    p.add_argument("--triposr-source")
    p.add_argument("--triposr-device", choices=("cuda", "cpu"), default="cuda")
    p.add_argument("--mesh-resolution", type=int, choices=(128, 256), default=256)
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_generate_3d)

    p = sub.add_parser("normalize", help="normalize GLB, inspect mesh, build LODs and render a staged preview")
    p.add_argument("--batch-dir", required=True)
    p.add_argument("--assets")
    p.add_argument("--recipe")
    p.add_argument("--force", action="store_true")
    p.add_argument("--timeout", type=float, default=300)
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_normalize)

    p = sub.add_parser("transfer", help="export canonical GLB to blender/threejs/cpp/minecraft/roblox/interchange targets")
    p.add_argument("--batch-dir", required=True)
    p.add_argument("--assets")
    p.add_argument("--to", help="comma-separated target ids (default: targets requested at plan time)")
    p.add_argument("--recipe")
    p.add_argument("--voxel-resolution", type=int)
    p.add_argument("--max-cpp-vertices", type=int)
    p.add_argument("--timeout", type=float, default=300)
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_transfer)

    p = sub.add_parser("verify", help="verify hashes, files, compilation and target artifact structure")
    p.add_argument("--batch-dir", required=True)
    p.add_argument("--assets")
    p.add_argument("--partial", action="store_true", help="allow requested targets that are not complete yet")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_verify)

    p = sub.add_parser("run", help="plan -> images -> 3D -> normalize -> transfer -> verify")
    p.add_argument("--batch", help="preset batch id or batch JSON path")
    p.add_argument("--out")
    p.add_argument("--batch-dir", help="already-planned batch directory (or provide --batch again with --replan)")
    p.add_argument("--replan", action="store_true")
    p.add_argument("--seed", type=int, default=7)
    p.add_argument("--license-policy", choices=("local", "commercial"), default="local")
    p.add_argument("--route")
    p.add_argument("--style")
    p.add_argument("--targets")
    p.add_argument("--to")
    p.add_argument("--assets")
    p.add_argument("--limit", type=int)
    p.add_argument("--recipe")
    p.add_argument("--skip-images", action="store_true")
    p.add_argument("--force", action="store_true")
    p.add_argument("--dry-run", action="store_true")
    p.add_argument("--width", type=int, default=1024)
    p.add_argument("--height", type=int, default=1024)
    p.add_argument("--image-model")
    p.add_argument("--steps", type=int)
    p.add_argument("--image-timeout", type=float, default=900)
    p.add_argument("--max-new-tokens", type=int, default=2048)
    p.add_argument("--temperature", type=float, default=0.0)
    p.add_argument("--dust-timeout", type=float, default=1800)
    p.add_argument("--dust-model")
    p.add_argument("--triposr-model")
    p.add_argument("--triposr-source")
    p.add_argument("--triposr-device", choices=("cuda", "cpu"), default="cuda")
    p.add_argument("--mesh-resolution", type=int, choices=(128, 256), default=256)
    p.add_argument("--voxel-resolution", type=int)
    p.add_argument("--max-cpp-vertices", type=int)
    p.add_argument("--blender-timeout", type=float, default=300)
    p.set_defaults(func=cmd_run)

    p = sub.add_parser("doctor", help="check registry, Blender, runtimes, model and compiler availability")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_doctor)

    p = sub.add_parser("registry", help="passthrough to registry list/show commands")
    p.add_argument("registry_cmd")
    p.add_argument("rest", nargs=argparse.REMAINDER)
    p.set_defaults(func=cmd_registry_passthrough)

    return parser


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    try:
        return args.func(args)
    except KeyboardInterrupt:
        print("interrupted", file=sys.stderr)
        return 130


if __name__ == "__main__":
    raise SystemExit(main())
