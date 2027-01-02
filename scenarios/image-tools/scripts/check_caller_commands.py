"""Real command consumers, driven only by the isolated TestOutsideCallers fixture."""

from __future__ import annotations

import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from urllib.parse import urlparse

ROOT = Path(__file__).resolve().parents[3]


def run(*argv: str | Path) -> str:
    result = subprocess.run(argv, capture_output=True, text=True, timeout=30)
    if result.returncode:
        raise RuntimeError(f"{argv[:3]}: {result.stderr} {result.stdout[:800]}")
    return result.stdout


def explain(command: list[str], operation: str) -> None:
    """Resolve the caller's actual flags. Never submit an inference job."""
    assert Path(command[0]).name == "image-tools" and command[1:3] == ["ai", operation]
    assert "--wait" in command and "--out" in command
    response = run(*command, "--explain", *([] if "--json" in command else ["--json"]))
    resolution = json.loads(response)
    assert resolution.get("model_id") and resolution.get("support"), resolution
    print(operation, resolution["model_id"], resolution["support"])


def main() -> None:
    scratch = Path(os.environ["VROOLI_HOME"])
    assert scratch == Path.cwd() and shutil.which("image-tools") == str(scratch / "image-tools")
    api = os.environ["IMAGE_TOOLS_CONTRACT_API"]
    assert urlparse(api).hostname == "127.0.0.1" and api == os.environ["IMAGE_TOOLS_API_URL"]
    sample = Path(os.environ["IMAGE_TOOLS_CONTRACT_FILE"])
    assert sample.parent == scratch

    sys.path.insert(0, str(ROOT / "scenarios/research-desk/skills/research-coordination/scripts/model_collectors"))
    sys.path.insert(0, str(ROOT / "scenarios/book-studio/api/src"))
    import media_jobs
    from book_studio.engine.checks.cover import read_lettering

    jobs = media_jobs.image_jobs()
    assert jobs
    job = jobs[os.environ["IMAGE_TOOLS_CONTRACT_JOB"]]
    assert job.get("operation") == "convert" and job.get("state") == "JOB_STATE_SUCCEEDED", job
    assert job["started_at"] and job["finished_at"] and job["result_ref"] == os.environ["IMAGE_TOOLS_CONTRACT_REF"]
    print("research-desk read a completed conversion")

    ocr_api = os.environ["IMAGE_TOOLS_CONTRACT_ANALYSIS"]
    assert urlparse(ocr_api).hostname == "127.0.0.1"
    os.environ["IMAGE_TOOLS_API_URL"] = os.environ["API_BASE_URL"] = ocr_api
    try:
        ocr = read_lettering(sample)
    except subprocess.CalledProcessError as exc:
        raise RuntimeError(exc.stderr) from exc
    finally:
        os.environ["IMAGE_TOOLS_API_URL"] = os.environ["API_BASE_URL"] = api
    assert any(
        "SAMPLE" in b["text"].upper() and b["confidence"] > 0 and b["box"]["height"] > 0
        for b in ocr["blocks"]
    ), ocr
    print("book-studio read the cover lettering and box")

    package = ROOT / "packages/asset-generation"
    presets = {}
    for role in ("cover", "illustration"):
        for style in json.loads((package / "styles" / f"{role}.json").read_text())["styles"]:
            if name := style.get("image_tool_preset"):
                presets.setdefault(name, (role, style["id"]))
    assert {"book_art_cover", "book_art_illustration", "book_art_line_art", "book_art_comic_ink"} <= presets.keys()
    for preset, (role, style) in presets.items():
        plan = json.loads(run(
            "node", package / "bin/generation.mjs", "compose",
            "--role", role, "--style", style, "--title", "Field Notes",
            "--subject", "a quiet woodland", "--route", "image-tools-ai", "--keep-defaults", "--json",
        ))
        explain(plan["variants"][0]["image_tools"]["command"], preset.replace("_", "-"))

    asset3d = ROOT / "tools/asset-3d/asset3d.py"
    batch = scratch / "batch"
    run(sys.executable, asset3d, "plan", "--batch", "video-props", "--out", batch, "--seed", "11",
        "--license-policy", "local", "--assets", "ceramic-teapot", "--targets", "obj")
    tasks = json.loads(run(sys.executable, asset3d, "generate-images", "--batch-dir", batch, "--dry-run", "--json"))
    explain(tasks[0]["command"], "generate")
    sys.path.insert(0, str(ROOT / "tools/asset-3d"))
    from asset3d import image_to_object_command

    command = image_to_object_command(sample, scratch / "object.zip", 256)
    registry = json.loads((ROOT / "scenarios/image-tools/api/internal/models/registry.seed.json").read_text())
    providers = [m for m in registry["models"] if "image_to_object" in m["operations"]]
    assert providers
    if any(m["enabled"] for m in providers):
        explain(command, "image-to-object")
    else:
        result = subprocess.run([*command, "--explain"], capture_output=True, text=True, timeout=30)
        assert result.returncode and 'no enabled model for operation: "image_to_object"' in result.stderr, result
        print("asset-3d image-to-object reports its disabled provider")
    operator = ["image-tools", "ai", "generate", "--prompt", "A blue square", "--wait", "--out", "square.png"]
    explain(operator, "generate")
    help_text = run(*operator, "--model", "openrouter-image", "--byok", "--help")
    assert "--byok" in help_text and "--model" in help_text
    assert set(media_jobs.image_jobs()) == set(jobs), "model resolution created a job"


if __name__ == "__main__":
    main()
