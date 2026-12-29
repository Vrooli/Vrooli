"""Deterministic, built-in mechanical checks the sensor runner executes over a registered version.

A check is a *gate*, not a quality opinion: it reads the version's retained primary file and returns a score `0..10`
and a one-line detail. `Assessment.lean` rules then cap any critic's number with a score below the sensor's `pass_at`.
The checks are declared by name in `sensors.json`; this module never decides what to do with a result.

Three checks ship:

- `bytes` — the artifact matches the family its kind claims (PDF for a book proof, MP4 for a film, HTML or image for a
  page) and clears a size floor. It catches a truncated, renamed or mis-typed file that a digest check accepts. The
  floor is `512` bytes for a binary artifact and `40` for a text one, since a good cold email or caption is short by
  design; a sensor may override it with a declared `floor_bytes`.
- `tokens` — a decodable text file carries no unresolved template token, placeholder or TODO. It is the gate an outreach
  or prose draft must clear before a reader sees it.
- `substance` — a prose draft has a minimum of readable text and is not dominated by one repeated line.

Deeper, studio-owned checks (a book's bleed, a film's captions, a page's contrast) are declared with a `command`
instead and run by the studio; this module is only the floor every kind shares.
"""
from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
from pathlib import Path

TEXT = re.compile(r"\{\{[^{}]{1,80}\}\}|__[A-Z][A-Z0-9_]{2,}__|\bTODO\b|\bFIXME\b|\bPLACEHOLDER\b|\blorem ipsum\b|\bXXX\b",
                  re.IGNORECASE)
WORDS = re.compile(r"[A-Za-z][A-Za-z'-]*")
# A binary artifact below this many bytes is truncated or mis-typed.
MIN_BYTES = 512
# A text artifact is not truncated in the same way: a good cold email or caption
# is a few hundred bytes by design. The floor only catches a near-empty file;
# `substance` and `tokens` are the gates a text draft must clear.
MIN_TEXT_BYTES = 40

# The file family each kind may claim, by signature. A kind absent here accepts any recognized family.
FAMILIES = {
    "book": {"pdf", "epub", "html"},
    "book-page": {"pdf", "png", "jpeg"},
    "cover": {"pdf", "png", "jpeg", "webp", "svg"},
    "cover-set": {"pdf", "png", "jpeg", "webp", "svg", "epub"},
    "illustration": {"png", "jpeg", "webp", "svg"},
    "image": {"png", "jpeg", "webp", "gif", "svg"},
    "postcard": {"pdf", "png", "jpeg"},
    "workbook": {"pdf", "epub", "html"},
    "film": {"mp4", "webm"},
    "video": {"mp4", "webm"},
    "animatic": {"mp4", "webm"},
    "landing-page": {"html"},
    "prototype": {"html"},
    "ux-preview": {"html", "png", "jpeg"},
    "walkthrough": {"html", "pdf", "mp4", "webm", "text"},
    "copy": {"text"},
    "documentation": {"text"},
    "proposal-register": {"text"},
    "offer": {"text"},
}
PROSE = {"copy", "documentation", "proposal-register", "offer"}


def _detect(data: bytes) -> str:
    head = data[:4096]
    if data.startswith(b"%PDF-"):
        return "pdf"
    if data.startswith(b"PK\x03\x04"):
        return "epub"
    if data.startswith(b"\x89PNG\r\n\x1a\n"):
        return "png"
    if data.startswith(b"\xff\xd8\xff"):
        return "jpeg"
    if data.startswith((b"GIF87a", b"GIF89a")):
        return "gif"
    if data.startswith(b"RIFF") and data[8:12] == b"WEBP":
        return "webp"
    if data.startswith(b"\x1a\x45\xdf\xa3"):
        return "webm"
    if data[4:8] == b"ftyp":
        return "mp4"
    try:
        text = head.decode("utf-8")
    except UnicodeDecodeError:
        return "unknown"
    lowered = text.lstrip().lower()
    if lowered.startswith("<?xml") and "<svg" in lowered:
        return "svg"
    if "<svg" in lowered and "<html" not in lowered:
        return "svg"
    if lowered.startswith("<!doctype html") or "<html" in lowered or lowered.startswith("<head"):
        return "html"
    return "text"


