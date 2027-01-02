"""Browser side of observeRecoveryBrowser. Only fixture assets and unrelated services are stubbed."""
import json
import os
import sys
from urllib.parse import urlencode

from playwright.sync_api import expect, sync_playwright

origin, session = sys.argv[1:]
with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.environ.get("CHROME_BIN"))
    page = browser.new_page(viewport={"width": 390, "height": 844}, is_mobile=True)
    page.set_default_timeout(8000)
    errors = []
    delivered = []
    network = page.context.new_cdp_session(page)
    network.send("Network.enable")

    def record(frame):
        if frame["eventName"] == "conversation_event":
            event = json.loads(frame["data"])
            delivered.append((event["session_id"], event["payload"]["id"]))

    network.on("Network.eventSourceMessageReceived", record)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("console", lambda msg: print(msg.text[:300], file=sys.stderr) if msg.type=="error" else None)
    page.on("response", lambda res: errors.append((res.status, res.url)) if res.status >= 400 else None)
    page.route("**/reader?*", lambda r: r.fulfill(content_type="text/html", body='<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><link rel="stylesheet" href="/style.css"><body style="margin:0"><div id="root"></div><script type=module src="/probe.js"></script>'))
    page.route("**/api/v1/auth/subscription/access-token", lambda r: r.fulfill(json={"access_token":"local-fixture","expires_at":"2099-01-01T00:00:00Z"}))
    for endpoint in ("SnippetsService/ListSnippets", "HandoffRulesService/ListRules"):
        page.route("**/*." + endpoint, lambda r: r.fulfill(content_type="application/json", body="{}"))
    if session == "archive-performance":
        from statistics import median
        for width in [390, 1200]:
            page.set_viewport_size({"width":width, "height":844})
            samples = []
            for _ in range(3):
                page.goto(origin + "/reader?archive=timing")
                page.locator("#open-archive").wait_for()
                timing = page.evaluate("""async () => {
                    const frame = () => new Promise(requestAnimationFrame)
                    async function visible(testId) {
                        const deadline = performance.now() + 6000
                        while (performance.now() < deadline) {
                            await frame()
                            const el = document.querySelector('[data-testid="' + testId + '"]')
                            if (!el || el.matches(':disabled')) continue
                            const {left, top, right, bottom} = el.getBoundingClientRect()
                            const x = (Math.max(0, left) + Math.min(innerWidth, right)) / 2
                            const y = (Math.max(0, top) + Math.min(innerHeight, bottom)) / 2
                            if (!el.contains(document.elementFromPoint(x, y))) continue
                            await frame()
                            if (el.contains(document.elementFromPoint(x, y))) return el
                        }
                        throw new Error('Missing ' + testId + ' ' + document.body.innerText.slice(0, 180))
                    }
                    const start = performance.now()
                    document.querySelector('#open-archive').click()
                    const row = await visible('recoverable-row-pane-0001')
                    const listed = performance.now()
                    row.click()
                    await visible('msg-card-pane-0001-200')
                    const loaded = performance.now()
                    const entries = performance.getEntriesByType('resource')
                    const request = entries.find(r => r.name.endsWith('SessionsService/ListArchived'))
                    return [listed - start, request.duration, loaded - listed]
                }""")
                expect(page.get_by_test_id("msg-card-pane-0001-200")).to_be_in_viewport()
                assert not errors, errors
                samples.append([round(n, 1) for n in timing])
            print("archive timings", width, "ms [list, list RPC, reader]", samples, "median", list(map(median, zip(*samples))))
        browser.close()
        sys.exit(0)

    pane = page.locator('main[data-generation="1"][data-gap="false"]')

    def verify(rows):
        pane.wait_for()
        for row in rows:
            card = pane.get_by_test_id("msg-card-" + row["id"])
            expect(card).to_contain_text(row["text"])
        ids = pane.locator("[data-event-id]").evaluate_all("nodes => nodes.map(n => n.dataset.eventId)")
        assert ids == [r["id"] for r in rows], ids
        if rows:
            expect(pane.get_by_test_id("msg-card-" + rows[-1]["id"])).to_be_in_viewport()
        assert not errors, errors

    initial = json.loads(input()) or []
    page.goto(origin + "/reader?" + urlencode({"session": session}))
    verify(initial)
    print("ready", flush=True)
    final = json.loads(input())
    assert len(final) == len(initial) + 2
    verify(final)
    expect(pane).to_have_attribute("data-capture", "capturing", timeout=7000)
    assert delivered == [(session, row["id"]) for row in final[-2:]], delivered
    page.reload()
    verify(final)
    expect(pane).to_have_attribute("data-capture", "capturing", timeout=7000)
    if sys.stdin.readline().strip() == "disconnect":
        print("watching", flush=True)
        expect(pane).to_have_attribute("data-reason", "codex_owner_unavailable")
        status = pane.get_by_test_id("messages-status-line")
        expect(status).to_be_in_viewport()
        expect(status).to_have_attribute("data-status-kind", "error")
        expect(status).to_contain_text("This Codex thread is disconnected.")
        verify(final)
        assert delivered == [(session, row["id"]) for row in final[-2:]], delivered
    browser.close()
