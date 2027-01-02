"""Fail-closed placement bounds for raster image XObjects in a PDF."""
from __future__ import annotations

from pathlib import Path
from typing import Any

from pypdf import PdfReader, __version__ as PYPDF_VERSION
from pypdf.generic import ContentStream

from . import rule


IDENTITY = (1.0, 0.0, 0.0, 1.0, 0.0, 0.0)


def _object(value: Any) -> Any:
    return value.get_object() if hasattr(value, "get_object") else value


def _multiply(current: tuple[float, ...], added: tuple[float, ...]) -> tuple[float, ...]:
    """Compose PDF's cm matrix with the current CTM (column-vector form)."""
    a, b, c, d, e, f = current
    g, h, i, j, k, l = added
    return (
        a * g + c * h,
        b * g + d * h,
        a * i + c * j,
        b * i + d * j,
        a * k + c * l + e,
        b * k + d * l + f,
    )


def _point(matrix: tuple[float, ...], x: float, y: float) -> tuple[float, float]:
    a, b, c, d, e, f = matrix
    return (a * x + c * y + e, b * x + d * y + f)


def _unit_square_bounds(matrix: tuple[float, ...]) -> tuple[float, float, float, float]:
    points = [_point(matrix, x, y) for x, y in ((0, 0), (1, 0), (0, 1), (1, 1))]
    return (
        min(point[0] for point in points),
        min(point[1] for point in points),
        max(point[0] for point in points),
        max(point[1] for point in points),
    )


def _matrix(value: Any) -> tuple[float, ...]:
    if value is None:
        return IDENTITY
    values = tuple(float(item) for item in _object(value))
    if len(values) != 6:
        raise ValueError(f"PDF transformation matrix has {len(values)} entries; expected 6")
    return values


def inspect_pdf_images(path: Path, *, tolerance_pt: float | None = None, max_form_depth: int | None = None,
                       fail_on_bounds: bool = True) -> dict:
    """Check every raster Image XObject placement against its page MediaBox.

    Inline images and malformed/deep Form XObjects fail closed because their
    placement cannot be proven by this walker. Image object extents are tested
    before any clipping, so a layout cannot hide an oversize asset at the page
    edge and still pass this gate.
    """
    thresholds = rule("pdf.image_bounds")["thresholds"]
    tolerance_pt = thresholds["bounds_tolerance_pt"] if tolerance_pt is None else tolerance_pt
    max_form_depth = thresholds["maximum_form_depth"] if max_form_depth is None else max_form_depth
    reader = PdfReader(str(path), strict=True)
    placements: list[dict] = []
    failures: list[dict] = []

    def walk(stream: Any, resources: Any, page_no: int, page_box: tuple[float, float, float, float], ctm: tuple[float, ...], ancestry: tuple[int, ...], depth: int) -> None:
        if depth > max_form_depth:
            raise ValueError(f"page {page_no}: Form XObject nesting exceeds {max_form_depth}; image bounds unverified")
        stream_obj = _object(stream)
        stream_id = id(stream_obj)
        if stream_id in ancestry:
            raise ValueError(f"page {page_no}: recursive Form XObject; image bounds unverified")
        decoded = ContentStream(stream_obj, reader)
        stack: list[tuple[float, ...]] = []
        current = ctm
        resource_obj = _object(resources) if resources is not None else {}
        xobjects = _object(resource_obj.get("/XObject", {}))

        for operands, operator in decoded.operations:
            if operator == b"q":
                stack.append(current)
            elif operator == b"Q":
                if not stack:
                    raise ValueError(f"page {page_no}: unbalanced Q operator; image bounds unverified")
                current = stack.pop()
            elif operator == b"cm":
                current = _multiply(current, tuple(float(value) for value in operands))
            elif operator == b"INLINE IMAGE":
                raise ValueError(f"page {page_no}: inline image found; image bounds unverified")
            elif operator == b"Do":
                if not operands:
                    raise ValueError(f"page {page_no}: Do without an XObject name; image bounds unverified")
                name = str(operands[0])
                if name not in xobjects:
                    raise ValueError(f"page {page_no}: unresolved XObject {name}; image bounds unverified")
                xobject = _object(xobjects[name])
                subtype = str(xobject.get("/Subtype", ""))
                if subtype == "/Image":
                    bounds = _unit_square_bounds(current)
                    pixel_width = int(xobject.get("/Width", 0))
                    pixel_height = int(xobject.get("/Height", 0))
                    if pixel_width <= 0 or pixel_height <= 0:
                        raise ValueError(f"page {page_no}: image XObject has invalid pixel dimensions; dpi unverified")
                    a, b, c, d, _, _ = current
                    placed_width_in = ((a * a + b * b) ** 0.5) / 72
                    placed_height_in = ((c * c + d * d) ** 0.5) / 72
                    if placed_width_in <= 0 or placed_height_in <= 0:
                        raise ValueError(f"page {page_no}: image XObject has zero placed size; dpi unverified")
                    effective_dpi = min(pixel_width / placed_width_in, pixel_height / placed_height_in)
                    x0, y0, x1, y1 = page_box
                    out = (
                        bounds[0] < x0 - tolerance_pt
                        or bounds[1] < y0 - tolerance_pt
                        or bounds[2] > x1 + tolerance_pt
                        or bounds[3] > y1 + tolerance_pt
                    )
                    placement = {
                        "page": page_no,
                        "xobject": name,
                        "bbox_pt": [round(value, 4) for value in bounds],
                        "page_box_pt": [round(value, 4) for value in page_box],
                        "out_of_bounds": bool(out),
                        "pixel_size": [pixel_width, pixel_height],
                        "effective_dpi": round(effective_dpi, 2),
                    }
                    placements.append(placement)
                    if out:
                        failures.append(placement)
                elif subtype == "/Form":
                    form_matrix = _matrix(xobject.get("/Matrix"))
                    child_ctm = _multiply(current, form_matrix)
                    child_resources = xobject.get("/Resources", resource_obj)
                    walk(xobject, child_resources, page_no, page_box, child_ctm, ancestry + (stream_id,), depth + 1)

        if stack:
            raise ValueError(f"page {page_no}: unbalanced q operator; image bounds unverified")

    for page_no, page in enumerate(reader.pages, 1):
        box = tuple(float(value) for value in page.mediabox)
        resources = page.get("/Resources", {})
        contents = page.get_contents()
        if contents is not None:
            walk(contents, resources, page_no, box, IDENTITY, (), 0)

    if failures and fail_on_bounds:
        raise ValueError(f"PDF raster images extend beyond trim page bounds: {failures[:3]}")
    return {
        "image_xobjects_checked": len(placements),
        "out_of_bounds": len(failures),
        "failures": failures,
        "tolerance_pt": tolerance_pt,
        "parser": f"pypdf {PYPDF_VERSION}",
        "method": "pypdf page content traversal; Image XObject unit-square placement before clipping; inline images fail closed",
        "placements": placements,
    }
