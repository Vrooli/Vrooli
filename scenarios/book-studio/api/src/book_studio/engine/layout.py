"""Profile-backed page-count and gutter rules for print layout."""
from __future__ import annotations

import json
from copy import deepcopy
from decimal import Decimal
from pathlib import Path
from platforms import inside_gutter

ENGINE = Path(__file__).resolve().parent
LOOKS_PATH = ENGINE / "data" / "looks.json"
TEMPLATE_PATH = ENGINE / "data" / "looks" / "template.css"
GUTTER_CLEARANCE_IN = Decimal("0.5")


def _profile(profile_id: str) -> dict:
    for file_name, collection in (("platforms.json", "platforms"), ("printers.json", "printers")):
        rows = json.loads((ENGINE / "data" / file_name).read_text(encoding="utf-8"))[collection]
        match = next((row for row in rows if row["id"] == profile_id), None)
        if match:
            return match
    raise ValueError(f"book_print_profile_unknown: {profile_id}")


def resolve_print_layout(profile_id: str, content_pages: int, method: str, blank_page_plan: dict | None = None) -> dict:
    """Resolve profile margin and explicit signature completion without hidden padding."""
    if isinstance(content_pages, bool) or not isinstance(content_pages, int) or content_pages < 1:
        raise ValueError("book_print_page_count_invalid: content_pages must be a positive integer")
    if method not in {"pod", "offset"}:
        raise ValueError(f"book_print_method_invalid: {method}")
    multiple = 4 if method == "pod" else 8
    blank_count = (-content_pages) % multiple
    if blank_count:
        planned_blanks = blank_page_plan.get("append") if isinstance(blank_page_plan, dict) else None
        reason = blank_page_plan.get("reason") if isinstance(blank_page_plan, dict) else None
        placement = blank_page_plan.get("placement") if isinstance(blank_page_plan, dict) else None
        if isinstance(planned_blanks, bool) or not isinstance(planned_blanks, int) or planned_blanks != blank_count or placement != "end" or not isinstance(reason, str) or not reason.strip():
            raise ValueError(
                f"book_print_page_count_invalid: {content_pages} {method} pages must reach a multiple of {multiple}; "
                f"explicit_blank_page_plan_required: place {blank_count} intentional blank page(s) at end with a reason"
            )
    elif blank_page_plan is not None:
        raise ValueError("book_print_blank_page_plan_unneeded: total page count already meets signature multiple")

    total_pages = content_pages + blank_count
    profile = _profile(profile_id)
    profile_inside = inside_gutter(profile, total_pages)
    safe_inside = max(profile_inside, GUTTER_CLEARANCE_IN)
    return {
        "profile_id": profile_id,
        "method": method,
        "content_pages": content_pages,
        "blank_pages": {"append": blank_count, "placement": "end", "reason": reason if blank_count else "not required"},
        "total_pages": total_pages,
        "signature_multiple": multiple,
        "profile_inside_margin_in": float(profile_inside),
        "gutter_clearance_in": float(GUTTER_CLEARANCE_IN),
        "applied_inside_margin_in": float(safe_inside),
    }


def resolve_layout_request(profile_id: str, request: object) -> dict:
    if not isinstance(request, dict):
        raise ValueError("book_print_layout_plan_invalid: pagination must be an object")
    return resolve_print_layout(
        profile_id, request.get("content_pages"), request.get("method"), request.get("blank_page_plan"),
    )


def page_margin_css(plan: dict, outside_margin_in: float) -> str:
    """Keep the inside text edge at least 0.5 in from the gutter."""
    inside = plan["applied_inside_margin_in"]
    return (
        f"@page:right {{ margin-left: {inside}in; margin-right: {outside_margin_in}in; }}\n"
        f"@page:left {{ margin-left: {outside_margin_in}in; margin-right: {inside}in; }}"
    )


def _looks() -> dict:
    return json.loads(LOOKS_PATH.read_text(encoding="utf-8"))


def _merge(base: dict, patch: dict) -> dict:
    result = deepcopy(base)
    for key, value in patch.items():
        if isinstance(value, dict) and isinstance(result.get(key), dict):
            result[key] = _merge(result[key], value)
        else:
            result[key] = deepcopy(value)
    return result


def _tokens_for(name: str, tokens: dict) -> dict:
    token = tokens.get(name)
    if not token:
        raise ValueError(f"unknown interior look token set: {name}")
    base = _tokens_for(token["extends"], tokens) if token.get("extends") else {}
    result = _merge(base, {k: v for k, v in token.items() if k != "extends"})
    result["features"] = list(dict.fromkeys(base.get("features", []) + token.get("features", [])))
    return result


def resolve_customization_preset(config: object) -> object:
    """Expand a named built-in customization into the versioned public shape."""
    if not isinstance(config, dict) or "preset" not in config:
        return config
    if set(config) != {"preset"} or not isinstance(config["preset"], str):
        raise ValueError("built-in customization reference must contain only a preset id")
    document = _looks()

    def resolve(name: str, ancestry: tuple[str, ...] = ()) -> dict:
        if name in ancestry or name not in document["presets"]:
            raise ValueError(f"unknown or recursive built-in customization preset: {name}")
        preset = document["presets"][name]
        inherited = resolve(preset["extends"], ancestry + (name,)) if preset.get("extends") else {}
        result = _merge(inherited, {k: v for k, v in preset.items() if k not in {"extends", "cover_variants"}})
        if preset.get("cover_variants"):
            result["cover_variants"] = preset["cover_variants"]
        return result

    preset = resolve(config["preset"])
    token_set = _tokens_for(preset.pop("tokens"), document["tokens"])
    palette = token_set["palette"]
    preset["style"].setdefault("accent", palette["accent"])
    preset["style"].setdefault("paper", palette["paper"])
    cover = deepcopy(document["covers"][preset["cover"]])
    cover["palette"] = deepcopy(palette["cover_palette"])
    if "cover_variants" in preset:
        cover["variants"] = preset.pop("cover_variants")
    preset["cover"] = cover
    preset["schema_version"] = 1
    return preset


def look_features(design_id: str) -> list[str]:
    document = _looks()
    if design_id not in document["tokens"]:
        raise ValueError(f"customization.style.design_id has no registered look tokens: {design_id}")
    return _tokens_for(design_id, document["tokens"]).get("features", [])


def render_look_stylesheet(design_id: str, style: dict, type_fonts: dict) -> str:
    """Generate the book's single stylesheet from shared rules and look tokens."""
    document = _looks()
    token = _tokens_for(design_id, document["tokens"])
    palette = token["palette"]
    variables = {
        "book-ink": palette["ink"], "book-accent": style["accent"],
        "book-rule": palette["rule"], "book-paper": style["paper"],
        "book-body-font": json.dumps(type_fonts["body"]["family"]),
        "book-display-font": json.dumps(type_fonts["display"]["family"]),
    }
    for group, values in token.get("layout", {}).items():
        for key, value in values.items():
            variable = "look-" + group.replace("_", "-") + "-" + key.replace("_", "-")
            variables[variable] = value
    declarations = ";".join(f"--{key}:{value}" for key, value in variables.items())
    css = f":root{{{declarations}}}\n"
    folios = token.get("contents_folios", {})
    if folios:
        css += "\n".join(
            f'.look-feature-contents-folios .contents a[href="#chapter-{chapter}"]::after {{ content: "{page}"; }}'
            for chapter, page in folios.items()
        )
    return css
