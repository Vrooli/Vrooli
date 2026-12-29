#!/usr/bin/env python3
"""Verify hashes for the private SC8 connector-response snapshot and local evidence."""
import hashlib
import json
import os
import sys
from pathlib import Path

ROOT = Path(os.environ.get(
    "SC8_EVIDENCE_ROOT",
    Path.home() / ".vrooli/research/topics/scryr-campaigns/runs/scryr-20261124/evidence/SC8",
))

def check_manifest(path, records, key='path'):
    failures = []
    for record in records:
        file_path = ROOT / record[key]
        if not file_path.is_file():
            failures.append(f'MISSING {record[key]}')
            continue
        raw = file_path.read_bytes()
        actual = hashlib.sha256(raw).hexdigest()
        if actual != record['sha256']:
            failures.append(f'HASH_MISMATCH {record[key]} expected={record["sha256"]} actual={actual}')
        if len(raw) != record['bytes']:
            failures.append(f'SIZE_MISMATCH {record[key]} expected={record["bytes"]} actual={len(raw)}')
    return failures

def main():
    drive = json.loads((ROOT / 'SOURCE-MANIFEST.json').read_text())
    local = json.loads((ROOT / 'LOCAL-EVIDENCE-MANIFEST.json').read_text())
    failures = check_manifest(ROOT / 'SOURCE-MANIFEST.json', drive['sources'])
    failures += check_manifest(ROOT / 'LOCAL-EVIDENCE-MANIFEST.json', local['files'])
    failures += check_manifest(ROOT / 'SOURCE-MANIFEST.json', drive.get('inventory_receipts', []))
    failures += check_manifest(ROOT / 'SOURCE-MANIFEST.json', drive.get('route_review_receipts', []))
    if failures:
        print('\n'.join(failures))
        return 1
    inv = len(drive.get("inventory_receipts", []))
    route = len(drive.get("route_review_receipts", []))
    print(f'OK: {len(drive["sources"])} Drive response snapshots, {inv} inventory receipts, {route} route-review receipts, and {len(local["files"])} local evidence files match SHA-256 and byte count.')
    print('Scope note: validates local captured representations only; it does not refresh or query Drive.')
    return 0

if __name__ == '__main__':
    sys.exit(main())
