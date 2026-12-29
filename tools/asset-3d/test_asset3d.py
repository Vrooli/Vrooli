import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
TOOL = ROOT / "tools" / "asset-3d" / "asset3d.py"
WORKER = ROOT / "tools" / "asset-3d" / "backends" / "blender_worker.py"
STAGING = ROOT / "templates" / "video" / "craft" / "3d" / "staging.json"
REGISTRY = ROOT / "packages" / "asset-3d" / "bin" / "registry.mjs"


def run_cli(*args, check=True, timeout=300):
    proc = subprocess.run(
        [sys.executable, str(TOOL), *map(str, args)],
        capture_output=True,
        text=True,
        timeout=timeout,
        cwd=ROOT,
    )
    if check and proc.returncode != 0:
        raise AssertionError(f"asset3d {' '.join(map(str, args))} failed ({proc.returncode}):\n{proc.stderr}\n{proc.stdout}")
    return proc


def blender_env():
    env = dict(os.environ)
    env.pop("PYTHONPATH", None)
    env["PYTHONNOUSERSITE"] = "1"
    if Path("/usr/lib/python3/dist-packages/numpy").exists():
        env.setdefault("PYTHONHOME", "/usr")
    return env


@pytest.fixture(scope="module")
def blender_bin():
    binary = os.environ.get("ASSET3D_BLENDER") or shutil.which("blender")
    if not binary or not Path("/usr/share/blender").exists() and not shutil.which("blender"):
        pytest.skip("Blender is not available")
    return binary


@pytest.fixture(scope="module")
def fixture_glb(tmp_path_factory, blender_bin):
    tmp = tmp_path_factory.mktemp("asset3d-fixture")
    out = tmp / "fixture.glb"
    spec = tmp / "spec.json"
    spec.write_text(json.dumps({
        "mode": "make_fixture",
        "out": str(out),
        "name": "TestCube",
        "size": 0.3,
        "result_out": str(tmp / "result.json"),
    }))
    proc = subprocess.run(
        [blender_bin, "--background", "--python", str(WORKER), "--", str(spec)],
        capture_output=True,
        text=True,
        timeout=180,
        env=blender_env(),
    )
    assert proc.returncode == 0, proc.stderr[-1500:]
    assert out.is_file() and out.read_bytes()[:4] == b"glTF"
    return out


def test_staging_recipes_validate_and_route_by_suit():
    doc = json.loads(STAGING.read_text())
    assert doc["schema"] == "vrooli.video.3d-staging/v1"
    ids = {r["id"] for r in doc["recipes"]}
    assert {"product-studio", "bright-explainer", "dark-hero", "game-iso"} <= ids
    for recipe in doc["recipes"]:
        for key in ("camera", "world", "ground", "lights", "render"):
            assert key in recipe
        assert recipe["camera"]["focal_length_mm"] > 0
        assert recipe["lights"]
        for light in recipe["lights"]:
            assert light["type"] in ("AREA", "SUN")
            assert light["direction"]


def test_plan_is_seeded_and_license_policy_filters_routes(tmp_path):
    local = tmp_path / "local"
    run_cli("plan", "--batch", "product-hero", "--out", local, "--assets", "travel-bottle", "--seed", "17", "--json")
    asset = json.loads((local / "travel-bottle" / "asset.json").read_text())
    brief = json.loads((local / "travel-bottle" / "brief.json").read_text())
    assert asset["route"]["id"] == "dust-image-to-code"
    assert asset["license"]["commercial_use"] == "restricted"
    assert asset["style_card"]["seed"] == 17
    assert asset["style_card"]["prompt"]
    assert asset["style_card"]["negative_prompt"]
    assert asset["targets_requested"] == ["blender", "threejs", "cpp", "obj"]
    assert brief["style_card"]["style_key"] == asset["style_card"]["style_key"]
    assert brief["schema"] == "vrooli.asset-3d.brief/v1"

    local2 = tmp_path / "local2"
    run_cli("plan", "--batch", "product-hero", "--out", local2, "--assets", "travel-bottle", "--seed", "17")
    asset2 = json.loads((local2 / "travel-bottle" / "asset.json").read_text())
    assert asset2["style_card"] == asset["style_card"]

    commercial = tmp_path / "commercial"
    run_cli("plan", "--batch", "product-hero", "--out", commercial, "--assets", "travel-bottle", "--seed", "17", "--license-policy", "commercial")
    asset_c = json.loads((commercial / "travel-bottle" / "asset.json").read_text())
    assert asset_c["route"]["id"] == "triposr-image-to-mesh"
    assert asset_c["license"]["commercial_use"] == "yes"

    refused = run_cli("plan", "--batch", "product-hero", "--out", tmp_path / "bad", "--assets", "travel-bottle", "--route", "dust-image-to-code", "--license-policy", "commercial", check=False)
    assert refused.returncode != 0
    assert "not allowed under --license-policy commercial" in refused.stderr


