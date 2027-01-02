"""Run under xvfb with CHROMIUM_BIN pointing to an extension-capable Chromium.

Use a disposable profile, synthetic share and a loopback-only grant. Exercise
both installed workers without a desktop popup or a running vault.
"""
import json
import os
import shutil
import tempfile
from pathlib import Path

from playwright.sync_api import sync_playwright

SCENARIOS = Path(__file__).resolve().parents[2]
SITE = "http://127.0.0.1:49872/"
FORM = '<input type="password" autocomplete="new-password" id="new">'

with tempfile.TemporaryDirectory() as tmp, sync_playwright() as playwright:
    vault = Path(tmp) / "vault"
    shutil.copytree(SCENARIOS / "secrets-manager/extension", vault)
    manifest = vault / "manifest.json"
    metadata = json.loads(manifest.read_text())
    metadata.update(name="Vault fixture", version="1.0.0", host_permissions=["http://127.0.0.1/*"])
    manifest.write_text(json.dumps(metadata))
    paths = f"{SCENARIOS / 'device-control/extension'},{vault}"
    context = playwright.chromium.launch_persistent_context(
        str(Path(tmp) / "profile"), executable_path=os.environ.get("CHROMIUM_BIN"),
        headless=False, args=[f"--load-extension={paths}", f"--disable-extensions-except={paths}"],
    )
    try:
        page = context.pages[0]
        page.route(SITE, lambda route: route.fulfill(content_type="text/html", body=FORM))
        page.goto(SITE)
        if len(context.service_workers) < 2:
            context.wait_for_event("serviceworker", timeout=10000)
        bridge = next(w for w in context.service_workers if w.url.endswith("/service-worker.js"))
        companion = next(w for w in context.service_workers if w.url.endswith("/background.js"))
        result = bridge.evaluate("""async extension_id => {
          const [tab] = await chrome.tabs.query({active:true, lastFocusedWindow:true});
          const studio_id = 'fixture';
          active = {
            sessionId:studio_id, studioID:studio_id, currentURL:tab.url,
            expiresAt:Date.now()+20000, tabId:tab.id, background:true,
            profile:{url_allow:[tab.url]}
          };
          const run = action => inlinePopup({extension_id, studio_id, popup_command:{action}}, {});
          try {
            const panel = await run('open');
            const generate = panel.popup_state.actions.find(a => a.label.includes('Generate'));
            const filled = await run(generate.id);
            const replay = await run(generate.id);
            return [filled.popup_state.message, replay.reason];
          } finally { active = null; }
        }""", companion.evaluate("chrome.runtime.id"))
        assert result[0].startswith("Filled a new password")
        assert result[1] == "popup_target_changed"
        assert page.locator("#new").evaluate("e => e.value.length >= 16")
        assert not companion.evaluate("chrome.runtime.getContexts({contextTypes:['POPUP']}).then(c=>c.length)")
    finally:
        context.close()
