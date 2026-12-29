import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import video_registry as vr


def test_registry_validates_and_covers_categories():
    assert vr.validate() == []
    formats = vr.load_formats()
    assert len(formats) >= 17
    ids = {f["id"] for f in formats}
    for expected in [
        "ui-launch-film", "ugc-native-ad", "winning-ad-remix", "motion-explainer",
        "3d-explainer", "cinematic-ai-film", "in-this-town-roblox", "minecraft-story",
        "faceless-promo", "podcast-clip", "self-install-reel",
    ]:
        assert expected in ids


def test_format_records_use_real_design_aesthetics():
    aes = vr.design_ids()
    for f in vr.load_formats():
        for a in f["design_aesthetics"]:
            assert a in aes, (f["id"], a)


def test_film_style_catalogue_and_generated_skills():
    assert vr.validate_styles() == []
    styles = vr.load_styles()
    assert len(styles) >= 12
    ids = {s["id"] for s in styles}
    for expected in ["paper-lightbox", "blueprint-teardown", "swiss-motion", "crt-ascii", "risograph-zine"]:
        assert expected in ids
    for style in styles:
        assert len(style["invariants"]) >= 4
        assert len(style["native_moves"]) >= 2
        assert style["code_technique"]
        md, sidecar = vr.render_style_skill(style)
        assert "{{" not in md
        assert f"templates/video/styles/catalog.json" in md
        assert "launchpads, not ceilings" in md
        d = vr.SKILLS_DIR / f"video-style-{style['id']}"
        assert (d / "SKILL.md").read_text(encoding="utf-8") == md
        assert json.loads((d / "skill.json").read_text(encoding="utf-8")) == sidecar
    assert vr.validate_guidance() == []
    choice = vr.get_format("code-drawn-film")
    card = vr.build_style_card(choice, 7, "code-drawn-film", "paper-lightbox")
    assert card["code_style"]["id"] == "paper-lightbox"
    assert "video-style-paper-lightbox" in card["skills"]
    assert card["style_key"].endswith("|paper-lightbox")
    other = vr.build_style_card(choice, 7, "code-drawn-film", "swiss-motion")
    assert other["code_style"]["id"] == "swiss-motion"
    assert other["style_key"] != card["style_key"]


def test_render_format_skill_contains_contract_and_no_placeholders():
    f = vr.get_format("ui-launch-film")
    md, sidecar = vr.render_format_skill(f)
    assert "video-format-ui-launch-film" in md
    assert "Quality gates" in md
    assert "{{" not in md
    assert sidecar["id"] == "video-format-ui-launch-film"
    assert sidecar["name"] == sidecar["id"]
    assert sidecar["entry"] == "SKILL.md"


def test_generated_skills_are_in_sync():
    for f in vr.load_formats():
        if not f.get("generate_skill"):
            continue
        sid = f"video-format-{f['id']}"
        d = vr.SKILLS_DIR / sid
        assert (d / "SKILL.md").is_file(), sid
        assert (d / "skill.json").is_file(), sid
        md, sidecar = vr.render_format_skill(f)
        assert (d / "SKILL.md").read_text() == md
        assert json.loads((d / "skill.json").read_text()) == sidecar


def test_category_skills_exist_and_point_to_registry():
    categories = json.loads(vr.CATEGORIES_FILE.read_text())
    for c in categories["skills"]:
        d = vr.SKILLS_DIR / c["id"]
        assert (d / "SKILL.md").is_file()
        text = (d / "SKILL.md").read_text()
        assert "templates/video/formats/" in text
        assert json.loads((d / "skill.json").read_text())["id"] == c["id"]


def test_style_dimensions_validate_and_pick_carries_orthogonal_axes():
    dims = vr.load_style_dimensions()
    assert dims["schema"] == "vrooli.video.style-dimensions/v1"
    for kind in ["story_devices", "palette_systems", "type_treatments", "motion_languages", "sound_palettes"]:
        assert len(dims[kind]) >= 8
    choice = vr.get_format("ui-launch-film")
    card = vr.build_style_card(choice, 7, "ui-launch-film")
    for field in ["story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette"]:
        assert card[field]["id"]
    assert card["style_key"].count("|") == 8
    assert len(card["design_aesthetics"]) >= 2
    again = vr.build_style_card(choice, 7, "ui-launch-film")
    assert card == again
    other = vr.build_style_card(choice, 19, "ui-launch-film")
    assert card["style_key"] != other["style_key"]


def test_adapters_cover_diverse_technologies_and_validate():
    adapters = vr.load_adapters()
    assert len(adapters) >= 14
    ids = {a["id"] for a in adapters}
    for expected in [
        "remotion", "hyperframes", "blender", "ffmpeg", "minecraft-production",
        "roblox-production", "browser-automation-studio", "audio-tools",
        "prose-studio", "asset-studio", "video-studio",
    ]:
        assert expected in ids
    kinds = {a["kind"] for a in adapters}
    assert {"compositor", "renderer", "capture", "game-production", "script", "audio", "asset", "library"} <= kinds
    assert vr.validate_adapters() == []