def _text(data: bytes) -> str | None:
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError:
        return None


def _bytes(entry, *, floor: int | None = None) -> tuple[int, str]:
    manifest = entry["manifest"]
    path = Path(entry["path"])
    data = path.read_bytes()
    family = _detect(data)
    expected = FAMILIES.get(manifest["kind"])
    if not data:
        return 0, "empty file"
    limit = floor if floor is not None else (MIN_TEXT_BYTES if manifest["kind"] in PROSE else MIN_BYTES)
    if len(data) < limit:
        return 3, f"{len(data)} bytes is below the {limit}-byte floor"
    if expected is None or family in expected:
        return 10, f"{family} artifact, {len(data)} bytes"
    return 6, f"{family} artifact, but kind {manifest['kind']} claims {'/'.join(sorted(expected))}"


def _tokens(entry) -> tuple[int, str] | None:
    text = _text(Path(entry["path"]).read_bytes())
    if text is None:
        return None
    hits = sorted({match.group(0) for match in TEXT.finditer(text)})
    if not hits:
        return 10, "no unresolved token"
    return max(0, 10 - 2 * min(len(hits), 5)), "unresolved: " + ", ".join(hits[:5])


def _substance(entry) -> tuple[int, str] | None:
    text = _text(Path(entry["path"]).read_bytes())
    if text is None:
        return None
    words = WORDS.findall(text)
    if not words:
        return 0, "no readable words"
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    repeated = max((lines.count(line) for line in set(lines)), default=0)
    base = 10 if len(words) >= 30 else 6 if len(words) >= 10 else 2
    if repeated > 3:
        base = min(base, 4)
    detail = f"{len(words)} words"
    if repeated > 3:
        detail += f", one line repeated {repeated} times"
    return base, detail


def _detector_binary() -> str | None:
    """The local prosedetect binary, if this host has one. Absence is not an error: the check just skips."""
    explicit = os.environ.get("PROSEDETECT_BIN")
    if explicit and Path(explicit).is_file():
        return explicit
    found = shutil.which("prosedetect")
    if found:
        return found
    repo = Path(__file__).resolve().parents[2]
    for candidate in (repo / "packages" / "prosedetect" / "prosedetect", Path("packages/prosedetect/prosedetect")):
        if candidate.is_file():
            return str(candidate)
    return None


def _detect_prose(entry) -> tuple[int, str] | None:
    """Score a prose draft with the local detector: 10 = reads human, 0 = reads fully machine-like.

    The detector works in an AI-likelihood; this check flips it so that, like every other check, a higher
    score is better. Short text is not scored: an abstention must never become a passing grade.
    """
    binary = _detector_binary()
    if binary is None:
        return None
    command = [binary, "score"]
    calibration = os.environ.get("PROSEDETECT_CALIBRATION")
    if calibration:
        command += ["--calibration", calibration]
    command += ["--file", entry["path"]]
    try:
        completed = subprocess.run(command, capture_output=True, text=True, timeout=60)
    except (OSError, subprocess.SubprocessError):
        return None
    if completed.returncode != 0:
        return None
    try:
        reading = json.loads(completed.stdout)
    except json.JSONDecodeError:
        return None
    if not reading.get("confident"):
        return None
    score = max(0, min(10, round(10 * (1 - float(reading["ai_likelihood"])))))
    return score, f"ai_likelihood {reading['ai_likelihood']:.2f} ({reading['band']}, {reading.get('reliability', 'prior')})"


BUILTINS = {"bytes": _bytes, "tokens": _tokens, "substance": _substance, "detect": _detect_prose}

# The kinds a web/app page check may read.
WEB = {"landing-page", "prototype", "ux-preview", "walkthrough"}

