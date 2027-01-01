#!/usr/bin/env python3
"""Repeat the isolated Atlas workspace measurements. Requires Linux user scopes."""

import argparse
import collections
import datetime
import hashlib
import json
import math
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
API = ROOT / 'api'
SCHEMAS = ROOT.parents[1] / 'packages/proto/schemas/tech-tree-designer/v1'
PROFILES = {
    'proposal': ('Proposal', 4, '8G'),
    'repository': ('Workspace', 4, '8G'),
    'large': ('Workspace', 4, '8G'),
    'skew': ('Workspace', 4, '8G'),
    'constrained': ('Workspace', 2, '1G'),
    'degraded': ('Degraded', 4, '8G'),
}


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def timestamp():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def summarize(folder):
    summary = {}
    for path in sorted(folder.glob('run-*.jsonl')):
        cells = collections.defaultdict(list)
        errors = []
        for line in path.read_text().splitlines():
            record = json.loads(line)
            if 'workload' not in record:
                continue
            if not record['ok']:
                errors.append(record)
            cells[record['workload']].append(record['us'])
        by_name = {}
        for key, values in sorted(cells.items()):
            values.sort()
            by_name[key] = {'n': len(values), **{
                f'p{q}ms': values[math.ceil(q * len(values) / 100)-1] / 1000
                for q in (50, 95, 99, 100)
            }}
        summary[path.stem] = {'cells': by_name, 'failedSamples': errors}
    (folder / 'latencies.json').write_text(json.dumps(summary, indent=2) + '\n')


def measure(args, binary, profile):
    workload, cpus, memory = PROFILES[profile]
    dest = args.output.resolve() / profile
    dest.mkdir(parents=True, exist_ok=False)
    mask = sorted(os.sched_getaffinity(0))
    if len(mask) < cpus:
        raise SystemExit(f'{cpus} CPUs required')
    cores = mask[8:8+cpus] if len(mask) >= 8+cpus else mask[:cpus]
    paths = [API/'go.mod', API/'go.sum', ROOT/'docs/internal/PERFORMANCE.md', Path(__file__)]
    for subject in ('atlas', 'review', 'graph', 'artifact'):
        for base in (API/'internal', API/'handlers'):
            paths += [p for p in (base/subject).glob('*') if p.is_file()]
        paths += list((SCHEMAS/subject).glob('*.proto'))
    evidence = {
        'recordedAt': timestamp(), 'workload': workload, 'profile': profile,
        'runs': args.runs, 'trialsPerCell': args.trials, 'cpuAffinity': cores,
        'memoryMax': memory, 'go': subprocess.check_output(['go','version'],text=True).strip(),
        'gitRevision': subprocess.check_output(['git','rev-parse','HEAD'],cwd=API,text=True).strip(),
        'os': platform.platform(), 'binarySha256': digest(binary),
        'sources': {os.path.relpath(p, ROOT): digest(p) for p in sorted(paths)},
        'hardware': subprocess.check_output(['lscpu'],text=True),
        'storage': subprocess.check_output(['findmnt','--target',tempfile.gettempdir(),'-no','SOURCE,FSTYPE'],text=True).strip(),
        'blockDevices': subprocess.check_output(['lsblk','-d','-o','NAME,ROTA,TYPE,SIZE'],text=True),
        'hostMemory': Path('/proc/meminfo').read_text().splitlines()[0],
        'results': [],
    }
    if args.sda is not None:
        evidence['sdaSha256'] = digest(args.sda)
    metadata = dest / 'manifest.json'
    metadata.write_text(json.dumps(evidence,indent=2)+'\n')
    failures = []
    for i in range(1, args.runs+1):
        tag = f'run-{i}'
        cmd = [
            'systemd-run', '--user', '--scope', '--quiet', '-p', f'MemoryMax={memory}',
            '-p', f'CPUQuota={cpus*100}%', 'taskset', '-c', ','.join(map(str,cores)),
            '/usr/bin/time', '-v', '-o', str(dest/f'{tag}.resources'),
            str(binary), '-test.run', f'^Test{workload}Qualification$', '-test.v', '-test.timeout','25m',
        ]
        env = dict(os.environ, GOMAXPROCS=str(cpus), GOMEMLIMIT='768MiB',
                   ATLAS_TRIALS=str(args.trials), ATLAS_PROFILE=profile,
                   ATLAS_RESULTS=str(dest/f'{tag}.jsonl'))
        if args.sda is not None:
            env['ATLAS_SDA']=str(args.sda.resolve())
        print(timestamp(), profile, tag, flush=True)
        with (dest/f'{tag}.log').open('w') as log:
            code = subprocess.run(cmd, cwd=API, env=env, stdout=log, stderr=subprocess.STDOUT).returncode
        trace = dest/f'{tag}.jsonl'
        if code or not trace.exists() or not trace.stat().st_size:
            failures.append(tag)
        evidence['results'].append({'run':tag,'exit':code,'at':timestamp(),
                                    'sha256':digest(trace) if trace.exists() else None})
        metadata.write_text(json.dumps(evidence,indent=2)+'\n')
        summarize(dest)
    return failures


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('profiles', nargs='+', choices=PROFILES)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--runs', type=int, default=3)
    parser.add_argument('--trials', type=int, default=100)
    parser.add_argument('--sda', type=Path)
    args = parser.parse_args()
    if min(args.runs, args.trials) < 1:
        parser.error('runs and trials must be positive')
    if set(args.profiles) & {'repository','degraded'} and not args.sda:
        parser.error('capture scenario-dependency-analyzer graph actual --json and supply --sda')
    for command in ('systemd-run','taskset','go','git'):
        if not shutil.which(command):
            parser.error(f'{command} required')
    errors = {}
    with tempfile.TemporaryDirectory(prefix='atlas-qualification-') as temp:
        binary = Path(temp)/'workspace.test'
        subprocess.run(['go','test','-c','-tags','atlas_qualification','-o',str(binary),'./handlers/atlas'],cwd=API,check=True)
        for profile in args.profiles:
            failed = measure(args,binary,profile)
            if failed:
                errors[profile] = failed
    if errors:
        raise SystemExit(f'Failed trials retained in {args.output}: {errors}')


if __name__ == '__main__':
    main()
