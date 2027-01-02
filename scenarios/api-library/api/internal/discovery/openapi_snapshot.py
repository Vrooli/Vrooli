"""Project the APIs.guru list into searchable facts. No specs are executed."""
import hashlib
import json
import re
import sys
from pathlib import Path
from snapshot_manifest import record_snapshot

raw = Path(sys.argv[1]).read_bytes()
records = []
for slug, api in sorted(json.loads(raw).items()):
    version = api['versions'][api['preferred']]
    info = version['info']
    title = ' '.join((info.get('title') or slug).split())
    categories = info.get('x-apisguru-categories') or []
    if isinstance(categories, str):
        categories = [categories]
    if not all(re.fullmatch('[a-z_]+', category) for category in categories):
        raise ValueError(slug)
    link = version['swaggerUrl']
    if not link.startswith('https://api.apis.guru/v2/specs/'):
        raise ValueError(slug)
    if not all(value.isprintable() and len(value) <= 512 for value in (title, slug, link)):
        raise ValueError(slug)
    tags = ', '.join(category.replace('_', ' ') for category in categories)
    records.append(dict(id=slug, name=title, description=tags, url=link))
if not records:
    raise ValueError('empty source')
digest = hashlib.sha256(raw).hexdigest()
path = Path(__file__).with_name('openapi.json')
with path.open('w') as output:
    output.write('{"sha256": "' + digest + '", "providers": [\n')
    output.write(',\n'.join(json.dumps(row) for row in records))
    output.write('\n]}\n')
record_snapshot(path)
