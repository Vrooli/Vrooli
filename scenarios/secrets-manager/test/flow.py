"""Web acceptance checks run only by TestWebPaths against a disposable loopback test server."""

import json
import os
import re
import shutil
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from datetime import UTC, datetime
from pathlib import Path

from playwright.sync_api import Error, expect, sync_playwright

PATHS = [
    "answer",
    "refuse",
    "always",
    "money",
    "account",
    "hands",
    "changed",
    "odd",
    "odd_ok",
    "queue",
    "dial",
    "onlyme",
    "bank",
    "share",
    "limit",
    "rule",
    "give",
    "stop",
    "rename",
    "out",
    "pair",
    "tonight",
    "leak",
    "merge",
    "key",
    "edit",
    "bin",
    "add",
    "import",
    "find",
    "findkeys",
    "replay",
    "replay_end",
    "replay_no",
    "asks",
    "knock",
    "allclear",
    "lack",
    "login_ask",
    "passers",
    "first",
    "lock",
    "lockout",
    "phrase",
    "away",
    "lost",
    "crew",
    "push",
    "plain",
]
selected = os.getenv("PHERKAD_PATHS", "").split() or PATHS
if not set(selected) <= set(PATHS):
    raise ValueError("Unknown acceptance path")
if sys.argv[1:] == ["--list"]:
    print(*selected)
    sys.exit(0)

base = sys.argv[1]
assert re.fullmatch(r"http://127\.0\.0\.1:\d+", base)
out = Path(sys.argv[2])
out.mkdir(exist_ok=True, parents=True)
phrase = "an invented test passphrase"


def run(size):
    rows = []
    with sync_playwright() as pw:
        browser = pw.chromium.launch(
            executable_path=shutil.which("google-chrome") or shutil.which("chromium")
        )
        phone = size == "phone"
        for name in selected:
            # Last night runs from 18:00 yesterday to 08:00 today. Place
            # these real, current audit events at 03:00 local browser time.
            zone = (datetime.now(UTC).hour - 3 + 12) % 24 - 12
            ctx = browser.new_context(
                timezone_id=f"Etc/GMT{zone:+d}" if name.startswith("replay") else None,
                viewport={
                    "width": 390 if phone else 1440,
                    "height": 844 if phone else 960,
                },
                is_mobile=phone,
                has_touch=phone,
                service_workers="block",
                reduced_motion="no-preference"
                if name.startswith("replay")
                else "reduce",
                extra_http_headers={
                    "X-Test-Flow": size + "/" + name,
                    **(
                        {}
                        if name in ("pair", "lost", "first")
                        else {"Authorization": "Bearer fixture-owner"}
                    ),
                },
            )
            # WebAuthn requires a relying-party domain. Keep the test server on
            # its original loopback listener and allow only that single origin.
            origin = base.replace("127.0.0.1", "localhost") if name == "first" else base
            ctx.route(
                "**/*",
                lambda r: (
                    r.continue_() if r.request.url.startswith(origin + "/") else r.abort()
                ),
            )
            ctx.set_default_timeout(2200)
            p = ctx.new_page()
            p.on("dialog", lambda d: d.accept())
            p.add_init_script("localStorage.setItem('pher-picture','plain')")
            if name != "first":
                p.add_init_script("localStorage.setItem('pher-walkthrough-v1','done')")
            row = {"name": name, "size": size, "status": "passed"}
            try:
                missing = check(p, name, origin)
                if missing:
                    row.update(status="gap", missing=missing)
            except (AssertionError, Error, LookupError, ValueError) as e:
                row.update(status="failed", error=str(e)[:350])
                (out / f"{size}-{name}.txt").write_text(p.locator("body").inner_text())
            finally:
                print(
                    size,
                    name,
                    row["status"],
                    row.get("error", "").split("\n")[0],
                    flush=True,
                )
                rows.append(row)
                ctx.close()
        browser.close()
    return rows