def test_end_to_end_fixture_transfer_and_verify(tmp_path, fixture_glb, blender_bin):
    batch = tmp_path / "batch.json"
    batch.write_text(json.dumps({
        "id": "fixture-transfer",
        "title": "Fixture transfer",
        "description": "Cross-technology transfer test.",
        "default_style": "toy-painted-prop",
        "assets": [{
            "id": "fixture-cube",
            "title": "Fixture Cube",
            "kind": "prop",
            "suit": "toy",
            "style": "toy-painted-prop",
            "brief": "A small test object with a rounded cube body and a blue cylindrical cap for pipeline verification.",
            "largest_dimension_mm": 200,
            "source_mesh": str(fixture_glb),
        }],
    }))
    out = tmp_path / "out"
    run_cli("plan", "--batch", batch, "--out", out, "--seed", "3", "--targets", "blender,threejs,cpp,minecraft,roblox,obj", "--json")
    run_cli("generate-3d", "--batch-dir", out, "--json")
    run_cli("normalize", "--batch-dir", out, "--recipe", "product-studio", "--json", timeout=300)
    run_cli("transfer", "--batch-dir", out, "--to", "blender,threejs,cpp,minecraft,roblox,obj", "--recipe", "product-studio", "--voxel-resolution", "16", "--json", timeout=300)
    verified = run_cli("verify", "--batch-dir", out, "--json", timeout=300)
    report = json.loads(verified.stdout)
    assert report["ok"] is True, report

    adir = out / "fixture-cube"
    asset = json.loads((adir / "asset.json").read_text())
    assert asset["schema"] == "vrooli.asset-3d/v1"
    assert asset["normalized"]["glb"] == "mesh/model.glb"
    assert asset["normalized"]["preview"]["path"] == "mesh/preview.png"
    assert asset["normalized"]["inspection"]["triangles"] > 100
    assert asset["normalized"]["lods"], "LODs should be exported"
    assert (adir / "mesh" / "preview.png").is_file()
    assert (adir / "mesh" / "preview.png").stat().st_size > 1000
    assert asset["targets"]["blender"]["status"] == "complete"
    blend_bytes = (adir / "targets" / "blender" / "scene.blend").read_bytes()
    assert blend_bytes[:7] == b"BLENDER" or blend_bytes[:4] == b"\x28\xb5\x2f\xfd"
    manifest = json.loads((adir / "targets" / "blender" / "scene_manifest.json").read_text())
    assert manifest["staging"]["recipe_id"] == "product-studio"

    module = (adir / "targets" / "threejs" / "asset.module.js").read_text()
    assert "export const asset" in module and "prepareGltf" in module
    assert "GLTFLoader" in (adir / "targets" / "threejs" / "preview.html").read_text()
    assert (adir / "targets" / "threejs" / "model.glb").read_bytes()[:4] == b"glTF"

    header = (adir / "targets" / "cpp" / "mesh_asset.hpp").read_text()
    assert "vrooli_asset_fixture_cube" in header and "kPositions" in header and "kIndices" in header
    compile_receipt = json.loads((adir / "targets" / "cpp" / "compile_receipt.json").read_text())
    if shutil.which("g++") or shutil.which("clang++"):
        assert compile_receipt["status"] == "passed", compile_receipt
        assert '"triangles"' in compile_receipt["stdout"]

    mc = json.loads((adir / "targets" / "minecraft" / "blocks.json").read_text())
    assert mc["schema"] == "vrooli.asset-3d.minecraft/v1"
    assert mc["voxel_count"] > 10
    assert min(v["y"] for v in mc["voxels"]) >= 0
    function_text = (adir / "targets" / "minecraft" / "data" / mc["namespace"] / "functions" / "place.mcfunction").read_text()
    assert "setblock ~" in function_text
    assert "minecraft:" in function_text
    assert json.loads((adir / "targets" / "minecraft" / "pack.mcmeta").read_text())["pack"]["pack_format"] == 15

    rbx = (adir / "targets" / "roblox" / "voxel_model.rbxmx").read_text()
    assert rbx.startswith("<roblox") and 'class="Part"' in rbx and 'class="Model"' in rbx
    assert "function Asset.build" in (adir / "targets" / "roblox" / "import.luau").read_text()
    roblox_obj = (adir / "targets" / "roblox" / "model.obj").read_text()
    assert any(line.startswith("v ") for line in roblox_obj.splitlines())
    assert any(line.startswith("f ") for line in roblox_obj.splitlines())
    assert (adir / "targets" / "roblox" / "model.glb").read_bytes()[:4] == b"glTF"

    obj_text = (adir / "targets" / "obj" / "model.obj").read_text()
    assert "v " in obj_text and "f " in obj_text

    # Tampering is detected by verify.
    target = adir / "targets" / "threejs" / "asset.module.js"
    target.write_text(target.read_text() + "\n// tampered\n")
    broken = run_cli("verify", "--batch-dir", out, "--json", check=False)
    assert broken.returncode == 1
    broken_report = json.loads(broken.stdout)
    assert broken_report["ok"] is False
    assert any("hash mismatch" in e for e in broken_report["assets"]["fixture-cube"]["errors"])


def test_normalize_requires_raw_mesh(tmp_path):
    out = tmp_path / "x"
    run_cli("plan", "--batch", "product-hero", "--out", out, "--assets", "travel-bottle", "--skip-images")
    failed = run_cli("normalize", "--batch-dir", out, check=False)
    assert failed.returncode != 0
    assert "no raw mesh" in failed.stderr


def test_doctor_reports_runtimes(tmp_path):
    proc = run_cli("doctor", "--json")
    data = json.loads(proc.stdout)
    assert data["ok"] is True
    names = {c["name"] for c in data["checks"]}
    assert {"registry", "blender", "node", "staging_recipes"} <= names
