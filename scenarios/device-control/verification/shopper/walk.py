"""Offline fixture. Only the Device Control guest init may invoke this script."""

import base64
import hashlib
import io
import json
import os
import ssl
import subprocess
import threading
import time
import urllib.request
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import websocket
from PIL import ImageGrab

if (
    os.getuid() != 1001
    or os.listdir("/sys/class/net") != ["lo"]
    or not Path("/previous").exists()
):
    raise RuntimeError("requires the disposable Device Control guest")

home = Path.home()
os.chdir(home)
source = Path("/opt/shop")
expected = {
    name: digest
    for digest, name in (
        line.split() for line in (source / "SHA256SUMS").read_text().splitlines()
    )
}


def capture(name):
    image = ImageGrab.grab()
    buf = io.BytesIO()
    image.save(buf, format="PNG")
    with open("/dev/ttyS1", "wb") as sink:
        sink.write(name.encode() + b" " + base64.b64encode(buf.getvalue()) + b"\n")
    print("capture", name, hashlib.sha256(buf.getvalue()).hexdigest())


def wait_for(fn, timeout=30):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            found = fn()
            if found:
                return found
        except (OSError, IndexError):
            pass
        time.sleep(0.5)
    raise TimeoutError(fn)


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


class Page:
    def __init__(self, port):
        def pages():
            with urllib.request.urlopen(
                f"http://127.0.0.1:{port}/json", timeout=2
            ) as response:
                return [
                    p
                    for p in json.load(response)
                    if p["type"] == "page" and p["url"].startswith("http://127.0.0.1:")
                ]

        self.channel = websocket.create_connection(
            wait_for(pages)[0]["webSocketDebuggerUrl"], suppress_origin=True, timeout=8
        )
        self.index = 0

    def invoke(self, method, **params):
        self.index += 1
        self.channel.send(
            json.dumps({"method": method, "params": params, "id": self.index})
        )
        while True:
            reply = json.loads(self.channel.recv())
            if reply.get("id") == self.index:
                return reply["result"]

    def evaluate(self, expression):
        return self.invoke(
            "Runtime.evaluate",
            expression=expression,
            returnByValue=True,
            awaitPromise=True,
        )["result"].get("value")

    def text(self):
        return self.evaluate("document.body.innerText")


# A closed, loopback-only order ledger. No payment provider, account or card.
ready = threading.Event()


class Shop(SimpleHTTPRequestHandler):
    state = "Available"

    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=source, **kwargs)

    def do_POST(self):
        if self.path == "/order" and Shop.state == "Available":
            Shop.state = "Test receipt 0001 · Active"
        elif self.path == "/cancel" and "Active" in Shop.state:
            Shop.state = "Test receipt 0001 · Cancelled and refunded"
        else:
            return self.send_error(409)
        self.send_response(303)
        self.send_header("Location", "/")
        self.end_headers()

    def do_GET(self):
        if self.path.startswith("/api/v1/updates/web-console/stable/"):
            filename = self.path.split("?")[0].split("/")[-1]
            if filename == "latest-linux.yml":
                ready.wait(timeout=40)
                self.path = "/stable-linux.yml"
            elif filename == "Aquila-0.0.3.AppImage":
                self.path = "/" + filename
            else:
                return self.send_error(404)
        if self.path != "/":
            return super().do_GET()
        page = f"""<!doctype html><meta charset="utf-8"><title>Aquila</title>
<style>body{{font:22px sans-serif;margin:6%;color:#141d50}}h1{{font-size:72px}}
button,a{{background:#2138c4;color:white;padding:16px;border:none;border-radius:12px;font-size:20px}}
form{{margin-top:40px}}</style><h1>Aquila</h1>
<p>Terminal for Linux · Test offer · USD 8</p><p>{Shop.state}</p><br>
<a download href="/Aquila-0.0.1.AppImage">Download for Linux</a>
<form action="/order" method="post"><button>Place test order</button></form>
<form action="/cancel" method="post"><button>Cancel and refund</button></form>"""
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.end_headers()
        self.wfile.write(page.encode())


def update_feed():
    # A private test CA exists only inside this disposable guest. The packaged
    # updater still verifies TLS. Only loopback is available on this machine.
    def run(*args):
        subprocess.run(args, check=True, stderr=subprocess.PIPE)

    run(
        "openssl",
        "req",
        "-x509",
        "-newkey",
        "ec",
        "-pkeyopt",
        "ec_paramgen_curve:prime256v1",
        "-nodes",
        "-subj",
        "/CN=Offline Fixture Root",
        "-days",
        "1",
        "-out",
        "ca.pem",
        "-keyout",
        "ca.key",
    )
    run(
        "openssl",
        "req",
        "-newkey",
        "ec",
        "-pkeyopt",
        "ec_paramgen_curve:prime256v1",
        "-nodes",
        "-subj",
        "/CN=vrooli.com",
        "-out",
        "test.csr",
        "-keyout",
        "test.key",
    )
    Path("test.ext").write_text(
        "subjectAltName=DNS:vrooli.com\nextendedKeyUsage=serverAuth\n"
    )
    run(
        "openssl",
        "x509",
        "-req",
        "-in",
        "test.csr",
        "-CA",
        "ca.pem",
        "-CAkey",
        "ca.key",
        "-CAcreateserial",
        "-days",
        "1",
        "-out",
        "test.pem",
        "-extfile",
        "test.ext",
    )
    Path("ca.key").unlink()
    db = home / ".pki/nssdb"
    db.mkdir(parents=True, exist_ok=True)
    run("certutil", "-N", "-d", "sql:" + str(db), "--empty-password")
    run(
        "certutil",
        "-A",
        "-d",
        "sql:" + str(db),
        "-n",
        "Fixture",
        "-t",
        "C,,",
        "-i",
        "ca.pem",
    )
    server = ThreadingHTTPServer(("127.0.0.1", 443), Shop)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain("test.pem", "test.key")
    Path("test.key").unlink()
    server.socket = tls.wrap_socket(server.socket, server_side=True)
    threading.Thread(target=server.serve_forever, daemon=True).start()


