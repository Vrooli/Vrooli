"""Derive the three print-friendly variants from a base cover configuration."""
from __future__ import annotations

from copy import deepcopy


def transform_cover_configuration(base: dict, variant: str) -> dict:
    """Apply one historical cover transform while preserving unrelated fields."""
    if variant not in {"low_ink", "monochrome", "plain"}:
        raise ValueError(f"unknown cover variant: {variant}")

    result = deepcopy(base)
    result["id"] = f"{base['id']}-{variant.replace('_', '-')}"
    cover = result["cover"]
    flags = cover["variants"]
    flags["low_ink"] = variant == "low_ink"
    flags["monochrome"] = variant == "monochrome"
    flags["plain"] = variant == "plain"
    flags["decorated"] = variant != "plain"

    if variant in {"low_ink", "monochrome"}:
        result["style"]["paper"] = "#FFFFFF"
        result["style"]["accent"] = "#111111"
        result["style"]["ink_mode"] = "low_ink" if variant == "low_ink" else "standard"
        cover["palette"] = {
            key: "#FFFFFF" if key == "paper" else "#111111" if key in {"ink", "accent"} else "#555555"
            for key in cover["palette"]
        }
    elif variant == "plain":
        result["style"]["ornament"] = "plain"

    return result
