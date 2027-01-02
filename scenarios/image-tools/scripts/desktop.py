"""Build an unsigned, private Tarazed package in new, isolated staging."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import zipfile

SCENARIO = Path(__file__).resolve().parents[1]
REPO = SCENARIO.parents[1]
OWNER = REPO / 'scenarios/scenario-to-desktop/api'
TARGETS = {'win': ['windows-amd64'], 'mac': ['darwin-amd64', 'darwin-arm64'], 'linux': ['linux-amd64']}


def run(cwd, *command, **env):
    subprocess.run(command, cwd=cwd, check=True, env=os.environ | env)


def write(path, data):
    path.write_text(json.dumps(data, indent=2) + '\n')


def digest(path):
    with path.open('rb') as data:
        return hashlib.file_digest(data, 'sha256').hexdigest()


def service(kind, targets):
    api = kind == 'api'
    binaries = {}
    for target in targets:
        extension = '.exe' if target.startswith('windows-') else ''
        path = f'bin/{target}/image-tools-api{extension}' if api else 'ui/dist/index.html'
        binaries[target.replace('amd64', 'x64')] = {'path': path}
    return {
        'id': kind, 'type': 'api-binary' if api else 'ui-bundle', 'critical': True,
        'log_dir': f'logs/{kind}', 'binaries': binaries,
        'ports': {'requested': [{'name': kind, 'env_var': kind.upper() + '_PORT',
                                 'range': {'min': 27000, 'max': 31999}}]},
        'health': {'type': 'http', 'path': '/health', 'port_name': kind,
                   'interval_ms': 1000, 'timeout_ms': 20000, 'retries': 5},
        'readiness': {'type': 'health_success', 'port_name': kind, 'timeout_ms': 30000},
    }


def stage(root, targets):
    # The Go module and Vite use relative imports to repository packages.
    # The owner compiler derives the standalone runtime-home snapshot from
    # the release contract. Include its root markers, never operator settings.
    contract = REPO / '.vrooli/repo-contract.json'
    (root / '.vrooli').mkdir()
    shutil.copy(contract, root / '.vrooli')
    markers = json.loads(contract.read_text())['root']['markers']
    for entry in markers['required_dirs'] + markers['required_files'] + ['go.sum']:
        if entry in ['.vrooli', 'scenarios']:
            continue
        (root / entry).symlink_to(REPO / entry)
    app = root / 'scenarios/image-tools'
    api = app / 'api'
    ui = app / 'ui'
    api.mkdir(parents=True)
    (app / '.vrooli').mkdir()
    shutil.copy(REPO / 'LICENSE', app)
    for entry in ['go.mod', 'go.sum', '*.go']:
        for path in (SCENARIO / 'api').glob(entry):
            if not path.name.endswith('_test.go'):
                shutil.copy(path, api)
    for entry in ['handlers', 'internal']:
        shutil.copytree(SCENARIO / 'api' / entry, api / entry, ignore=shutil.ignore_patterns(
            '*_test.go', 'test_*.py', '__pycache__', 'face_swap.py', 'testdata'))
    shutil.copytree(SCENARIO / 'ui', ui, ignore=shutil.ignore_patterns(
        'node_modules', 'dist', 'coverage', '.env*', '.vrooli-*'))
    (ui / 'node_modules').symlink_to(SCENARIO / 'ui/node_modules')
    catalog = root / 'catalog'
    run(SCENARIO / 'api', 'go', 'run', './cmd/desktop-catalog', str(catalog))
    if (catalog / 'desktop.json').exists():
        shutil.copy(catalog / 'desktop.json', api / 'internal/entitlement')
    for part, name in [('capability', 'manifests.seed.json'), ('models', 'registry.seed.json'),
                       ('adapters', 'adapters.seed.json'), ('verdicts', 'evidence.seed.json'),
                       ('ai', 'techniques.generated.go')]:
        shutil.copy(catalog / name, api / 'internal' / part / name)
    shutil.copy(catalog / 'tools.generated.ts', ui / 'src/api')
    run(ui, 'pnpm', 'exec', 'vite', 'build')
    name = json.loads((ui / 'public/public/site.webmanifest').read_text())['name']
    shutil.copy(ui / 'public/public/manifest-icon-512.maskable.png', ui / 'public/public/icon-512.png')
    meta = json.loads((SCENARIO / '.vrooli/service.json').read_text())
    meta['service'].update(displayName=name, license='AGPL-3.0-only')
    write(app / '.vrooli/service.json', meta)
    api_service, renderer = (service(kind, targets) for kind in ['api', 'ui'])
    api_service.update(build={'type': 'go', 'source_dir': 'api', 'entry_point': '.'},
                       env={'API_PORT': '${api.api}', 'UI_PORT': '${ui.ui}',
                            'VROOLI_AUTH_MODE': 'personal_local', 'IMAGE_TOOLS_MODEL_AUTO_ACQUIRE': 'off'})
    renderer.update(dist_root='ui/dist', assets=[
        {'path': str(path.relative_to(app)), 'sha256': digest(path),
         'size_bytes': path.stat().st_size}
        for path in sorted((ui / 'dist').rglob('*')) if path.is_file()])
    write(app / 'bundle.json', {
        'schema_version': 'v0.1', 'target': 'desktop',
        'app': {'name': name, 'version': meta['service']['version'], 'scenario': 'image-tools'},
        'ipc': {'mode': 'loopback-http', 'host': '127.0.0.1', 'port': 0,
                'auth_token_path': 'runtime/auth_token'},
        'telemetry': {'file': 'telemetry/deployment-telemetry.jsonl'},
        'catalog_requirements': ['catalog/scenarios/image-tools'],
        'ports': {'default_range': {'min': 27000, 'max': 31999}},
        'services': [api_service, renderer],
    })
    return app


def unpack(artifact, out):
    if artifact.suffix == '.AppImage':
        subprocess.run([artifact, '--appimage-extract', 'resources/bundle/*'], cwd=out, check=True, stdout=subprocess.DEVNULL)
        return out / 'squashfs-root/resources/bundle'
    if artifact.suffix == '.zip':
        with zipfile.ZipFile(artifact) as archive:
            prefix = 'Tarazed.app/Contents/Resources/bundle/'
            archive.extractall(out, [name for name in archive.namelist() if name.startswith(prefix)])
        return out / prefix
    run(out, '7z', 'x', '-bso0', artifact, '$PLUGINSDIR/app-64.7z')
    run(out, '7z', 'x', '-bso0', '$PLUGINSDIR/app-64.7z', 'resources/bundle')
    return out / 'resources/bundle'


def verify(app, target, output):
    electron = app / 'platforms/electron'
    package = json.loads((electron / 'package.json').read_text())
    if (package['build']['productName'] != 'Tarazed' or package['build']['publish']
            or package['license'] != 'AGPL-3.0-only'
            or digest(electron / 'assets/license.txt') != digest(REPO / 'LICENSE')):
        raise ValueError('Unexpected branding, license or publish settings')
    pattern = {'windows': '*.exe', 'darwin': '*.zip', 'linux': '*.AppImage'}[target.split('-')[0]]
    artifact, = (electron / 'dist-electron').glob(pattern)
    with tempfile.TemporaryDirectory(prefix='tarazed-verify-') as tmp:
        bundle = unpack(artifact, Path(tmp))
        original = electron / 'bundle'
        for part in [original / 'bundle.json', original / 'catalog/scenarios/image-tools/.vrooli/service.json',
                     *original.glob('bin/**/*'), *original.glob('runtime/**/*')]:
            if part.is_file() and digest(part) != digest(bundle / part.relative_to(original)):
                raise ValueError(f'Packaged service differs from staged {part}')
        manifest = json.loads((bundle / 'bundle.json').read_text())
        api, renderer = manifest['services']
        if renderer['health']['path'] != '/health':
            raise ValueError('Reserve the desktop root for the renderer')
        binary = bundle / api['binaries'][target.replace('amd64', 'x64')]['path']
        exe = binary.read_bytes()
        catalog = app.parents[1] / 'catalog'
        for name in ('registry', 'manifests', 'adapters', 'evidence'):
            seed = catalog / (name + '.seed.json')
            if seed.read_bytes() not in exe:
                raise ValueError(f'Projected {seed.name} missing from packaged API')
        config = catalog / 'desktop.json'
        if config.exists() and config.read_bytes() not in exe:
            raise ValueError('Public license configuration missing from packaged API')
        for asset in renderer['assets']:
            path = bundle / asset['path']
            if digest(path) != asset['sha256'] or (path.suffix == '.js' and b'face_swap' in path.read_bytes()):
                raise ValueError(f'Unexpected renderer asset {path}')
        if artifact.suffix == '.AppImage':
            probe = Path(tmp) / 'probe'
            run(SCENARIO / 'api', 'go', 'test', '-c', '-tags=image_tools_contract', '-o', probe, '.')
            run(OWNER, 'go', 'test', '-count=1', '-tags=desktop_integration', '-timeout=3m',
                '-run', '^TestIsolatedDesktopJourney$', '-v', '.', DESKTOP_TEST_PROBE=str(probe),
                DESKTOP_TEST_MANIFEST=str(bundle / 'bundle.json'))
    output.mkdir(exist_ok=True)
    dest = output / artifact.name
    shutil.copy2(artifact, dest)
    sha256 = digest(dest)
    (output / 'SHA256SUMS').write_text(f'{sha256}  {dest.name}\n')
    print(f'Checked {target} installer {dest} sha256:{sha256}', flush=True)
    if dest.suffix == '.AppImage':
        with tempfile.TemporaryDirectory(prefix='tarazed-test-') as home:
            run(output, 'scenario-to-desktop', 'validate-artifact', '--artifact', dest,
                '--artifact-digest', f'sha256:{sha256}', '--scenario', 'image-tools', '--profile', 'normal',
                '--journey', 'bundled.private.v1', '--evidence-output', output / 'launch.tar.gz',
                HOME=home, XDG_RUNTIME_DIR=home, XDG_DATA_HOME=home + '/share', XDG_CACHE_HOME=home + '/cache',
                XDG_CONFIG_HOME=home + '/config', XDG_STATE_HOME=home + '/state')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('platform', choices=TARGETS)
    args = parser.parse_args()
    run(SCENARIO, 'scenario-to-desktop', 'prerequisites', '--platform', args.platform)
    run(OWNER.parent / 'templates/build-tools', 'npm', 'run', 'build')
    output = Path(tempfile.mkdtemp(prefix='tarazed-installers-'))
    print(f'Private artifacts under {output}', flush=True)
    for target in TARGETS[args.platform]:
        with tempfile.TemporaryDirectory(prefix='tarazed-desktop-') as tmp:
            build(Path(tmp), target, output / target)


def build(root, target, output):
    app = stage(root, [target])
    wine = {'WINEPREFIX': str(root / 'wine'), 'WINEDLLOVERRIDES': 'winemenubuilder.exe=d;mscoree,mshtml='}
    if target.startswith('windows') and sys.platform == 'linux':
        # Initialize the fresh prefix without Wine's optional Mono or Gecko installers.
        run(root, 'wine', 'wineboot', '--init', **wine)
    run(OWNER, 'go', 'test', '-count=1', '-tags=desktop_integration', '-timeout=25m',
        '-run', '^TestIsolatedDesktopBuild$', '-v', '.',
        DESKTOP_TEST_APP=str(app), DESKTOP_TEST_TARGETS=target,
        CSC_IDENTITY_AUTO_DISCOVERY='false', SKIP_DESKTOP_DEPENDENCY_INSTALL='1', **wine)
    verify(app, target, output)


if __name__ == '__main__':
    main()