def test_complete_ad_format_library_and_marketing_seam_validate():
    formats = vr.load_ad_formats()
    assert len(formats) == 113
    assert len({f["id"] for f in formats}) == 113
    by_id = {f["id"]: f for f in formats}
    assert by_id["demo"]["hit_rate_pct"] == 8.1
    assert by_id["demo"]["funnel"] == "mid-bottom"
    assert by_id["before-and-after"]["policy_note"]
    assert by_id["us-vs-them"]["policy_note"]
    assert by_id["screen-recording"]["sample"]["median_length_s"] == 30.0
    assert "interface-mockup" in {f["family"] for f in formats}
    post_types = json.loads(vr.POST_TYPES_FILE.read_text())["post_types"]
    assert len(post_types) >= 6
    format_ids = {f["id"] for f in vr.load_formats()}
    assert {p["format"] for p in post_types} <= format_ids


def test_poster_archetypes_validate_and_pick_is_seeded():
    import os
    from types import SimpleNamespace

    gs_root = str(vr.ROOT / "scenarios" / "graphics-studio")
    if gs_root not in sys.path:
        sys.path.insert(0, gs_root)
    import poster_library.model as poster_model

    assert poster_model.validate() == []
    registry = poster_model.load_registry()
    assert len(registry["archetypes"]) == 16
    args = SimpleNamespace(seed=7, archetype=None, palette=None, typeface=None, surface="poster.feed", no_art=False)
    first = poster_model.pick_card(registry, args)
    second = poster_model.pick_card(registry, args)
    assert first == second
    assert first["archetype"]["id"]
    assert first["palette"]["id"]
    assert first["typeface"]["id"]
    args.seed = 11
    other = poster_model.pick_card(registry, args)
    assert other["archetype"]["id"] or other["palette"]["id"] != first["palette"]["id"]


def test_new_adapter_scaffolds_valid_record(tmp_path, monkeypatch):
    from types import SimpleNamespace
    monkeypatch.setattr(vr, "ADAPTERS_DIR", tmp_path)
    args = SimpleNamespace(id="triangle-renderer", name="Triangle Renderer", kind="compositor",
                           owner_type="local", owner="vrooli", description="Deterministic test renderer")
    assert vr.new_adapter(args) == 0
    record = json.loads((tmp_path / "triangle-renderer.json").read_text())
    assert record["schema"] == "vrooli.video.adapter/v1"
    assert record["id"] == "triangle-renderer" and record["kind"] == "compositor"
    assert record["status"] == "planned" and record["render_receipts"] is True


def test_ad_formats_registry_matches_durable_research_source():
    import re
    import ad_formats_import as afi

    assert afi.verify() == 0
    text = afi.SOURCE.read_text()
    section = text.split("The 113 formats", 1)[1]
    source_ids = set(re.findall(r"^- \*\*([^*]+)\*\* — ", section, re.M))
    assert len(source_ids) == 113
    registry_ids = {f["id"] for f in vr.load_ad_formats()}
    assert registry_ids == source_ids


def test_reference_channels_and_kits_validate_and_cross_link():
    assert vr.validate() == []
    channels = vr.load_channels()
    kits = vr.load_kits()
    assert len(channels) >= 10
    assert len(kits) >= 6
    format_ids = {f["id"] for f in vr.load_formats()}
    style_ids = {s["id"] for s in vr.load_styles()}
    adapter_ids = {a["id"] for a in vr.load_adapters()}
    capability_ids = {
        json.loads(p.read_text())["id"]
        for p in vr.CAPABILITIES_DIR.glob("*.json")
    }
    for channel in channels:
        assert channel["kind"] in vr.CHANNEL_KINDS
        assert len(channel["signature_devices"]) >= 2
        assert channel["copy_without"], channel["id"]
        routes = channel["routes"]
        assert set(routes) == {"formats", "styles", "capabilities", "adapters"}
        assert set(routes["formats"]) <= format_ids
        assert set(routes["styles"]) <= style_ids
        assert set(routes["capabilities"]) <= capability_ids
        assert set(routes["adapters"]) <= adapter_ids
    for kit in kits:
        assert kit["kind"] in vr.KIT_KINDS
        assert set(kit["formats"]) <= format_ids
        assert set(kit["styles"]) <= style_ids
        assert set(kit["adapters"]) <= adapter_ids
        assert set(kit["capabilities"]) <= capability_ids
        assert len(kit["failure_modes"]) >= 2


def test_new_educational_formats_are_generated_into_skills():
    ids = {f["id"] for f in vr.load_formats()}
    for expected in [
        "math-visual-essay", "science-animation-explainer", "desk-science-explainer",
        "history-narrative-documentary", "video-essay", "archive-documentary",
        "clip-commentary", "engineering-breakdown",
    ]:
        assert expected in ids
        assert vr.get_format(expected)["generate_skill"] is True


def test_format_refs_never_render_bare_video_prefixed_format_ids():
    # `video-essay` is a format id that must render as its skill id, not be mistaken for a skill.
    essay = next(c for c in vr.load_channels() if c["id"] == "big-think")
    rendered = vr._format_refs(essay["routes"]["formats"])
    assert "`video-format-video-essay`" in rendered
    assert "`video-essay`" not in rendered
