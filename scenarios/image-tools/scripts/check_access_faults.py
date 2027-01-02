"""Plant one access regression at a time in a temporary Go or Vite overlay."""

from __future__ import annotations

import json
import subprocess
import tempfile
from pathlib import Path

SCENARIO = Path(__file__).resolve().parents[1]
API = SCENARIO / "api"
UI = SCENARIO / "ui"

# A build issue cannot count as a caught regression. Require the named test's
# own failure after first observing the same test pass on the real sources.
FAULTS = [
    ("access/access.go", "if g.mode == Home {", "if true {",
     "TestSharedModesRequireVerifiedPrincipalAndCapability"),
    ("access/guest.go", "if locked {", "if locked && false {",
     "TestGuestViewSurvivesRefreshAndCannotBeResetOrBypassed"),
    ("library/owner.go", "p.Source == identity.SourceUIFailOpen", "p.Source == identity.SourcePersonalLocal",
     "TestHomeBrowserAndTunnelOpenSameLibrary"),
    ("storage/storage.go", 'if owner == "" || owner == access.LocalOwner {', "if true {",
     "TestOwnerPartitionsEveryBlobKey"),
    ("jobs/manager.go", "access.Owner(entry.routeValues) != access.Owner(ctx) || ", "",
     "TestReadJobsScopedInMemoryAndOnDisk"),
    ("jobs/store.go", "id=? AND owner_key=? AND test_mode=?", "id=? AND ? IS NOT NULL AND test_mode=?",
     "TestReadJobsScopedInMemoryAndOnDisk"),
    ("sceneprep/repository.go", "prepared_photograph WHERE owner_key=? AND id=?",
     "prepared_photograph WHERE ? IS NOT NULL AND id=?", "TestPreparedPhotoAndReviewBelongToOneOwner"),
]


def run(folder: Path, argv: list[str], fault: str | None = None) -> None:
    result = subprocess.run(argv, cwd=folder, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                            timeout=180, text=True)
    if fault and result.returncode and fault in result.stdout:
        return
    if not fault and not result.returncode:
        return
    raise RuntimeError(f"unexpected outcome for {argv}: {result.stdout[-1600:]}")


def main() -> None:
    with tempfile.TemporaryDirectory() as scratch:
        tmp = Path(scratch)
        cmd = ["pnpm", "exec", "vitest", "run", "scripts/home-binding.test.mjs"]
        run(UI, cmd)
        # The listen spy checks the address before opening a socket.
        config = tmp / "vite.config.mjs"
        config.write_text("""
export default {
  plugins: [{
    name: "remove-home-address",
    enforce: "pre",
    transform(code, id) {
      if (id.endsWith("/ui/server.js")) {
        return code.replace("listenHost: shared ? '0.0.0.0' : '127.0.0.1',", "");
      }
    }
  }],
};
""")
        run(UI, [*cmd, "--config", str(config)], "Home relay must stay on loopback")
        print("Caught missing loopback binding in ui/server.js", flush=True)

        for name, before, after, test in FAULTS:
            target = API / "internal" / name
            source = target.read_text()
            if before not in source:
                raise ValueError(f"fault no longer matches {target}")
            replacement = tmp / target.name
            replacement.write_text(source.replace(before, after, 1))
            overlay = tmp / "overlay.json"
            overlay.write_text(json.dumps({"Replace": {str(target): str(replacement)}}))
            cmd = ["go", "test", "-count=1", "-timeout=90s", "-run", f"^{test}$", "-v"]
            package = "./" + str(target.parent.relative_to(API))
            run(API, [*cmd, package])
            run(API, [*cmd, "-overlay", str(overlay), package], f"--- FAIL: {test}")
            print(f"Caught {name} regression with {test}", flush=True)


if __name__ == "__main__":
    main()
