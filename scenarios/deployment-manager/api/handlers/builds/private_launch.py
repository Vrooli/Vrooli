"""Offline Web Console checks shared by the operator action and qualification test."""
import json
import os
from pathlib import Path
import subprocess
import sys


def sandbox(image, journeys, root):
    console = root / "scenarios/web-console"
    args = ["bwrap", "--unshare-all", "--die-with-parent", "--new-session",
            "--clearenv", "--setenv", "PATH", "/usr/bin:/bin",
            "--setenv", "HOME", "/tmp/home", "--setenv", "LANG", "C.UTF-8",
            "--tmpfs", "/tmp", "--dir", "/tmp/home", "--chdir", "/tmp/home",
            "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/dev/shm",
            "--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin",
            "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
            "--ro-bind", "/etc/fonts", "/etc/fonts",
            "--ro-bind", "/etc/ld.so.cache", "/etc/ld.so.cache",
            "--ro-bind", str(image), "/private.AppImage"]
    for script in ("qualify_desktop.py", "qualify_cloud.py"):
        args.extend(["--ro-bind", str(console / "scripts" / script),
                     "/repo/scenarios/web-console/scripts/" + script])
    # Never mount the host checkout into the packaged application's sandbox.
    if journeys:
        for path in ("packages", "scenarios/react-component-library/library", "scenarios/web-console/ui/src",
                     "scenarios/web-console/ui/scripts", "scenarios/web-console/ui/node_modules",
                     "scenarios/web-console/ui/vite.config.ts", "scenarios/web-console/ui/package.json"):
            args.extend(["--ro-bind", str(root / path), "/repo/" + path])
    script = """
import json, os, sys
from pathlib import Path
if os.readlink('/proc/self/ns/net') == sys.argv[1] or any(
        line.split(':')[0].strip() != 'lo' for line in Path('/proc/net/dev').read_text().splitlines()[2:]):
    raise RuntimeError('Network isolation failed')
sys.path.insert(0, '/repo/scenarios/web-console/scripts')
from qualify_desktop import launch, record_journeys
image = Path('/private.AppImage')
Path('/etc/hosts').write_text('127.0.0.1 localhost')
"""
    if journeys:
        script += """
import subprocess
try:
    record_journeys(Path('/tmp/results'), image, 'journey-qualification')
except subprocess.CalledProcessError as error:
    if error.stdout:
        for case in json.loads(error.stdout)['testResults']:
            if case['status'] != 'passed':
                print(case['name'], case.get('message', '')[:500], file=sys.stderr)
                for item in case.get('assertionResults', []):
                    if item['status'] != 'passed':
                        print(item['title'], str(item['failureMessages'])[:500], file=sys.stderr)
    raise
print(json.dumps(json.loads(Path('/tmp/results/journeys.json').read_text())))
"""
    else:
        script += "print(json.dumps(launch(image)))"
    result = subprocess.run([*args, "python3", "-IB", "-c", script,
                             os.readlink("/proc/self/ns/net")], check=True,
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                            env={"PATH": "/usr/bin:/bin"}, timeout=600)
    return json.loads(result.stdout)


if __name__ == "__main__":
    # Operator requests can only run the isolated launch, never checkout tests.
    version = sandbox(Path(sys.argv[1]), False, Path(sys.argv[2]))
    if version != sys.argv[3]:
        raise ValueError("Unexpected package version")
