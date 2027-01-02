"""Export bounded offline evidence. Nothing here writes a shopper verdict."""

import base64
import hashlib
import json
import re
from pathlib import Path

from listing_capture import listing_preview
from observations import check_observations, staged_digest

names = ("finds", "gets", "opens", "session", "pays", "updates", "leaves")
if Path("boot.log").stat().st_size > 8 * 1024 * 1024:
    raise SystemExit("Guest log exceeds the evidence limit")
log = Path("boot.log").read_text(errors="replace")
boot = re.search(r"^fresh and offline ([a-f0-9-]{36})$", log, re.MULTILINE)
if not boot:
    raise SystemExit("Missing guest isolation receipt")
out = Path(boot[1])
out.mkdir(mode=0o700)
evidence = {}
with open("captures", "rb") as source:
    for name in names:
        line = source.readline(4 * 1024 * 1024)
        if not line:
            break
        label, data = line.strip().split(b" ", 1)
        if label.decode() != name:
            raise ValueError("Unexpected capture order")
        image = base64.b64decode(data, validate=True)
        digest = hashlib.sha256(image).hexdigest()
        if (
            not image.startswith(b"\x89PNG\r\n\x1a\n")
            or f"capture {name} {digest}" not in log
        ):
            raise ValueError("Capture missing or incomplete")
        (out / (name + ".png")).write_bytes(image)
        evidence[name] = digest
records = [line for line in log.splitlines() if line.startswith("observed ")]
result = {
    "boot": boot[1],
    "scope": "offline fixture only",
    "captures": evidence,
    "observations": records,
}
(out / "partial.json").write_text(json.dumps(result, indent=2) + "\n")
print(out)
if len(evidence) != len(names) or "observed removal complete" not in records:
    raise SystemExit("Incomplete offline guest walk")

# Compare with actual host inputs, outside the guest snapshot. Keep partial
# evidence for diagnosis but never accept an incomplete observation stream.
shop = Path("root/opt/shop")
automatic = check_observations(
    records, staged_digest(shop, "0.0.1"), staged_digest(shop, "0.0.3")
)
result["automatic_restart"] = automatic
(out / "receipt.json").write_text(json.dumps(result, indent=2) + "\n")
(out / "partial.json").unlink()

# A manual reopen is still a failed update check. Preserve only the earlier
# app pictures in a separate, explicitly offline preview manifest.
(out / "listing-preview.json").write_text(
    json.dumps(listing_preview(out, result), indent=2) + "\n"
)

if not automatic:
    raise SystemExit("Automatic restart unverified. See the manual reopen evidence.")
