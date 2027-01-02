import json
import shutil
import subprocess
import sys
from pathlib import Path
from types import SimpleNamespace

from PIL import Image, ImageDraw

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
import poster_library.__main__ as poster
import poster_library.model as pm
import poster_library.render as poster_render


PHRASES = {
    1: "Remarkable",
    2: "Make It",
    3: "Make It Remarkable",
    4: "Make It Remarkable Today",
    5: "Make It Remarkable Today Now",
}


def fixture_image(path: Path) -> Path:
    image = Image.new("RGB", (1200, 1500), (58, 84, 151))
    draw = ImageDraw.Draw(image)
    draw.rectangle((130, 220, 1070, 1320), fill=(239, 212, 152))
    draw.ellipse((360, 430, 840, 910), fill=(24, 28, 54))
    image.save(path)
    return path


def busy_image(path: Path) -> Path:
    image = Image.new("RGB", (800, 1000), "white")
    draw = ImageDraw.Draw(image)
    for y in range(0, 1000, 100):
        for x in range(0, 800, 100):
            if ((x // 100) + (y // 100)) % 2 == 0:
                draw.rectangle((x, y, x + 99, y + 99), fill="black")
    image.save(path)
    return path


def test_validation_passes():
    assert poster.validate() == []


def test_every_archetype_spec_passes_poster_floors(tmp_path):
    registry = pm.load_registry()
    image = fixture_image(tmp_path / "fixture.png")
    for archetype in registry["archetypes"]:
        args = SimpleNamespace(
            seed=5, palette=None, typeface=None, surface="poster.feed",
            archetype=archetype["id"], no_art=False,
        )
        card = pm.pick_card(registry, args)
        words = archetype["headline_words"]
        headline = PHRASES[min(words[1], 5)]
        img = str(image) if archetype["art_requirement"] == "required" else None
        spec = pm.spec_for(card, headline, "One supporting fact.", "VROOLI", img)
        spec_file = tmp_path / f"{archetype['id']}.json"
        spec_file.write_text(json.dumps(spec))
        result = subprocess.run(
            ["node", str(pm.FLOORS_CLI), "evaluate", "--input", str(spec_file), "--domain", "poster", "--json"],
            cwd=pm.ROOT, capture_output=True, text=True,
        )
        assert result.returncode == 0, (archetype["id"], result.stdout, result.stderr)
        report = json.loads(result.stdout)
        assert report["summary"]["fail"] == 0, (archetype["id"], report["summary"])
        assert report["summary"]["total"] == 9


def test_required_art_needs_real_image_and_no_art_pick_avoids_it(tmp_path):
    registry = pm.load_registry()
    args = SimpleNamespace(
        seed=1, palette=None, typeface=None, surface="poster.feed",
        archetype="pictorial-analogy", no_art=False,
    )
    card = pm.pick_card(registry, args)
    try:
        pm.plan_poster(card, "Make It Remarkable", "One fact", "VROOLI")
    except pm.PosterError as exc:
        assert "requires real artwork" in str(exc)
        assert "--image" in str(exc)
    else:
        raise AssertionError("required-art archetype accepted no image")
    for seed in range(1, 20):
        pick_args = SimpleNamespace(
            seed=seed, palette=None, typeface=None, surface="poster.feed",
            archetype=None, no_art=True,
        )
        picked = pm.pick_card(registry, pick_args)
        assert picked["archetype"]["art_requirement"] != "required"


def test_busy_image_gets_contrast_backing(tmp_path):
    registry = pm.load_registry()
    image = busy_image(tmp_path / "busy.png")
    args = SimpleNamespace(
        seed=3, palette=None, typeface=None, surface="poster.feed",
        archetype="consequence", no_art=False,
    )
    card = pm.pick_card(registry, args)
    plan = pm.plan_poster(card, "Make It Remarkable", "One supporting fact.", "VROOLI", str(image))
    assert any(el.get("backing") for el in plan["elements"].values())
    spec = pm.plan_to_spec(plan)
    for sample in spec["poster"]["contrast_samples"]:
        required = 3.0 if sample["role"] == "headline" else 4.5
        assert sample["ratio"] >= required - 0.01, sample


def test_compose_renders_png_html_and_reports(tmp_path):
    outputs = []
    for archetype, image_arg in (("typographic-poster", None), ("product-as-hero", None)):
        out = tmp_path / archetype
        if image_arg is None and archetype == "product-as-hero":
            image_arg = fixture_image(tmp_path / "art.png")
        cmd = [
            sys.executable, "-m", "poster_library", "compose",
            "--headline", "Make It Remarkable", "--endline", "One supporting fact.",
            "--brand", "VROOLI", "--archetype", archetype, "--seed", "7", "--out", str(out),
            "--store", str(tmp_path / "store"),
        ]
        if image_arg:
            cmd += ["--image", str(image_arg)]
        result = subprocess.run(cmd, cwd=pm.ROOT, capture_output=True, text=True, env={**__import__("os").environ, "PYTHONPATH": str(HERE.parent)})
        assert result.returncode == 0, (archetype, result.stderr)
        assert (out / "poster.html").is_file()
        assert (out / "poster-card.json").is_file()
        assert (out / "poster-spec.json").is_file()
        assert (out / "poster-floor-report.json").is_file()
        report = json.loads((out / "poster-floor-report.json").read_text())
        assert report["summary"]["fail"] == 0
        if shutil.which("google-chrome") or shutil.which("chromium") or shutil.which("chromium-browser"):
            assert (out / "poster.png").is_file()
            data = (out / "poster.png").read_bytes()[:24]
            assert data[:8] == b"\x89PNG\r\n\x1a\n"
            width = int.from_bytes(data[16:20], "big")
            height = int.from_bytes(data[20:24], "big")
            assert (width, height) == (1080, 1350)
            outputs.append(out)
    assert len(outputs) == 2


def test_templates_and_layout_validation_cover_slots():
    layouts = pm.load_layouts()
    assert len(layouts["templates"]) == 10
    assert len(layouts["surfaces"]) >= 4
    for template in layouts["templates"].values():
        assert {"headline", "endline", "brand"} <= set(template["slots"])
