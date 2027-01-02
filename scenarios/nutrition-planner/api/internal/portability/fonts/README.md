# Bundled print fonts

The PDF writer uses DejaVu Sans for its existing print styles. It selects Nooch Print JP for Japanese text blocks, including accents and quantities on the same line. Documents with Latin text load only the DejaVu faces for printing.

Nooch Print JP comes from the Japanese faces of Noto Sans CJK under the SIL Open Font License 1.1. The conversion selects the available Basic Multilingual Plane repertoire from JIS X 0213, Japanese punctuation and kana, and compatible Latin and quantity glyphs. The source's horizontal advances are preserved. The font is renamed to distinguish it from upstream. See [OFL-Noto.txt](OFL-Noto.txt). DejaVu's license remains in [LICENSE.txt](LICENSE.txt).

Regenerate from a local copy of the two Noto Sans CJK TTC files with Python 3.12 and fontTools 4.59.1. The version used for this bundle was Debian/Ubuntu `fonts-noto-cjk 1:20230817+repack1-3`.

```sh
python3 build_print_jp.py /usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc /usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc
```

| Source | SHA-256 |
|---|---|
| NotoSansCJK-Regular.ttc | `b76b0433203017ca80401b2ee0dd69350349871c4b19d504c34dbdd80541690a` |
| NotoSansCJK-Bold.ttc | `faa5f3656a78b2e2d450d27fe8382c778bc2b6bb5ea29c986664a6a435056ceb` |

The converted gzip files are embedded in the Go binary. FontTools is used for maintenance only. The print path expands each weight on demand and the PDF writer includes the glyphs used in each file.

This path supports horizontal Japanese text with the bundled characters. The TrueType reader uses Basic Multilingual Plane mappings. Supplementary characters, ideographic variation sequences and contextual shaping are outside its glyph and layout support.
