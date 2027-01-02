#!/usr/bin/python3
"""Use the signed-in desktop Chrome profile for owner handoffs."""
import argparse
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import time
import uuid
import re

ROOT = Path(__file__).resolve().parents[1]
HOST = socket.gethostname().split(".")[0]


def config():
    manifest = json.loads((ROOT / "connectors/openrouter/connector.json").read_text())
    setup = manifest["account_setup"]["billing"]
    if (setup["url"] != "https://openrouter.ai/settings/management-keys"
            or setup["permission"] != "billing:write"
            or setup["credential_identity"] != "vrooli/treasury/openrouter-billing"
            or setup["credential_field"] != "value"):
        raise ValueError("Unreviewed billing setup configuration")
    return setup


def desktop_state():
    import gi
    gi.require_version("Atspi", "2.0")
    from gi.repository import Atspi
    # Match the regular profile's browser process, never another Chrome instance.
    lock = Path.home() / ".config/google-chrome/SingletonLock"
    try:
        pid = int(os.readlink(lock).rsplit("-", 1)[1])
        args = Path(f"/proc/{pid}/cmdline").read_bytes().split(b"\0")
    except (OSError, IndexError, ValueError):
        return "closed", None
    if any(flag.startswith((b"--disable-extensions", b"--user-data-dir")) for flag in args):
        return "unsupported-profile", None
    desktop = Atspi.get_desktop(0)
    for i in range(desktop.get_child_count()):
        app = desktop.get_child_at_index(i)
        if not app or app.get_process_id() != pid:
            continue
        for j in range(app.get_child_count()):
            window = app.get_child_at_index(j)
            if not window:
                continue
            title = window.get_name()
            if title.startswith("Management keys | OpenRouter - Google Chrome"):
                return "management-window", pid
            if title.startswith("Sign In | OpenRouter - Google Chrome"):
                return "sign-in", pid
    return "no-visible-tab", pid


def launch(url):
    subprocess.run(["systemd-run", "--user", "--quiet", "--collect",
                    "--property=StandardOutput=null", "--property=StandardError=null",
                    "/usr/bin/google-chrome", "--profile-directory=Default", "--new-window", url],
                   check=True)


def request(setup):
    state, pid = desktop_state()
    if state == "unsupported-profile":
        sys.exit("Chrome is using a nonstandard profile or disabled extensions.")
    if state not in ("sign-in", "management-window"):
        launch(setup["url"])
        for _ in range(40):
            time.sleep(1)
            state, pid = desktop_state()
            if state in ("sign-in", "management-window"):
                break
    if state == "management-window":
        print("Management window visible. Verify the page before creating a key.")
        return
    if state != "sign-in":
        sys.exit("Sign-in window not confirmed. No notification sent.")
    message = (f"On {HOST}, use regular Google Chrome with your password manager. "
               f"Sign in to OpenRouter at {setup['url']}. "
               "Leave the Management keys tab OPEN and reply 'continue' in Codex. "
               "Do not share a password, code or key.")
    subprocess.run(["notification-hub", "notifications", "send", "--title",
                    f"OpenRouter on {HOST} · regular Chrome", "--body", message,
                    "--sensitivity-label", "private", "--idempotency-key",
                    f"openrouter-owner-login-{pid}", "--json"], check=True)


BIN = Path.home() / ".vrooli/bin"


def credential_command(setup, verb):
    return [str(BIN / "vrooli"), "--json", "credentials", verb,
            "--identity", setup["credential_identity"], "--field", setup["credential_field"]]


def configured(setup):
    result = subprocess.run(credential_command(setup, "status"), capture_output=True,
                            timeout=60, check=True)
    status = json.loads(result.stdout)
    if (status.get("identity") != setup["credential_identity"]
            or status.get("field") != setup["credential_field"]
            or status.get("provider_state") != "available"
            or status.get("provider") != "encrypted-file"
            or type(status.get("configured")) is not bool):
        raise ValueError("Cannot confirm encrypted credential storage")
    return status["configured"]


def save_billing(setup, key):
    if not (key.startswith(b"sk-or-") and 24 <= len(key) <= 4096
            and all(32 < b < 127 for b in key)):
        return "Invalid OpenRouter key format. Nothing saved."
    if configured(setup):
        return "A billing key already exists. Nothing replaced."
    subprocess.run(credential_command(setup, "provision"), input=key,
                   capture_output=True, check=True, timeout=60)
    if not configured(setup):
        return "Unable to confirm storage. Keep your key until verified."
    order = str(uuid.uuid4())
    print("Unpaid quote UUID " + order, flush=True)
    try:
        quote = subprocess.run([str(BIN / "treasury"), "rail", "openrouter-quote",
                                "10.00", order], input=key, capture_output=True, timeout=50)
    except (OSError, subprocess.SubprocessError):
        return "Saved encrypted. Quote check unavailable. No payment made."
    if quote.returncode or b"unpaid" not in quote.stdout:
        code = re.search(rb"HTTP ([0-9]{3})", quote.stderr)
        if code and code[1] == b"404":
            return "Saved encrypted. OpenRouter credit purchases are unavailable for this account (HTTP 404). No payment made. Use treasury rail tempo-setup for pay-per-request APIs."
        reason = "HTTP " + code[1].decode() if code else "unconfirmed payment offer"
        return f"Saved encrypted. Quote check failed ({reason}). No payment made. No need to paste again."
    return "Billing key saved and unpaid quote verified. No funds moved."


def provision(setup):
    if configured(setup):
        sys.exit("Billing key already configured. No changes made.")
    prompt = subprocess.run(["/usr/bin/zenity", "--entry", "--hide-text",
        "--title=Vrooli — OpenRouter billing", "--width=510",
        "--text=Paste your existing OpenRouter billing-only key here.\n"
        "Vrooli will save it encrypted first, then check an unpaid $10 quote.\n"
        "It stays saved if verification fails. No payment will be made.",
        "--ok-label=Save and check"], capture_output=True)
    if prompt.returncode:
        return
    try:
        message = save_billing(setup, prompt.stdout.strip())
    except (OSError, ValueError, subprocess.SubprocessError):
        message = "Setup could not be confirmed. Keep your key in your password manager."
    print(message, flush=True)
    subprocess.run(["/usr/bin/zenity", "--info", "--title=Vrooli — OpenRouter billing",
                    "--text=" + message], capture_output=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("action", choices=["request", "status", "provision"])
    args = parser.parse_args()
    if args.action == "request":
        request(config())
    elif args.action == "provision":
        provision(config())
    else:
        print(desktop_state()[0])