def start():
    update_feed()
    server = ThreadingHTTPServer(("127.0.0.1", 8080), Shop)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    browser = subprocess.Popen(
        [
            "/opt/chromium/chrome",
            "--no-first-run",
            "--no-default-browser-check",
            "--disable-background-networking",
            "--disable-gpu",
            "--remote-debugging-port=9222",
            "--user-data-dir=/home/shopper/chrome",
            "--window-size=1280,800",
            "http://127.0.0.1:8080/",
        ]
    )
    page = Page(9222)
    wait_for(lambda: "USD 8" in (page.text() or ""))
    capture("finds")
    folder = home / "Downloads"
    folder.mkdir(exist_ok=True)
    path = folder / "Aquila-0.0.1.AppImage"
    page.invoke(
        "Browser.setDownloadBehavior", behavior="allow", downloadPath=str(folder)
    )
    page.evaluate('document.querySelector("a").click()')
    wait_for(path.is_file, 60)
    assert digest(path) == expected[path.name]
    print("observed download", path, expected[path.name])
    capture("gets")
    path.chmod(0o755)
    app = subprocess.Popen(
        [path, "--remote-debugging-port=9223"],
        env={**os.environ, "VROOLI_DESKTOP_UPDATE_APPLY_TEST": "1"},
    )
    app_page = Page(9223)
    wait_for(lambda: "New session" in (app_page.text() or ""))
    assert "Aquila" in app_page.text()
    print("observed launch", app_page.evaluate("window.desktopAPI.system.info()"))
    time.sleep(0.5)
    capture("opens")

    def click(label):
        expr = f'[...document.querySelectorAll("button")].find(b => b.innerText.trim()==={json.dumps(label)})?.click()'
        app_page.evaluate(expr)
        time.sleep(0.8)

    click("Dismiss")
    click("New session")
    click("Shell")
    click("Launch")
    time.sleep(2)
    print("shell view", app_page.text()[:600])
    wait_for(
        lambda: app_page.evaluate('!!document.querySelector(".xterm-helper-textarea")')
    )
    app_page.evaluate('document.querySelector(".xterm-helper-textarea")?.focus()')
    wait_for(
        lambda: app_page.evaluate(
            'document.activeElement.classList.contains("xterm-helper-textarea")'
        )
    )
    app_page.invoke(
        "Input.insertText",
        text="echo AQUILA-SAVED > /home/shopper/note && cat /home/shopper/note",
    )
    app_page.invoke(
        "Input.dispatchKeyEvent",
        type="keyDown",
        key="Enter",
        code="Enter",
        windowsVirtualKeyCode=13,
        text="\r",
    )
    app_page.invoke(
        "Input.dispatchKeyEvent",
        type="keyUp",
        key="Enter",
        code="Enter",
        windowsVirtualKeyCode=13,
    )
    time.sleep(1)
    note = home / "note"
    wait_for(lambda: note.is_file() and note.read_text().strip() == "AQUILA-SAVED")
    print("observed terminal file", note.read_text().strip())
    time.sleep(0.5)
    capture("session")
    page.invoke("Page.bringToFront")
    page.evaluate("document.forms[0].requestSubmit()")
    wait_for(lambda: "Active" in (page.text() or ""))
    print("observed fixture order", Shop.state)
    capture("pays")
    app_page.invoke("Page.bringToFront")
    app_page.evaluate(
        "window.desktop.storage.writeFile('journey-note.txt', 'My saved desktop note')"
    )
    read_note = "window.desktop.storage.readTextFile('journey-note.txt')"
    assert app_page.evaluate(read_note) == "My saved desktop note"
    print("observed saved desktop note")
    ready.set()
    app.wait(timeout=100)
    assert digest(path) == expected["Aquila-0.0.3.AppImage"]
    print("observed installed file", digest(path))
    try:
        successor = Page(9223)
        print("observed automatic restart")
    except TimeoutError:
        print("observed no automatic restart, opening the installed successor manually")
        subprocess.Popen([path, "--remote-debugging-port=9223"])
        successor = Page(9223)
    wait_for(lambda: successor.evaluate("!!window.desktop"))
    info = successor.evaluate("window.desktopAPI.system.info()")
    assert info["version"] == "0.0.3"
    print("observed app info", info)
    assert successor.evaluate(read_note) == "My saved desktop note"
    print("observed desktop note after update", successor.evaluate(read_note))
    time.sleep(2)
    assert note.read_text().strip() == "AQUILA-SAVED"
    print(
        "observed saved data",
        note.exists() and note.read_text().strip() == "AQUILA-SAVED",
    )
    capture("updates")
    page.invoke("Page.bringToFront")
    page.evaluate("document.forms[1].requestSubmit()")
    wait_for(lambda: "Cancelled and refunded" in (page.text() or ""))
    print("observed fixture cancellation", Shop.state)
    successor.channel.send(json.dumps({"id": 1000, "method": "Browser.close"}))

    def exited():
        try:
            urllib.request.urlopen("http://127.0.0.1:9223/json", timeout=1)
            return False
        except OSError:
            return True

    wait_for(exited)
    path.unlink()
    assert not list(folder.glob("*.AppImage"))
    print("observed removal complete")
    capture("leaves")
    browser.terminate()
    app.terminate()


start()
