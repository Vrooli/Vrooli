"""Regenerate from a reviewed Git revision. Only provider facts enter discovery."""
import hashlib
import json
import re
import sys
from datetime import date
from pathlib import Path
from urllib.parse import urlsplit
from snapshot_manifest import record_snapshot

revision, source = sys.argv[1:]
if not re.fullmatch('[a-f0-9]{40}', revision):
    raise ValueError('expected full revision')
raw = Path(source).read_bytes()
rows = []
seen = set()
for item in json.loads(raw):
    slug = item['id']
    if slug in seen or not re.fullmatch('[a-z0-9-]+', slug):
        raise ValueError(slug)
    seen.add(slug)
    site = urlsplit(item['website'])
    if site.scheme != 'https' or not re.fullmatch('[a-zA-Z0-9.-]+', site.netloc):
        raise ValueError(slug)
    if item['tier'] not in ('trial', 'permanent', 'renewable'):
        raise ValueError(slug)
    if any(not isinstance(item[key], bool)
           for key in ('openai_compatible', 'card', 'phone')):
        raise ValueError(slug)
    if date.fromisoformat(item['verified']).isoformat() != item['verified']:
        raise ValueError(slug)
    if not isinstance(item['flags'], list) or not all(
            re.fullmatch('[a-z0-9-]+', flag) for flag in item['flags']):
        raise ValueError(slug)
    if not item['name'].isprintable() or not 1 <= len(item['name']) <= 128:
        raise ValueError(slug)
    rows.append(dict(id=slug, name=item['name'], url='https://' + site.netloc,
                     offer=item['tier'], warnings=item['flags'],
                     compatible=item['openai_compatible'], card=item['card'],
                     phone=item['phone'], verified=item['verified']))
if not rows:
    raise ValueError('empty source')
snapshot = dict(revision=revision, sha256=hashlib.sha256(raw).hexdigest(), providers=rows)
Path(__file__).with_name('community.json').write_text(json.dumps(snapshot, indent=2) + '\n')
record_snapshot(Path(__file__).with_name('community.json'))