def check(p, name, base):
    by = p.get_by_test_id
    loc = p.locator

    def button(title):
        return p.get_by_role("button", name=title, exact=True).first

    def click(title):
        button(title).click()

    def proof():
        loc("dialog[open] input[name=phrase]").fill(phrase)
        click("Confirm")

    def go(route):
        p.goto(base + route)
        if name not in ("lock", "lockout", "phrase", "first", "pair", "lost", "away", "push"):
            by("nav-find").wait_for()

    route = "/"
    if name in [
        "answer",
        "refuse",
        "always",
        "money",
        "account",
        "hands",
        "changed",
        "odd",
        "odd_ok",
        "allclear",
        "lack",
        "tonight",
    ]:
        route = "/access"
    if name in [
        "queue",
        "onlyme",
        "dial",
        "bank",
        "share",
        "limit",
        "key",
        "edit",
        "bin",
        "login_ask",
    ]:
        route = "/vault"
    if name in ["give", "stop", "rename", "rule", "crew"]:
        route = "/agents"
    if name in ["asks", "replay", "replay_end", "replay_no"]:
        route = "/activity"
    if name in ("merge", "leak"):
        route = "/checkup"
    if name in ("passers", "lost", "pair"):
        route = "/settings"
    if name == "import":
        route = "/recovery"

    def api(path):
        res = p.request.get(base + "/api/v1/" + path)
        assert res.ok, (path, res.status)
        return res.json()

    def items():
        return api("vaults/personal/items")["items"]

    def requests(status):
        return [r for r in api("access-requests")["requests"] if r["status"] == status]

    def active():
        return [r for r in (api("grants")["grants"] or []) if r["status"] == "active"]

    def until(predicate):
        for i in range(24):
            if predicate():
                return
            p.wait_for_timeout(70)
        raise AssertionError("Storage postcondition not met")

    def visible(value):
        expect(loc("body")).to_contain_text(value, timeout=1900)

    if name == "push":
        link = api("test-reminder")["link"]
        assert re.fullmatch(r"https://example\.invalid/access#request=[a-f0-9-]{36}", link)
        route = link.removeprefix("https://example.invalid")
    if name == "away":
        p.route("**/vaults/personal/status", lambda r: r.abort(), times=1)
    if name == "tonight":
        go("/activity")
        click("Tonight")
        visible("Run the nightly release")
        click("Answer")
    else:
        go(route)
    def request_private():
        p.get_by_role("searchbox", name="Search shared items").wait_for()
        assert not loc("input[type=password]").count()
        if loc('main [data-page="home"]').count():
            click("Review access requests")
            loc('main [data-page="access"]').wait_for()
        loc("main .locked > button.button-primary").click()
        by("vault-unlock").wait_for()

    if name in ("pair", "lost", "first"):
        request_private()
        loc("input[type=password]").first.fill(phrase)
        by("vault-unlock").click()
        by("vault-unlock").wait_for(state="hidden")
        by("nav-find").wait_for()
        if name == "first":
            click("Home")
    if name == "away":
        click("Retry")
        by("home-headline").wait_for()
    elif name in ("lock", "phrase", "lockout"):
        by("nav-find").wait_for()
        assert not re.search("Echo|GitHub", loc("body").inner_text())
        if name == "lockout":
            assert api("access/summary")["active_grants"] > 0
            loc("summary").filter(has_text="Agent access").click()
            by("locked-everyone-out").click()
            until(lambda: api("access/summary")["active_grants"] == 0)
            visible("Everyone out")
            expect(by("nav-find")).to_be_visible()
        else:
            request_private()
            loc("input[type=password]").first.fill(phrase)
            by("vault-unlock").click()
            by("vault-unlock").wait_for(state="hidden")
            click("Home")
            expect(loc(".invitation")).to_contain_text("Echo")
    elif name in ("find", "findkeys"):
        if name == "findkeys":
            p.keyboard.press("/")
        else:
            by("nav-find").click()
        field = loc("[role=dialog] input[aria-label=Find]")
        title = "Spotify" if name == "find" else "Cloudflare"
        field.fill(title[:4].lower())
        expect(by("find-results")).to_contain_text(title)
        expect(by("find-results")).not_to_contain_text(
            "Cloudflare" if name == "find" else "Spotify"
        )
        if name == "find":
            by("find-results").locator("button").first.click()
        else:
            field.press("Enter")
        by("item-who").wait_for()
        visible(title.lower() + ".example.invalid")
    elif name in ("passers", "lost", "pair"):
        if name != "passers":
            if not loc("input[name=number]").count():
                click("Settings")
            kind = "agent" if name == "pair" else "browser"
            pending = p.request.post(base + "/api/v1/devices/pair", data={"kind": kind})
            assert pending.status == 201
            claim = pending.json()

            def collect():
                return p.request.post(
                    base + "/api/v1/devices/pair/" + claim["id"] + "/claim",
                    data={"claim_token": claim["claim_token"]},
                )

            click(kind.title())
            loc("input[name=label]").fill("Finch")
            code = claim["code"]
            loc("input[name=number]").fill("123456" if code != "123456" else "654321")
            click("Let it join")
            proof()
            loc(".device-tools [role=alert]").first.wait_for()
            assert collect().status == 202
            loc("input[name=number]").fill(code)
            click("Let it join")
            proof()
            visible("Approved.")
            linked = collect()
            assert linked.status == 200
            click("Refresh devices")
            visible("Finch")
            if name == "lost":
                click("Lost it")
                click("Shut it out")
                proof()
                expect(loc("section[aria-label=Devices]")).not_to_contain_text("Finch")
                headers = {"X-Secrets-Manager-Device": linked.json()["device_token"]}
                assert (
                    p.request.get(
                        base + "/api/v1/access/summary", headers=headers
                    ).status
                    == 401
                )
            return
        by("passers-toggle").click()
        p.reload()
        expect(by("passers-toggle")).to_contain_text("Turn passers-by on")
    elif name == "first":
        if os.getenv("DEVICE_CONTROL_PROTECTED_FIXTURE") == "1":
            # A real pending request takes priority over the practice exercise.
            loc(".invitation").first.wait_for()
            expect(loc(".walkthrough")).to_have_count(0)
        else:
            visible("Getting started")
            click("Start walkthrough")
            visible("fictional agent")
            click("Review request")
            click("Leave out")
            click("Let in")
            visible("GitHub only")
            click("Finish walkthrough")
            expect(loc("body")).not_to_contain_text("Echo")
        visible("This is your front door.")
        visible("Changes here apply to your vault.")
        # An internal CTAP2 authenticator exercises real browser ceremonies
        # without touching the host keychain or enrolling a human biometric.
        cdp = p.context.new_cdp_session(p)
        cdp.send("WebAuthn.enable")
        cdp.send("WebAuthn.addVirtualAuthenticator", {
            "options": {
                "protocol": "ctap2",
                "transport": "internal",
                "hasResidentKey": True,
                "hasUserVerification": True,
                "isUserVerified": True,
                "automaticPresenceSimulation": True,
            }
        })
        click("Add passkey")
        proof()
        visible("Passkey added.")
        click("Continue")
        visible("Bring your passwords.")
        click("Continue")
        visible("Who works for you?")
        click("Continue")
        click("Make a printed code")
        proof()
        # Read back Chromium's printed output rather than submitting the DOM
        # value. Neither the PDF nor its extracted text belongs in evidence.
        sheet = loc(".way-back-print .way-back")
        expect(sheet).to_have_count(1)
        printed = subprocess.run(
            ["pdftotext", "-layout", "-", "-"],
            input=p.pdf(format="Letter"),
            capture_output=True,
            check=True,
            timeout=10,
        ).stdout.decode()
        assert printed.count("\f") == 1, "Recovery sheet must fit on one page"
        lines = ["".join(line.split()) for line in printed.splitlines() if line.strip()]
        expected = ["".join(part.text_content().split()) for part in sheet.locator(":scope > *").all()]
        assert "".join(lines) == "".join(expected), "Printout must contain only the recovery sheet"
        assert lines[0] == "Thewaybackin" and len(lines) >= 3
        code = lines[1]
        assert code and code == expected[1], "Printed code must be readable on one line"
        click("Print and test it")
        expect(sheet).to_have_count(0)
        assert code not in p.locator("body").text_content()
        loc("input[name=code]").fill(code)
        click("Test the code")
        expect(loc(".first-use")).to_have_count(0)
        by("vault-lock").click()
        request_private()
        click("Unlock with passkey")
        by("vault-unlock").wait_for(state="hidden")
        click("Home")
        by("nav-find").wait_for()
        if os.getenv("DEVICE_CONTROL_PROTECTED_FIXTURE") == "1":
            loc(".invitation").first.click()
            visible("Check the release")
            visible("Release site")
            visible("Release API")
            click("Let in")
            click("Confirm with passkey")
            visible("You said yes.")
        click("Settings")
        click("Remove This device")
        proof()
        request_private()
        with p.expect_response("**/api/v1/passkeys/unlock/start") as start:
            click("Unlock with passkey")
        assert not start.value.ok, "Removed passkey must not authorize another sign-in"
        expect(by("vault-unlock")).to_be_visible()
        # The browser still has its credential. The service must have removed
        # its own registration and continue accepting the original passphrase.
        loc("input[type=password]").first.fill(phrase)
        by("vault-unlock").click()
        by("nav-find").wait_for()
        click("Settings")
        expect(button("Add passkey")).to_be_visible()
        expect(button("Remove This device")).to_have_count(0)
        return "Virtual platform passkey and recovery PDF verified. No physical biometric sensor or printer."
    elif name == "add":
        click("Add")
        click("A .env file")
        loc("input[type=file]").set_input_files(
            {
                "name": ".env",
                "mimeType": "text/plain",
                "buffer": b"SUPABASE_KEY=fake1\nNOTION_KEY=fake2\nSEARCH_KEY=fake3",
            }
        )
        click("Preview names")
        visible("SUPABASE_KEY")
        assert len(items()) == 11
        click("Keep these keys")
        proof()
        visible("3 keys kept")
        until(lambda: len(items()) == 14)
    elif name == "import":
        visible("Nothing is added")
        with p.expect_download(timeout=3500) as d:
            click("Download encrypted export")
        data = d.value.path().read_text()
        assert "invented-1" not in data
        loc("textarea").fill(data)
        click("Preview import")
        loc("select").last.select_option("rename")
        assert len(items()) == 11
        click("Commit import")
        until(lambda: len(items()) == 22)
    elif name in (
        "onlyme",
        "bank",
        "share",
        "dial",
        "limit",
        "key",
        "edit",
        "bin",
        "login_ask",
    ):
        target = {
            "bank": "North Bank",
            "share": "Stripe",
            "key": "Search",
            "dial": "Search",
            "limit": "Search",
            "bin": "Resend",
        }.get(name, "GitHub")
        loc(".item-row").filter(has_text=target).first.click()
        by("item-who").wait_for()

        def item():
            return next(i for i in items() if i["name"] == target)

        if name in ("bank", "share"):
            expect(by("who-every_agent")).to_be_disabled()
            assert item()["who"] != "every_agent"
        elif name == "dial":
            click("Make a look-only key")
            click("Start")
            proof()
            visible("Look-only key saved")
            assert item()["who"] == "some_agents"
            click("Back to passwords")
            loc(".item-row").filter(has_text="(read only)").click()

            def child():
                return next(i for i in items() if "(read only)" in i["name"])

            assert child()["who"] == "only_me"
            by("who-every_agent").click()
            until(lambda: child()["who"] == "every_agent")
            click("Undo")
            until(lambda: child()["who"] == "only_me")
            assert item()["who"] == "some_agents"
        elif name == "onlyme":
            by("who-only_me").click()
            until(lambda: item()["who"] == "only_me")
            click("Undo")
            until(lambda: item()["who"] == "some_agents")
        elif name == "limit":
            click("Daily key limit")
            p.get_by_label("Maximum per request").fill("1")
            p.get_by_label("Per day").fill("2500")
            click("Save limit")
            visible("reserved of")
        elif name == "key":
            click("Show saved fields")
            proof()
            visible("EXAMPLE-9Qm2")
            click("Replace the key")
            click("Start")
            proof()
            visible("New key in place")
            assert item()["revision"] == 2
            go("/vault")
            loc(".item-row").first.click()
            click("Show saved fields")
            proof()
            visible("invented-replacement")
        elif name == "edit":
            old = item()
            click("Edit")
            proof()
            click("Make a new one")
            click("Save revision")
            until(lambda: item()["revision"] > old["revision"])
            assert api("vaults/personal/items/" + old["id"] + "/history")["history"]
        elif name == "bin":
            click("Move to bin")
            until(lambda: len(items()) == 10)
            go("/recovery")
            click("Restore")
            until(lambda: len(items()) == 11)
            assert item()
        else:
            by("at-your-door").click()
            button("Let in").wait_for()
    elif name in ("stop", "rename", "give", "rule", "crew"):
        if name == "rename":
            loc("[data-testid^=agent-name-input-]").fill("Bolt")
            click("Save name")
            until(lambda: api("agents")["agents"][0]["name"] == "Bolt")
        elif name in ("rule", "give"):
            p.get_by_text("What may Echo ask for?").click()
            loc("details select").first.select_option(
                label=("GitHub" if name == "rule" else "Notion")
                + " · robin@example.invalid"
            )
            action = "Kept out" if name == "rule" else "Asks first"
            click(action)
            expect(button(action)).to_have_attribute("aria-pressed", "true")
            assert api("agent-rules")["rules"][0]["mode"] == (
                "never" if name == "rule" else "ask_first"
            )
            if name == "rule":
                click("Undo")
                proof()
                expect(button("Use the login’s setting")).to_have_attribute(
                    "aria-pressed", "true"
                )
        elif name == "crew":
            loc("button.crew").first.wait_for()
            count = loc("button.crew").count()
            assert len(api("agents")["agents"]) == 40
            loc("button.crew").first.click()
            assert count == 5
            expect(loc(".agent-card")).to_have_count(8)
            p.get_by_text("Stop crew", exact=True).click()
            click("Stop 8 agents")
            until(
                lambda: (
                    sum(
                        agent["status"] == "stopped"
                        for agent in api("agents")["agents"]
                    )
                    == 8
                )
            )
        else:
            click("Stop")
            click("Restart Echo")
            proof()
            button("Stop").wait_for()
    elif name == "out":
        assert active()
        click("Everyone out")
        until(lambda: not active())
    elif name == "merge":
        click("Move Netflix to the bin")
        until(lambda: len(items()) == 10)
        click("Restore Netflix")
        until(lambda: len(items()) == 11)
    elif name == "leak":
        by("chore-breached").get_by_text("Notion").click()
        click("Start a password change")
        proof()
        click("Check sign-in")
        proof()
        p.get_by_label("Code from the site").fill("483117")
        click("Check sign-in")
        proof()
        until(
            lambda: next(i for i in items() if i["name"] == "Notion")["revision"] == 2
        )
        go("/checkup")
        visible("Netflix")
        expect(loc(".chore-list")).not_to_contain_text("Notion")
        expect(by("breach-status")).to_contain_text("No matches")
        expect(by("chore-breached")).to_have_count(0)
    elif name == "replay_no":
        click("Asks")
        click("Play ask from Echo")
        expect(by("replay-stage")).to_contain_text("Echo asked for Notion")
        expect(by("replay-stage")).to_contain_text("Nobody answered")
        button("Play").wait_for()
        click("Close replay")
    elif name.startswith("replay"):
        by("play-last-night").click()
        by("replay-stage").wait_for()
        if name == "replay_end":
            by("replay-speed").click()
            for _ in range(45):
                if by("replay-end").count():
                    break
                by("replay-next").click()
            visible("That was the night")
            by("replay-play").click()
            by("replay-stage").wait_for()
            p.keyboard.press("Escape")
        else:
            click("Pause")
            by("replay-next").click()
            by("replay-says").wait_for()
            button("Play").wait_for()
            click("Close replay")
        by("replay-stage").wait_for(state="hidden")
    elif name == "plain":
        expect(by("picture-planets")).to_contain_text("Echo")
        click("Open Echo")
        button("Stop").wait_for()
        go("/")
        click("Open GitHub")
        by("item-who").wait_for()
        visible("github.example.invalid")
    elif name == "push":
        request_private()
        assert "Review this invitation" not in loc("body").inner_text()
        loc("input[type=password]").first.fill(phrase)
        by("vault-unlock").click()
        cards = loc(".ask-queue-list > article")
        expect(cards).to_have_count(2)
        expect(cards.first).to_contain_text("Review this invitation")
        expect(cards.last).to_contain_text("Earlier deadline")
        expect(cards.first.get_by_role("button", name="Let in", exact=True)).to_be_visible()
        assert len(requests("pending")) == 2
        return "Scoped reminder opened the exact job through the vault lock. External push delivery and OS lock screen untested."
    elif name == "knock":
        by("home-quiet").wait_for()
        assert loc(".invitation").count() == 0
        assert p.request.post(base + "/api/v1/test-arrival").ok
        loc(".invitation").wait_for(timeout=10500)
        loc(".invitation").first.click()
        button("Let in").wait_for()
        go("/vault")
        by("at-your-door").click()
        button("Let in").wait_for()
        assert len(requests("pending")) == 1
    elif name == "queue":
        expect(by("at-your-door")).to_contain_text("4 at your door")
        by("at-your-door").click()
        visible("Refund a customer")
        visible("Answered lately")
    elif name in ("odd", "refuse"):
        click("Decline" if name == "odd" else "Keep out")
        until(lambda: not requests("pending"))
        go("/agents")
        click("Stop")
        button("Restart Echo").wait_for()
    elif name in ("odd_ok", "money", "hands", "asks", "allclear"):
        if name == "asks":
            click("Asks")
            click("Answer")
        visible("No access or money changes hands")
        if name == "hands":
            before = active()
            click("Take over")
            proof()
            until(lambda: requests("owner_turn"))
            if os.getenv("DEVICE_CONTROL_PROTECTED_FIXTURE") == "1":
                assert p.request.post(base + "/api/v1/test-fill").status == 403
            click("Give back")
            proof()
            until(lambda: requests("returned"))
            assert len(active()) == len(before)
            if os.getenv("DEVICE_CONTROL_PROTECTED_FIXTURE") != "1":
                return "Manual task returned. Protected browser pause and resume require the isolated driver"
            assert p.request.post(base + "/api/v1/test-fill").status == 204
            return
        elif name == "odd_ok":
            click("Reviewed")
            proof()
            until(lambda: requests("acknowledged"))
        else:
            visible("12.50 USD")
            visible("Test customer")
            visible("txn-fixture")
            click("Authorize once")
            proof()
            until(lambda: requests("authorized"))
            assert p.request.post(base + "/api/v1/test-simulate").status == 204
            assert p.request.post(base + "/api/v1/test-simulate").status == 409
            assert requests("consumed")[0]["result"] == "simulated"
        assert not active()
        assert len(requests("pending")) == (3 if name == "allclear" else 0)
        if name == "asks":
            go("/activity")
            click("Asks")
            visible("Authorization used")
    elif name in ("account", "lack"):
        if name == "lack":
            click("Open a new account")
        click("Save and let in")
        proof()
        until(lambda: len(items()) == 12)
        assert requests("approved")
        if os.getenv("DEVICE_CONTROL_PROTECTED_FIXTURE") != "1":
            return "Login approved. Use the protected Chromium fixture to check signup and fresh sign-in"
        response = p.request.post(base + "/api/v1/test-login", timeout=42000)
        assert response.status == 204, response.text()
        assert requests("finished")
        assert not active()
    else:
        assert name in ("answer", "always", "changed", "tonight")
        if name == "answer":
            loc(".ask-places li").filter(has_text="npm").get_by_text(
                "Leave out"
            ).click()
            visible("Left out")
            click("Review smaller job")
        if name == "always":
            click("Always")
            visible("Walks in without asking")
        if name == "changed":
            visible("no longer counts")
        click("Let in")
        proof()
        until(lambda: requests("approved"))
        if name == "answer":
            assert len(active()) == 1
            assert active()[0]["item_id"] == next(
                i["id"] for i in items() if i["name"] == "GitHub"
            )
        if name == "always":
            assert requests("approved")[0]["rolling"]
            assert len(active()) == 2
            click("Revoke and inspect residuals")
            until(lambda: len(active()) < 2)
            if active():
                p.get_by_role(
                    "button", name="Revoke and inspect residuals", exact=True
                ).last.click()
                until(lambda: not active())
        if name == "changed":
            assert len(active()) == 3
        if name == "tonight":
            assert len(active()) == 1


with ThreadPoolExecutor(2) as pool:
    rows = [row for batch in pool.map(run, ["wide", "phone"]) for row in batch]
(out / "report.json").write_text(json.dumps(rows, indent=2) + "\n")
for status in ("passed", "gap", "failed"):
    print(status, sum(r["status"] == status for r in rows))
print("Report", out / "report.json")
sys.exit(
    int(
        any(
            r["status"] == "failed"
            or (r["status"] == "gap" and os.getenv("PHERKAD_REQUIRE_PARITY"))
            for r in rows
        )
    )
)
