#!/usr/bin/env python3
"""Turn downloaded books, PDFs and page-image folders into something a model can read cheaply.

<src> is one PDF, a folder of PDFs, or a folder whose subfolders each hold one book (page images in
natural name order, or PDFs). For every book it writes into <out>/:

  text/<book>.json  source path, page count, sha256 (PDFs), and per-page text: the PDF's text layer
                    (pdftotext), or tesseract OCR for image pages and PDF pages without text (--ocr)
  sheets/<book>_N.jpg contact sheets of the pages in reading order, each page labelled with its number.
                    With --spreads, facing pages are joined (1 alone, then 2-3, 4-5 ...), which is how
                    picture books, comics and workbooks are designed and must be judged.

Existing outputs are kept, so a re-run only processes new books.

Usage: uv run --no-project --with opencv-python-headless python -I page_digest.py <src> <out>
           [--spreads] [--width 420] [--cols 3] [--rows 2] [--dpi 80] [--max-pages 400] [--ocr] [--text-only]
Use --spreads only when each PDF page or image is one page; skip it when a page is already a spread.
Needs pdftoppm/pdftotext (poppler); tesseract for --ocr. `uv run --with` supplies OpenCV, which -I hides.
"""
import argparse
import glob
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile

import cv2
import numpy as np

IMG_EXT = (".jpg", ".jpeg", ".png", ".webp", ".gif", ".tif", ".tiff", ".bmp")


def natural(path):
    """Sort page2 before page10."""
    return [int(t) if t.isdigit() else t.lower() for t in re.split(r"(\d+)", os.path.basename(path))]


def books(src):
    """(name, path) per book: a PDF, a folder of page images, or a folder holding PDFs (one book each)."""
    if os.path.isfile(src):
        return [(os.path.splitext(os.path.basename(src))[0], src)]
    out = []
    for p in sorted(glob.glob(os.path.join(src, "*")), key=natural):
        if p.lower().endswith(".pdf"):
            out.append((os.path.splitext(os.path.basename(p))[0], p))
        elif os.path.isdir(p):
            files = os.listdir(p)
            if any(f.lower().endswith(IMG_EXT) for f in files):
                out.append((os.path.basename(p), p))
            else:
                pdfs = sorted(f for f in files if f.lower().endswith(".pdf"))
                for f in pdfs:
                    name = os.path.basename(p) if len(pdfs) == 1 else os.path.basename(p) + "__" + os.path.splitext(f)[0]
                    out.append((name, os.path.join(p, f)))
    return out


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def pdf_pages(pdf):
    r = subprocess.run(["pdfinfo", pdf], capture_output=True, text=True)
    for ln in r.stdout.splitlines():
        if ln.startswith("Pages:"):
            return int(ln.split()[1])
    return 0


def pdf_text(pdf, n):
    pages = []
    for p in range(1, n + 1):
        r = subprocess.run(["pdftotext", "-layout", "-f", str(p), "-l", str(p), pdf, "-"],
                           capture_output=True, text=True)
        pages.append(r.stdout.strip())
    return pages


def ocr(path):
    r = subprocess.run(["tesseract", path, "-", "--psm", "3"], capture_output=True, text=True)
    return r.stdout.strip()


def render_pdf(pdf, n, dpi, tmp):
    subprocess.run(["pdftoppm", "-r", str(dpi), "-jpeg", "-l", str(n), pdf, os.path.join(tmp, "p")], check=True)
    return sorted(glob.glob(os.path.join(tmp, "p*.jpg")))


def fit(img, width):
    h, w = img.shape[:2]
    return cv2.resize(img, (width, max(1, round(h * width / w))), interpolation=cv2.INTER_AREA)


def label(img, text):
    cv2.rectangle(img, (0, 0), (12 + 11 * len(text), 24), (255, 255, 255), -1)
    cv2.putText(img, text, (6, 17), cv2.FONT_HERSHEY_SIMPLEX, 0.5, (0, 0, 160), 1, cv2.LINE_AA)
    return img


