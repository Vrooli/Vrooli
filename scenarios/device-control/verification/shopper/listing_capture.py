"""Select app-only frames from an offline walk without producing a store verdict."""

import hashlib
import json
import re
from pathlib import Path


def listing_preview(directory: Path, receipt: dict) -> dict:
    if receipt.get("scope") != "offline fixture only":
        raise ValueError("expected an offline shopper receipt")
    observed = receipt["observations"]
    if "observed terminal file AQUILA-SAVED" not in observed:
        raise ValueError("the useful action is missing")
    files = [
        match.groups()
        for line in observed
        if (match := re.fullmatch(
            r"observed download /home/shopper/Downloads/Aquila-([0-9.]+)\.AppImage ([a-f0-9]{64})",
            line,
        ))
    ]
    if len(files) != 1:
        raise ValueError("ambiguous release identity")
    version, digest = files[0]
    if not any(line.startswith("observed launch ") and f"'version': '{version}'" in line for line in observed):
        raise ValueError("the running and downloaded versions differ")

    # These are the only two captures taken while the downloaded version
    # is in the foreground. The later update belongs to a *different* file.
    pages = []
    for page in ("opens", "session"):
        filename = page + ".png"
        path = directory / filename
        if path.is_symlink() or path.stat().st_size > 4 * 1024 * 1024:
            raise ValueError("unsafe picture")
        image = path.read_bytes()
        checksum = hashlib.sha256(image).hexdigest()
        if not image.startswith(b"\x89PNG\r\n\x1a\n") or checksum != receipt["captures"].get(page):
            raise ValueError("capture mismatch")
        pages.append({"id": page, "file": filename, "sha256": checksum})
    return {
        "scope": "offline fixture only",
        "app": "web-console",
        "boot": receipt["boot"],
        "version": version,
        "download_sha256": digest,
        "pages": pages,
    }


if __name__ == "__main__":
    import sys

    root = Path(sys.argv[1])
    data = json.loads((root / "receipt.json").read_text())
    print(json.dumps(listing_preview(root, data), indent=2))
