"""Run journey 12 twice, each in a fresh desktop sandbox, without live commerce."""
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

APP = Path(__file__).resolve().parents[2]
SHOP = APP.parent / "landing-page-business-suite" / "api"


def exercise(root):
    # Only this run's public verification keys and signed synthetic receipts
    # leave the isolated checkout test. The shop test owns its database.
    exports = root / "exports"
    env = dict(os.environ, VROOLI_HOME=str(root / "home"), TEST_DATABASE_URL="", DATABASE_URL="",
               TESTCONTAINERS_DISABLED="false", PYTHONDONTWRITEBYTECODE="1")
    subprocess.run(["go", "test", "-count=1", "-timeout=220s", "-v",
                    "-run=^TestHouseholdPurchasePortableLicenseAndRefund$", ".",
                    "-args", f"-household-test-export={exports}"], cwd=SHOP, env=env, check=True)
    config = root / "desktop.json"
    config.write_text(json.dumps({
        "release": datetime.now(timezone.utc).isoformat(),
        "jwks": json.loads((exports / "jwks").read_text()),
    }))
    # The test binary uses the same embedded desktop config as the packager.
    # Leave the ordinary home build and its checked-in empty config alone.
    overlay = root / "overlay.json"
    target = APP / "api" / "internal" / "entitlement" / "desktop.json"
    overlay.write_text(json.dumps({"Replace": {str(target): str(config)}}))
    proof = os.environ.get("IMAGE_TOOLS_STUDIO_PROOF")
    env.update(GOFLAGS=f"-overlay={overlay}", IMAGE_TOOLS_TEST_LICENSES=str(exports),
               IMAGE_TOOLS_TEST_SCRIPT="../scripts/browser/household.py",
               IMAGE_TOOLS_MODEL_AUTO_ACQUIRE="false", UV_OFFLINE="1",
               HTTP_PROXY="http://127.0.0.1:1", HTTPS_PROXY="http://127.0.0.1:1",
               NO_PROXY="localhost,127.0.0.1")
    for machine in (1, 2):
        env["IMAGE_TOOLS_TEST_MOVED"] = str(machine - 1)
        if proof:
            out = Path(proof).resolve() / f"machine-{machine}"
            out.mkdir(parents=True, exist_ok=True)
            env["IMAGE_TOOLS_STUDIO_PROOF"] = str(out)
        subprocess.run(["make", "browser-test"], cwd=APP, env=env, check=True)


if __name__ == "__main__":
    with TemporaryDirectory() as scratch:
        exercise(Path(scratch))