# Mechanically detectable AI-slop tells (design-intelligence L08), each named with its penalty.
SLOP_TELLS = [
    (re.compile(r"\blorem ipsum\b", re.I), 5, "lorem ipsum"),
    (re.compile(r"\b(?:placeholder|illustrative|sample only|dummy text|text goes here)\b", re.I), 4, "placeholder copy"),
    (re.compile(r"\b(?:john|jane)\s+doe\b", re.I), 4, "John/Jane Doe"),
    (re.compile(r"\b(?:acme|example\.com|foo ?bar)\b", re.I), 3, "Acme/example placeholder"),
    (re.compile(r"(?:^|[;{\s])(?:color|background|background-color|fill|stroke)\s*[=:]\s*#(?:0{3}(?:000)?|f{3}(?:fff)?)\b", re.I), 2,
     "pure black/white used as a colour (no tinted neutral)"),
]
GENERIC_CTA = re.compile(r"\b(?:get started|learn more|sign ?up|book a demo|try it now)\b", re.I)


def _slop(entry) -> tuple[int, str] | None:
    """Page copy and colour: the mechanically detectable AI-slop tells. A close regex pass, not a critic."""
    text = _text(Path(entry["path"]).read_bytes())
    if text is None:
        return None
    penalty = 0
    hits: list[str] = []
    for pattern, weight, name in SLOP_TELLS:
        found = pattern.findall(text)
        if found:
            penalty += weight
            hits.append(name)
    ctas = len(GENERIC_CTA.findall(text))
    if ctas > 6:
        penalty += 2
        hits.append(f"{ctas} generic CTAs")
    score = max(0, 10 - min(penalty, 10))
    return score, (", ".join(hits) if hits else "no detectable slop tell")


def _breakpoints(entry) -> tuple[int, str] | None:
    """A page that composes only one width is a phone trap; a fluid layout with no media query is acceptable."""
    text = _text(Path(entry["path"]).read_bytes())
    if text is None:
        return None
    medias = re.findall(r"@media[^{]*?\((?:max|min)-width\s*:\s*(\d+(?:\.\d+)?)px", text, re.I)
    widths = sorted({int(float(w)) for w in medias})
    if not widths:
        if re.search(r"container-type|@container|\bclamp\(", text, re.I):
            return 8, "fluid/container layout, no width breakpoints (acceptable)"
        return 3, "no width breakpoints and no fluid layout"
    return (10 if len(widths) >= 2 else 6), f"{len(widths)} width breakpoints: {', '.join(map(str, widths))}px"


def _style_fidelity(entry) -> tuple[int, str] | None:
    """Does the page actually use the target's captured tokens? Reads a sibling `proposal.json`.

    A proposal that ignored the target's real palette is the exact failure this check exists to catch,
    so it reads the same config the spine wrote rather than re-deciding the style here.
    """
    path = Path(entry["path"])
    proposal = path.parent / "proposal.json"
    if not proposal.is_file():
        return None
    try:
        config = json.loads(proposal.read_text())
    except json.JSONDecodeError:
        return None
    colors = (config.get("_grounded") or {}).get("census_colors") or []
    text = _text(path.read_bytes())
    if text is None or not colors:
        return None
    lowered = text.lower()
    used = [c for c in colors if c.lower() in lowered]
    ratio = len(used) / len(colors)
    return round(10 * ratio), f"{len(used)}/{len(colors)} captured token colours present in the page"


# The shared design vocabulary lives in `templates/design`: one home per fact, so this check
# reads the operator's own banned list rather than restating it.
_VOCABULARY_DIR = Path(__file__).resolve().parents[2] / "templates" / "design"
# Status rendered as a pill/badge/chip is `pill-per-status`; a page dense with them is the tell.
_PILL_CLASS = re.compile(r"""class\s*=\s*["'][^"']*\b(?:pill|badge|chip|lozenge|tag)\b""", re.I)


