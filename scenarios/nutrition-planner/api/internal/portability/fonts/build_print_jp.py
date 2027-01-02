#!/usr/bin/env python3
"""Build bundled, gofpdf-compatible Japanese faces from the local Noto TTCs."""

import argparse
import gzip
from io import BytesIO
from pathlib import Path

from fontTools.fontBuilder import FontBuilder
from fontTools.pens.cu2quPen import Cu2QuPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTCollection


def print_repertoire():
    # JIS X 0213 includes the common JIS X 0208 repertoire. The PDF engine
    # addresses BMP glyphs only. Preserve the normal Latin and quantity symbols
    # in the same font so mixed lines remain searchable in reading order.
    points = set(range(0x20, 0x3100))
    points.update(range(0x31F0, 0x3200))
    points.update(range(0xFF01, 0xFFF0))
    for plane in (b"", b"\x8f"):
        for lead in range(0xA1, 0xFF):
            for tail in range(0xA1, 0xFF):
                try:
                    text = (plane + bytes((lead, tail))).decode("euc_jis_2004")
                except UnicodeDecodeError:
                    continue
                points.update(ord(char) for char in text if ord(char) <= 0xFFFF)
    return points


def build(source_path, destination, style, points):
    source = next(
        face for face in TTCollection(source_path, lazy=True).fonts
        if face["name"].getDebugName(1) == "Noto Sans CJK JP"
    )
    source.recalcTimestamp = False
    cmap = {cp: glyph for cp, glyph in source.getBestCmap().items() if cp in points}
    order = [".notdef", *dict.fromkeys(cmap.values())]
    outline = source.getGlyphSet()
    glyphs = {}
    for name in order:
        pen = TTGlyphPen(None)
        outline[name].draw(Cu2QuPen(pen, max_err=1.0, reverse_direction=True))
        glyphs[name] = pen.glyph()

    font = FontBuilder(source["head"].unitsPerEm, isTTF=True)
    font.setupGlyphOrder(order)
    font.setupCharacterMap(cmap)
    font.setupGlyf(glyphs)
    font.setupHorizontalMetrics({name: source["hmtx"][name] for name in order})
    font.setupHorizontalHeader(ascent=source["hhea"].ascent, descent=source["hhea"].descent)
    font.setupNameTable({
        "familyName": "Nooch Print JP",
        "styleName": style,
        "uniqueFontIdentifier": f"Nooch Print JP {style} 1",
        "fullName": f"Nooch Print JP {style}",
        "psName": f"NoochPrintJP-{style}",
        "version": "Version 1.0",
        "copyright": source["name"].getDebugName(0),
        "licenseDescription": "SIL Open Font License 1.1",
        "licenseInfoURL": "https://openfontlicense.org/",
    })
    source_os = source["OS/2"]
    font.setupOS2(
        sTypoAscender=source_os.sTypoAscender, sTypoDescender=source_os.sTypoDescender,
        usWinAscent=source_os.usWinAscent, usWinDescent=source_os.usWinDescent,
        usWeightClass=source_os.usWeightClass, fsSelection=0x20 if style == "Bold" else 0x40,
    )
    font.font["head"].macStyle = 1 if style == "Bold" else 0
    font.font["head"].created = font.font["head"].modified = source["head"].created
    font.font.recalcTimestamp = False
    font.setupPost()
    content = BytesIO()
    font.save(content)
    destination.write_bytes(gzip.compress(content.getvalue(), compresslevel=9, mtime=0))
    print(f"{destination.name}: {len(cmap)} code points, {len(order)} glyphs, {destination.stat().st_size} bytes")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("regular", type=Path)
    parser.add_argument("bold", type=Path)
    parser.add_argument("--out", type=Path, default=Path(__file__).parent)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=True)
    repertoire = print_repertoire()
    for path, weight in ((args.regular, "Regular"), (args.bold, "Bold")):
        build(path, args.out / f"NoochPrintJP-{weight}.ttf.gz", weight, repertoire)
