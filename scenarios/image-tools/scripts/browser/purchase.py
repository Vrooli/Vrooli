"""Run journey 12 across fresh desktop sandboxes, without live commerce."""
from contextlib import contextmanager
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import ssl
import subprocess
from tempfile import TemporaryDirectory
from threading import Thread

APP = Path(__file__).resolve().parents[2]
SHOP = APP.parent / "landing-page-business-suite" / "api"


@contextmanager
def public_catalog(root, exports):
    # Exercise the generated Connect client with the shop test's actual
    # response. Trust this disposable server only in the sandbox process.
    cert, key = root / "local.crt", root / "local.key"
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                    "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost",
                    "-keyout", str(key), "-out", str(cert)], check=True, stderr=subprocess.PIPE)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(cert, key)
    calls = []

    class Catalog(BaseHTTPRequestHandler):
        def do_POST(self):
            calls.append(self.path)
            if (self.path != "/landing_page_business_suite.v1.PricingService/GetPricing"
                    or self.headers.get("Authorization") or self.headers.get("Cookie")
                    or int(self.headers.get("Content-Length", "0"))):
                self.send_error(400)
                return
            self.send_response(200)
            self.send_header("Content-Type", "application/proto")
            self.end_headers()
            self.wfile.write((exports / "catalog").read_bytes())

    with ThreadingHTTPServer(("127.0.0.1", 0), Catalog) as server:
        server.socket = tls.wrap_socket(server.socket, server_side=True)
        thread = Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield f"https://localhost:{server.server_port}", str(cert)
        finally:
            server.shutdown()
            thread.join()
    assert len(calls) == 2, "Only the two explicit price checks should contact the shop"


def run_desktops(root, env, exports, shop_ui):
    config = root / "desktop.json"
    overlay = root / "overlay.json"
    target = APP / "api" / "internal" / "entitlement" / "desktop.json"
    overlay.write_text(json.dumps({"Replace": {str(target): str(config)}}))
    proof = os.environ.get("IMAGE_TOOLS_STUDIO_PROOF")
    env.update(GOFLAGS=f"-overlay={overlay}", IMAGE_TOOLS_TEST_LICENSES=str(exports),
               IMAGE_TOOLS_TEST_SHOP_UI=str(shop_ui), IMAGE_TOOLS_TEST_SCRIPT="../scripts/browser/household.py",
               IMAGE_TOOLS_MODEL_AUTO_ACQUIRE="false", UV_OFFLINE="1",
               HTTP_PROXY="http://127.0.0.1:1", HTTPS_PROXY="http://127.0.0.1:1",
               NO_PROXY="localhost,127.0.0.1")

    def machine(number):
        env["IMAGE_TOOLS_TEST_MOVED"] = str(number - 1)
        if proof:
            out = Path(proof).resolve() / f"machine-{number}"
            out.mkdir(parents=True, exist_ok=True)
            env["IMAGE_TOOLS_STUDIO_PROOF"] = str(out)
        subprocess.run(["make", "browser-test"], cwd=APP, env=env, check=True)

    with public_catalog(root, exports) as (origin, cert):
        env.update(SSL_CERT_FILE=cert, IMAGE_TOOLS_TEST_SHOP=origin)
        config.write_text(json.dumps({
            "release": datetime.now(timezone.utc).isoformat(),
            "jwks": json.loads((exports / "jwks").read_text()),
            "shop_origin": origin,
        }))
        machine(1)
    # The second household computer cannot reach the merchant.
    machine(2)


def exercise(root):
    exports, shop_ui = root / "exports", root / "shop"
    env = dict(os.environ, VROOLI_HOME=str(root / "home"), TEST_DATABASE_URL="", DATABASE_URL="",
               TESTCONTAINERS_DISABLED="false", PYTHONDONTWRITEBYTECODE="1")
    subprocess.run(["go", "test", "-count=1", "-timeout=220s", "-v",
                    "-run=^TestHouseholdPurchasePortableLicenseAndRefund$", ".",
                    "-args", f"-household-test-export={exports}"], cwd=SHOP, env=env, check=True)
    for ui, out in ((SHOP.parent / "ui", shop_ui), (APP / "ui", root / "studio")):
        subprocess.run(["pnpm", "exec", "vite", "build", "--outDir", str(out)], cwd=ui, env=env, check=True)
    env["IMAGE_TOOLS_TEST_BUNDLE"] = str(root / "studio")
    run_desktops(root, env, exports, shop_ui)


if __name__ == "__main__":
    with TemporaryDirectory() as scratch:
        exercise(Path(scratch))