def _vocabulary() -> dict[str, set[str]]:
    """The design ids a proposal may name (`known`) and the ids the operator has banned (`banned`)."""
    banned: set[str] = set()
    known: set[str] = set()
    avoid = _VOCABULARY_DIR / "avoid.json"
    if avoid.is_file():
        try:
            banned = set(json.loads(avoid.read_text()).get("ids", []))
        except json.JSONDecodeError:
            pass
    aesthetics = _VOCABULARY_DIR / "aesthetics"
    for table in sorted(aesthetics.glob("*.json")) if aesthetics.is_dir() else []:
        try:
            data = json.loads(table.read_text())
        except json.JSONDecodeError:
            continue
        if data.get("id"):
            known.add(data["id"])
        for record in data.get("records", []):
            if record.get("id"):
                known.add(record["id"])
    return {"banned": banned, "known": known}


def _aesthetic_fit(entry) -> tuple[int, str] | None:
    """Does the page declare an art direction, and does it avoid the banned aesthetics?

    A close pass, not a critic: it reads the work's own `proposal.json` for the declared
    direction/aesthetic and the operator's vocabulary in `templates/design` for the banned ids.
    The failure this prevents is the one the operator keeps seeing — proposals that default to a
    dark terminal of status pills, the exact looks `avoid.json` names. A page that names no
    direction is a mood, not an executable art direction, so it scores below the bar.
    """
    path = Path(entry["path"])
    text = _text(path.read_bytes())
    if text is None:
        return None
    vocabulary = _vocabulary()
    proposal = path.parent / "proposal.json"
    direction = aesthetic = None
    if proposal.is_file():
        try:
            config = json.loads(proposal.read_text())
        except json.JSONDecodeError:
            config = {}
        style = config.get("style") or {}
        direction = style.get("direction") or config.get("direction")
        aesthetic = style.get("aesthetic") or config.get("aesthetic")

    issues: list[str] = []
    penalty = 0
    if not direction and not aesthetic:
        penalty += 4
        issues.append("no direction or aesthetic declared (a proposal without an art direction is a mood)")
    if aesthetic in vocabulary["banned"]:
        penalty += 6
        issues.append(f"aesthetic {aesthetic!r} is on the banned list (templates/design/avoid.json)")
    elif aesthetic and aesthetic not in vocabulary["known"]:
        penalty += 2
        issues.append(f"aesthetic {aesthetic!r} is not a known vocabulary id")
    pills = len(_PILL_CLASS.findall(text))
    if pills >= 8:
        penalty += 2
        issues.append(f"{pills} pill/badge status classes (avoid 'pill-per-status')")
    score = max(0, 10 - min(penalty, 10))
    return score, ("; ".join(issues) if issues else "a declared direction, no banned aesthetic")


BUILTINS.update({"slop": _slop, "breakpoints": _breakpoints, "style-fidelity": _style_fidelity,
                 "aesthetic-fit": _aesthetic_fit})


def applicable(name: str, entry) -> bool:
    """Whether a built-in check can read this version at all (a text check skips a PDF)."""
    if name == "detect":
        return entry["manifest"]["kind"] in PROSE and _detector_binary() is not None
    if name == "substance" and entry["manifest"]["kind"] not in PROSE:
        return False
    if name in ("tokens", "substance"):
        return _text(Path(entry["path"]).read_bytes()) is not None
    if name in ("slop", "breakpoints", "aesthetic-fit"):
        return entry["manifest"]["kind"] in WEB and _text(Path(entry["path"]).read_bytes()) is not None
    if name == "style-fidelity":
        return entry["manifest"]["kind"] in WEB and (Path(entry["path"]).parent / "proposal.json").is_file()
    return True


def run(name: str, entry, *, sensor: dict | None = None) -> tuple[int, str] | None:
    """The check's (score, detail) for one version, or None when it cannot read it.

    A sensor declaration may override a built-in's default with data (for example
    ``floor_bytes`` for ``bytes``), so the pipeline is tuned without editing the engine."""
    if name not in BUILTINS or not applicable(name, entry):
        return None
    if name == "bytes":
        floor = (sensor or {}).get("floor_bytes")
        return _bytes(entry, floor=floor if isinstance(floor, int) else None)
    return BUILTINS[name](entry)
