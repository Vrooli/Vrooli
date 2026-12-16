"""Use the current agent's managed browser to exercise a disposable local app."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import subprocess
import threading


class App(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(b"""<title>Ready</title><input id="draft">
            <button onclick="document.title=document.querySelector('#draft').value">Apply</button>
            <div contenteditable="true" role="textbox" aria-label="Reply"
                oninput="document.title=this.textContent"><p><br></p></div>""")

    def log_message(self, *args):
        pass


def browser(*args, task=None):
    result = subprocess.run(
        ["vrooli", "browser", *args], text=True, check=True, stdout=subprocess.PIPE,
        input=json.dumps(task) if task else "", timeout=60,
    )
    return json.loads(result.stdout) if result.stdout.strip() else {}


def check():
    if browser("capabilities", "--json").get("granted_backend") != "managed":
        raise RuntimeError("Run from a managed browser agent. No browser was opened.")
    with ThreadingHTTPServer(("127.0.0.1", 0), App) as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            url = f"http://localhost:{server.server_port}/"
            session = browser("open", "--start-url", url, "--required", "observe,control")["session_id"]
            try:
                before = browser("observe", session)
                if before.get("url") != url or before.get("title") != "Ready":
                    raise RuntimeError("Managed browser did not reach the local fixture")
                browser("task", session, task={"operation": "fill", "selector": "#draft", "value": "Applied"})
                browser("task", session, task={"operation": "click", "selector": "button"})
                if browser("observe", session).get("title") != "Applied":
                    raise RuntimeError("Expected the typed value to become the document title")
                field = {"field": "Reply", "origin": url.rstrip("/")}
                browser("task", session, task={**field, "operation": "focus_field"})
                browser("task", session, task={**field, "operation": "dictate", "value": "Draft only"})
                if browser("observe", session).get("title") != "Draft only":
                    raise RuntimeError("Rich editor did not receive the dictated text")
            finally:
                browser("close", session)
        finally:
            server.shutdown()
    print("Managed browser opened, observed, filled, clicked, dictated, verified and closed.")


if __name__ == "__main__":
    check()
