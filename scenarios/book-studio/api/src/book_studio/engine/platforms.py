"""Resolve editorial format trims against authoritative printer profiles."""
from __future__ import annotations

import json
from decimal import Decimal, InvalidOperation, ROUND_HALF_UP
from pathlib import Path


ENGINE = Path(__file__).resolve().parent
THOUSANDTH_IN = Decimal("0.001")


def _number(value: object, field: str) -> Decimal:
    try:
        return Decimal(str(value))
    except (InvalidOperation, ValueError):
        raise ValueError(f"{field} must be a decimal inch value") from None


def _profiles(profile_id: str) -> dict:
    for filename, collection in (("platforms.json", "platforms"), ("printers.json", "printers")):
        path = ENGINE / "data" / filename
        rows = json.loads(path.read_text(encoding="utf-8"))[collection]
        profile = next((row for row in rows if row["id"] == profile_id), None)
        if profile is not None:
            return profile
    raise ValueError(f"format references unknown printer profile {profile_id!r}")


def _trim_sizes(profile: dict) -> list[tuple[Decimal, Decimal]]:
    sizes = []
    for row in profile.get("trim_sizes_in", []):
        size = row.get("size") if isinstance(row, dict) else row
        if isinstance(size, list) and len(size) == 2:
            sizes.append((_number(size[0], "profile trim width"), _number(size[1], "profile trim height")))
    return sizes


def inside_gutter(profile: dict, page_count: int) -> Decimal:
    """Return the declared inside margin for the inclusive page-count band."""
    if isinstance(page_count, bool) or not isinstance(page_count, int) or page_count < 1:
        raise ValueError("book_print_page_count_invalid: page count must be a positive integer")
    for band in profile.get("margin_bands_by_page_count", []):
        start, end = band.get("from"), band.get("through")
        if (start is None or page_count >= start) and (end is None or page_count <= end):
            value = band.get("inside_gutter_in", band.get("recommended_bind_side_margin_in", band.get("outer_and_inside_recommended_minimum_in")))
            if value is not None:
                return _number(value, "inside gutter")
    raise ValueError(f"book_print_profile_page_band_missing: {page_count} pages")


def calculate_cover_dimensions(
    profile: dict, page_count: int, trim_width: object, trim_height: object,
    paper: str, bleed: object | None = None,
) -> dict:
    """Calculate a paperback wrap using profile values and decimal inches.

    Spine width follows the platform's published thousandth-inch precision;
    all wrap dimensions are then derived from that rounded spine width.
    """
    minimum_pages = int(profile["minimum_cover_page_count"])
    if isinstance(page_count, bool) or not isinstance(page_count, int) or page_count < minimum_pages:
        raise ValueError(f"paperback cover requires at least {minimum_pages} interior pages")
    factors = profile["spine_factor_in_per_page_by_paper"]
    if paper not in factors:
        raise ValueError(f"unknown paper type {paper!r}; choose {', '.join(factors)}")

    width = _number(trim_width, "trim width")
    height = _number(trim_height, "trim height")
    if not width.is_finite() or not height.is_finite() or width <= 0 or height <= 0:
        raise ValueError("trim width and height must be positive finite inches")
    requested_bleed = _number(profile["bleed_in"]["cover_trim_edges"] if bleed is None else bleed, "cover bleed")
    profile_bleed = _number(profile["bleed_in"]["cover_trim_edges"], "profile cover bleed")
    if requested_bleed != profile_bleed:
        raise ValueError(f"KDP paperback wrap requires exactly {profile_bleed} in bleed on all sides")

    if not any((width, height) == size for size in _trim_sizes(profile)):
        custom = profile.get("custom_trim_range_in", {})
        in_range = all(
            _number(bounds[0], "custom trim bound") <= dimension <= _number(bounds[1], "custom trim bound")
            for dimension, bounds in ((width, custom.get("width", [])), (height, custom.get("height", [])))
            if len(bounds) == 2
        )
        if not in_range or len(custom.get("width", [])) != 2 or len(custom.get("height", [])) != 2:
            raise ValueError(f"trim {width} x {height} in is outside platform profile {profile['id']}")

    spine = (Decimal(page_count) * _number(factors[paper], "spine factor")).quantize(THOUSANDTH_IN, rounding=ROUND_HALF_UP)
    return {
        "bleed_in": requested_bleed,
        "back_width_in": width,
        "spine_width_in": spine,
        "front_width_in": width,
        "wrap_width_in": 2 * requested_bleed + 2 * width + spine,
        "wrap_height_in": 2 * requested_bleed + height,
        "spine_text_allowed": page_count >= int(profile["minimum_pages_for_spine_text"]),
    }


def resolve_format_trim(format_name: str, trim: dict, formats_path: Path | None = None) -> dict:
    """Validate a format trim against its profile and return profile-backed dimensions."""
    formats_path = formats_path or ENGINE / "formats.json"
    formats = json.loads(formats_path.read_text(encoding="utf-8"))["formats"]
    format_spec = formats.get(format_name)
    if format_spec is None:
        raise ValueError(f"unknown format {format_name!r}")
    profile = _profiles(format_spec["profile_id"])
    requested = (_number(trim["width_in"], "trim width"), _number(trim["height_in"], "trim height"))
    allowed = _trim_sizes(profile)
    match = next((size for size in allowed if size == requested), None)
    if match is not None:
        width, height = match
    else:
        custom = profile.get("custom_trim_range_in")
        if not custom:
            raise ValueError(f"trim {requested[0]} x {requested[1]} in is not allowed by {profile['id']}")
        width_range, height_range = custom["width"], custom["height"]
        width_min, width_max = (_number(value, "custom trim width") for value in width_range)
        height_min, height_max = (_number(value, "custom trim height") for value in height_range)
        if not (width_min <= requested[0] <= width_max and height_min <= requested[1] <= height_max):
            raise ValueError(f"trim {requested[0]} x {requested[1]} in is outside {profile['id']} custom trim range")
        width, height = requested
    return {**trim, "width_in": float(width), "height_in": float(height), "profile_id": profile["id"]}