def cells(paths, spreads, width):
    """Yield (labelled image) per cell: one page, or a facing-page spread."""
    imgs = [(i + 1, cv2.imread(p)) for i, p in enumerate(paths)]
    imgs = [(n, im) for n, im in imgs if im is not None]
    if not spreads:
        for n, im in imgs:
            yield label(fit(im, width), f"p{n}")
        return
    groups = [imgs[:1]] + [imgs[i:i + 2] for i in range(1, len(imgs), 2)]
    for g in groups:
        if not g:
            continue
        h = max(im.shape[0] * width // im.shape[1] for _, im in g)
        row = [cv2.resize(im, (width, h), interpolation=cv2.INTER_AREA) for _, im in g]
        both = np.hstack(row) if len(row) > 1 else row[0]
        yield label(both, "p" + "-".join(str(n) for n, _ in g))


def write_sheets(cell_list, dest_prefix, cols, rows):
    per = cols * rows
    for s in range(0, len(cell_list), per):
        chunk = cell_list[s:s + per]
        w = max(c.shape[1] for c in chunk)
        h = max(c.shape[0] for c in chunk)
        sheet = np.full((h * ((len(chunk) + cols - 1) // cols), w * min(cols, len(chunk)), 3), 255, np.uint8)
        for i, c in enumerate(chunk):
            y, x = (i // cols) * h, (i % cols) * w
            sheet[y:y + c.shape[0], x:x + c.shape[1]] = c
        cv2.imwrite(f"{dest_prefix}_{s // per}.jpg", sheet, [cv2.IMWRITE_JPEG_QUALITY, 82])


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("src")
    ap.add_argument("out")
    ap.add_argument("--spreads", action="store_true", help="join facing pages (picture books, comics, workbooks)")
    ap.add_argument("--width", type=int, default=420, help="width of one page on a sheet")
    ap.add_argument("--cols", type=int, default=3)
    ap.add_argument("--rows", type=int, default=2)
    ap.add_argument("--dpi", type=int, default=80, help="PDF render resolution for sheets")
    ap.add_argument("--max-pages", type=int, default=400)
    ap.add_argument("--ocr", action="store_true", help="OCR image pages and PDF pages without a text layer")
    ap.add_argument("--text-only", action="store_true")
    a = ap.parse_args()

    found = books(a.src)
    if not found:
        sys.exit(f"no PDFs or page-image folders in {a.src}")
    text_dir, sheet_dir = os.path.join(a.out, "text"), os.path.join(a.out, "sheets")
    os.makedirs(text_dir, exist_ok=True)
    os.makedirs(sheet_dir, exist_ok=True)
    cols = max(1, a.cols - 1) if a.spreads and a.cols > 2 else a.cols
    for name, path in found:
        out_json = os.path.join(text_dir, name + ".json")
        have_sheets = glob.glob(os.path.join(sheet_dir, name + "_*.jpg"))
        if os.path.exists(out_json) and (a.text_only or have_sheets):
            print(name, "kept", flush=True)
            continue
        rec = {"book": name, "source": path}
        with tempfile.TemporaryDirectory(prefix="pages_") as tmp:
            if os.path.isfile(path):
                n = min(pdf_pages(path), a.max_pages)
                rec.update({"sha256": sha256(path), "pages": n})
                texts = pdf_text(path, n)
                need_render = not a.text_only or (a.ocr and any(len(t) < 20 for t in texts))
                page_imgs = render_pdf(path, n, a.dpi if not a.ocr else max(a.dpi, 200), tmp) if need_render else []
                if a.ocr:
                    texts = [t if len(t) >= 20 or i >= len(page_imgs) else ocr(page_imgs[i])
                             for i, t in enumerate(texts)]
            else:
                page_imgs = sorted((p for p in glob.glob(os.path.join(path, "*")) if p.lower().endswith(IMG_EXT)), key=natural)
                page_imgs = page_imgs[:a.max_pages]
                rec["pages"] = len(page_imgs)
                texts = [ocr(p) for p in page_imgs] if a.ocr else [""] * len(page_imgs)
            rec["page_text"] = [{"p": i + 1, "text": t} for i, t in enumerate(texts) if t]
            if not a.text_only and page_imgs and not have_sheets:
                write_sheets(list(cells(page_imgs, a.spreads, a.width)), os.path.join(sheet_dir, name), cols, a.rows)
        json.dump(rec, open(out_json, "w"), indent=1, ensure_ascii=False)
        print(name, rec.get("pages"), "pages", flush=True)


if __name__ == "__main__":
    main()
