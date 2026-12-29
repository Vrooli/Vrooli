"""Every screen at both sizes, beside the picture it was designed from.

    python3 bas/pictures.py <address of the fixture server> <folder for the pictures> [folder of the design's pictures] [names...]

Start the server first: node ui/scripts/fixture-server.mjs 4600 <folder of the build>
"""
import json
import pathlib
import sys
from urllib.parse import quote

from PIL import Image
from playwright.sync_api import Page, sync_playwright

SIZES = {"": (1440, 900), "-phone": (390, 844)}
MINI = {"id": "mini", "name": "Mac mini", "os": "macOS 26", "apps": 3, "world": {"house": "log", "place": "snow", "light": 1}}
OTHERS = [MINI, {"id": "office", "name": "Office PC", "os": "Linux", "level": 1, "limitedThere": True, "apps": 100, "world": {"house": "castle", "place": "hills", "light": 1}}]
BOOK = {"id": "book", "name": "MacBook", "os": "macOS 26", "asleep": 7, "apps": 2, "world": {"house": "light", "place": "shore", "light": 1}}
RENTED = {"id": "rented", "name": "Rented computer", "os": "Linux", "apps": 1, "world": {"house": "rocket", "place": "moon", "light": 1}, "rental": {"costPerHour": "$0.60", "costSoFar": "$1.80"}}
STREET = {"others": [MINI, BOOK, OTHERS[1], RENTED]}
# name of the design's picture: address, what the library holds, and what to press (or fill in) before the picture
SHOTS = {
    "home": ("/", {"trouble": True}, []),
    "home-empty": ("/", {"apps": 0}, []),
    "home-100": ("/", {"apps": 100}, []),
    "home-500": ("/", {"apps": 500}, []),
    "room": ("/", {}, ["Aquila"]),
    "broken": ("/needs/part%3Arecords", {"trouble": True}, []),
    "broken-100": ("/needs/part%3Arecords", {"apps": 100, "trouble": True}, []),
    "apps": ("/apps", {"others": OTHERS}, []),
    "apps-100": ("/apps", {"apps": 100}, ["Code and tools"]),
    "add": ("/apps/more", {}, []),
    "offline": ("/apps/more", {"offline": True}, []),
    "detail": ("/app/chimesail", {}, []),
    "made": ("/app/mushroom-log", {}, []),
    "mine": ("/app/day-plan/update", {}, []),
    "big": ("/app/song-room", {"others": OTHERS}, []),
    "parts": ("/apps/parts/local-ai", {}, []),
    "parts-100": ("/apps/parts", {"apps": 100}, []),
    "update": ("/updates", {}, []),
    "build": ("/app/chimesail", {"stepsPerLook": 0.5}, ["Add Chimesail"]),
    "stuck": ("/app/chimesail", {"stuck": ["chimesail"]}, ["Add Chimesail"]),
    "world": ("/world", {}, []),
    "world-try": ("/world", {}, ["Castle"]),
    "world-day": ("/world", {"world": {"house": "log", "place": "shore", "light": 3}}, []),
    "street": ("/computers", STREET, []),
    "street-phones": ("/computers", {"others": [MINI], "phones": [{"name": "iPhone", "used": 24}, {"name": "Android tablet"}]}, []),
    "street-alone": ("/computers", {}, []),
    "street-knock": ("/computers", {**STREET, "knocks": True}, []),
    "near": ("/computers/join", {"apps": 0, "nearby": ["Studio PC"], "name": "Garage PC"}, []),
    "words": ("/computers/join", {"apps": 0, "nearby": ["Studio PC"], "name": "Garage PC"}, [0]),
    "approve": ("/computers/knock/knock-1", {**STREET, "knocks": True}, []),
    "invite": ("/computers/new", STREET, []),
    "invite-line": ("/computers/new", STREET, ["Review setup"]),
    "invite-windows": ("/computers/new", {}, ["Windows", "Review setup"]),
    "there": ("/?target=mini", STREET, []),
    "asleep": ("/?target=book", STREET, []),
    "lookonly": ("/apps?target=office", {"others": [{**OTHERS[1], "apps": 6}]}, []),
    "lookonly-100": ("/apps?target=office", STREET, []),
    "only-home": ("/", {"lookOnly": True}, []),
    "only-rules": ("/rules", {"lookOnly": True}, []),
    "only-there": ("/?target=mini", {**STREET, "lookOnly": True}, []),
    "only-pc": ("/computers/mini?target=mini", {"others": [{**MINI, "level": 1}], "lookOnly": True}, []),
    "only-invite": ("/computers/new", {**STREET, "lookOnly": True}, []),
    "rented": ("/?target=rented", STREET, []),
    "pc": ("/computers/mini?target=mini", STREET, []),
    "pc-rented": ("/computers/rented?target=rented", STREET, []),
    "pc-limited": ("/computers/mini?target=mini", {"others": [{**MINI, "level": 1}]}, []),
    "copies": ("/app/pan", {"made": {"pan": {"data": {"bytes": "5242880", "copyFirst": True, "copies": [{"id": "c", "bytes": "10485760", "why": 4, "keptAt": {"seconds": "1797948600"}, "folder": "/home/someone/.vrooli/apps/pan/kept/2026-12-22-1410"}, {"id": "d", "bytes": "9242880"}]}}}}, ["older copies"]),
    "try-again": ("/app/chimesail", {"failedBefore": ["chimesail"]}, []),
    "try-again-update": ("/app/letterbox", {"failedBefore": ["letterbox"]}, ["Update"]),
    "copies-left": ("/app/loom", {"left": [{"id": "loom", "name": "Loom", "copies": [{"id": "c", "bytes": "4242880"}, {"id": "d", "bytes": "9242880"}]}]}, []),
    "move": ("/app/pan/move", STREET, []),
    "moved": ("/app/pan/move", STREET, ["Move it"]),
    "giveback": ("/computers/rented", STREET, ["Give it back", "Delete Rented computer"]),
    "keys": ("/keys", {}, []),
    "keys-100": ("/keys", {"apps": 100}, []),
    "keys-locked": ("/keys/store", {"locked": True}, []),
    "key": ("/keys/new", {}, []),
    "key-known": ("/keys/new", {}, [("Paste it here", "sk-or-made-up-1234")]),
    "key-unknown": ("/keys/new", {}, [("Paste it here", "nobody-knows"), "Gmail"]),
    "key-one": ("/keys/agent/value", {}, ["Show it once"]),
    "key-refused": ("/keys/code/value", {}, []),
    "key-store": ("/keys/store", {}, []),
    "who": ("/keys/who", {"others": OTHERS}, ["Keys on other computers"]),
    "choose": ("/apps", {}, ["When needed"]),
    "room-more": ("/app/letterbox", {}, ["More about Letterbox", "Another room"]),
    "plan": ("/app/pan", {}, ["More about Pan", "Remove"]),
    "cannot": ("/apps/more", {}, ["Add Song Room"]),
    "undo": ("/app/pan", {}, ["Always on"]),
    "home-dusk": ("/", {"world": {"house": "town", "place": "hills", "light": 2}}, []),
    "kept-home": ("/", {"kept": True}, []),
    "kept-apps": ("/apps", {"kept": True}, []),
    "kept-parts": ("/apps/parts", {"kept": True}, []),
    "kept-broken": ("/needs/app%3Adata-backup-manager", {"kept": True}, []),
    "kept-app": ("/app/device-control", {"kept": True}, ["More about Device Control"]),
    "rules": ("/rules", {}, []),
    "rules-find": ("/rules", {}, [("Find any setting", "up")]),
    "rules-slot": ("/rules", {}, ["on Sundays at 04:00"]),
    "guards": ("/rules/computer", {}, ["Vrooli made 3"]),
    "guard": ("/rules/computer/host_hardening", {}, ["Keep going"]),
    "guard-number": ("/rules/computer/agent_session_containment", {}, []),
    "part-off": ("/apps/parts/speech", {}, ["Turn off"]),
    "key-back": ("/keys/agent/value?back=/apps/rent", {}, []),
    "account": ("/account", {}, []),
    "account-code": ("/account", {"code": True}, ["Sign in"]),
    "account-here": ("/account", {}, ["Sign in"]),
    "account-in": ("/account", {"signedIn": True}, []),
    "support": ("/support", {"amounts": True, "signedIn": True}, []),
    "support-paid": ("/support", {"amounts": True}, ["Support with $12"]),
    "support-none": ("/support", {}, []),
    "supporter": ("/world", {"supporter": "support"}, []),
    "thanks": ("/support/thanks", {"supporter": "support", "world": {"house": "pagoda", "place": "blossom", "light": 1}}, []),
    "balloon": ("/", {"balloon": True}, []),
    "morning": ("/", {"night": {"house": "castle", "place": "blossom", "light": 2}, "amounts": True, "world": {"house": "town", "place": "hills", "light": 3}}, []),
    "world-support": ("/world", {"amounts": True}, ["Castle"]),
    "past": ("/changes", {"apps": 100}, []),
    "safe": ("/rules/recovery", {}, []),
    "safe-proven": ("/rules/recovery", {"copies": "proven"}, []),
    "sheet": ("/rules/recovery/sheet", {}, []),
    "sheet-made": ("/rules/recovery/sheet", {}, ["Make it"]),
    "bring": ("/computers/bring", STREET, []),
    "bring-none": ("/computers/bring", {}, []),
    "bring-what": ("/computers/bring/mini", STREET, []),
    "bring-what-500": ("/computers/bring/mini", {**STREET, "bringApps": 500}, ["500 apps come"]),
    "bring-coming": ("/computers/bring/mini", STREET, ["Bring it"]),
    "leave": ("/rules/leaving", {}, []),
    "term": ("/rules/terminal", {}, []),
    "term-agent": ("/rules/terminal", {}, ["Ask your agent"]),
    "copy": ("/rules/copy", {}, []),
    "door": ("/", {"apps": 0}, []),
    "look": ("/welcome/look", {"apps": 0}, []),
    "want": ("/welcome/want", {"apps": 0}, ["Fix my code", "Type by talking", "Plan my day"]),
    "want-cabin": ("/welcome/want", {"apps": 0}, ["Type by talking"]),
    "plan-no-room": ("/plan?wishes=W3sidXBkYXRlQXBwIjp7ImFwcElkIjoibGV0dGVyYm94In19XQ", {"made": {"letterbox": {"data": {"bytes": "3221225472", "copyFirst": False}}}}, []),
    "plan-back": ("/plan?wishes=W3siZ29CYWNrIjp7ImFwcElkIjoicGFuIn19XQ", {"made": {"pan": {"data": {"bytes": "5242880", "copyFirst": True, "copies": [{"id": "c", "bytes": "4242880"}]}, "keptReleases": [{"release": "m", "version": "1.4", "changedFiles": 2}]}}}, []),
    "plan-first": ("/welcome/want", {"apps": 0}, ["Fix my code", "Type by talking", "Plan my day", "Next"]),
    "build-first": ("/welcome/want", {"apps": 0, "stepsPerLook": 0.5}, ["Fix my code", "Type by talking", "Plan my day", "Next", "Move in"]),
    "moved-in": ("/welcome/want", {"apps": 0}, ["Fix my code", "Type by talking", "Plan my day", "Next", "Move in"]),
    "job": ("/app/aquila/job", {}, []),
    "who-works": ("/app/aquila/job", {}, ["Claude Code"]),
    "moving": ("/app/aquila/job", {"linesPerLook": 0.5}, ["Start"]),
    "result": ("/app/aquila/job", {}, ["Start", "cart/total.ts"]),
    "job-signed-out": ("/app/aquila/job", {"signedOut": True}, []),
    "again": ("/app/aquila/job", {}, ["Start", "Keep the fixes"]),
    "small": ("/welcome/want", {"apps": 0}, ["Type by talking", "Next", "Move in", "Go home"]),
    "room-nightly": ("/app/aquila", {"nightly": True}, []),
    "question": ("/computer", {"question": "passphrase"}, []),
    "question-yes": ("/computer", {"question": "start-over"}, []),
    "question-home": ("/", {"question": "passphrase"}, []),
    "unfinished": ("/", {"interrupted": True, "stepsPerLook": 0}, []),
}
NAMESAKE = {"only-home": "home", "only-rules": "rules", "only-there": "there", "only-pc": "pc", "only-invite": "invite", "street-phones": "street", "question": "pc", "question-yes": "pc", "question-home": "broken", "pc-limited": "pc", "copies": "room", "copies-left": "detail", "try-again": "detail", "try-again-update": "plan", "plan-no-room": "plan", "plan-back": "plan", "street-alone": "street", "street-knock": "street", "invite-line": "invite", "lookonly-100": "lookonly", "pc-rented": "pc", "moved": "moving", "world-support": "world", "supporter": "world", "support-paid": "support", "support-none": "support", "want-cabin": "want", "plan-first": "plan", "build-first": "build", "moved-in": "build", "who-works": "who", "job-signed-out": "job", "room-nightly": "room", "rules-find": "rules", "rules-slot": "rules", "guard": "guards", "guard-number": "guards", "safe-proven": "safe", "term-agent": "term", "keys-100": "keys", "key-known": "key", "key-unknown": "key", "key-one": "key", "key-refused": "key", "home-empty": "home", "home-100": "home", "home-500": "home", "broken-100": "broken", "apps-100": "apps", "parts-100": "parts", "part-off": "parts", "key-back": "key", "world-try": "world", "world-day": "world"}


def design(folder: pathlib.Path, name: str, size: str) -> Image.Image | None:
    file = folder / f"{NAMESAKE.get(name, name)}{size}.jpg"
    if not file.exists():
        return None
    picture = Image.open(file)
    # The design's own frame around the app is not part of the design.
    return picture.crop((0, 56, 390, 785)) if size else picture.crop((190, 47, 1200, 800))


def beside(left: Image.Image | None, right: Image.Image) -> Image.Image:
    if not left:
        return right
    left = left.resize((round(left.width * right.height / left.height), right.height))
    sheet = Image.new("RGB", (left.width + right.width + 12, right.height), "#fff")
    sheet.paste(left, (0, 0))
    sheet.paste(right, (left.width + 12, 0))
    return sheet


def black_corners(page: Page, picture: Image.Image) -> int:
    """Pure black points beside the panel's round corners. The scene has to show there."""
    left, top, right, bottom, *rounds = page.evaluate(
        """() => { const panel = document.querySelector('.panel'), r = panel.getBoundingClientRect(), s = getComputedStyle(panel);
          return [r.left, r.top, r.right, r.bottom, ...['TopLeft', 'TopRight', 'BottomLeft', 'BottomRight'].map((one) => parseFloat(s[`border${one}Radius`]))].map(Math.round) }"""
    )
    black = 0
    for at, size in enumerate(rounds):
        x, y = (right - size if at % 2 else left), (bottom - size if at > 1 else top)
        corner = picture.crop((x, y, x + size, y + size))
        black += sum(count for count, colour in corner.getcolors(size * size + 1) or [] if colour == (0, 0, 0))
    return black


def street_visible(picture: Image.Image) -> bool:
    """Detect a lost scene even when the canvas, name tag and controls still exist.

    In the phone connection fixtures the street sits below the name and above
    the sheet. An empty sky has almost no horizontal variation in that band.
    The flat and WebGL drawings both break it across many rows.
    """
    width, height = picture.size
    band = range(height * 18 // 100, height * 30 // 100)
    rows = 0
    for y in band:
        line = picture.crop((width // 8, y, width * 7 // 8, y + 1))
        if any(high - low > 18 for low, high in line.getextrema()):
            rows += 1
    return rows >= len(band) // 3


def main() -> int:
    base, out = sys.argv[1], pathlib.Path(sys.argv[2])
    drawn = pathlib.Path(sys.argv[3]) if len(sys.argv) > 3 else pathlib.Path("/nowhere")
    wanted = sys.argv[4:] or [name for name in SHOTS if not name.startswith("kept-")]
    out.mkdir(parents=True, exist_ok=True)
    wrong = []
    with sync_playwright() as play:
        browser = play.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--use-angle=gl-egl", "--ignore-gpu-blocklist"])
        for size, (width, height) in SIZES.items():
            for name in wanted:
                address, holds, presses = SHOTS[name]
                context = browser.new_context(viewport={"width": width, "height": height}, has_touch=bool(size), device_scale_factor=1)
                context.add_cookies([{"name": "fake", "value": quote(json.dumps({**holds, "shot": name + size})), "url": base}])
                page = context.new_page()
                page.on("console", lambda message, name=name: message.type == "error" and wrong.append(f"{name}: {message.text}"))
                page.on("pageerror", lambda error, name=name: wrong.append(f"{name}: {error}"))
                page.goto(base + address)
                page.wait_for_selector("h1")
                page.wait_for_timeout(1200)
                for press in presses:
                    if press == 0:
                        page.locator("main .row").first.click()
                        page.wait_for_timeout(600)
                        continue
                    if isinstance(press, tuple):
                        page.get_by_label(press[0]).first.fill(press[1])
                        page.wait_for_timeout(300)
                        continue
                    main = page.locator("main")
                    found = main.get_by_role("button", name=press)
                    for role in ("link", "radio"):
                        found = found.or_(main.get_by_role(role, name=press))
                    # A switch is pressed by its words. Its own box is one hidden point.
                    found = found if found.count() else main.get_by_text(press)
                    found.first.click(timeout=5000)
                    page.wait_for_timeout(600)
                page.mouse.move(width - 2, height - 2)
                page.wait_for_timeout(2600)
                said = page.inner_text("body")
                wrong += [f"{name}{size}: says {word}" for word in ("undefined", "NaN", "null", "{{") if word in said]
                if page.evaluate("document.documentElement.scrollWidth > innerWidth || document.documentElement.scrollHeight > innerHeight"):
                    wrong.append(f"{name}{size}: the page itself scrolls")
                small = page.evaluate(
                    """() => [...document.querySelectorAll('a, button, input, summary')].filter((e) => { const r = e.getBoundingClientRect(); return r.width && (r.height < 43.5 || r.width < 43.5) && !e.closest('.slot, label, .segments, .skip') }).map((e) => (e.textContent || e.ariaLabel || e.className).trim().slice(0, 30) + ' ' + Math.round(e.getBoundingClientRect().width) + 'x' + Math.round(e.getBoundingClientRect().height))"""
                )
                wrong += [f"{name}{size}: small target {one}" for one in small]
                page.screenshot(path=out / f"{name}{size}.png")
                picture = Image.open(out / f"{name}{size}.png").convert("RGB")
                if size and name in {"invite-windows", "approve", "invite-line"} and not street_visible(picture):
                    wrong.append(f"{name}{size}: the street above the panel is blank")
                if black := black_corners(page, picture):
                    wrong.append(f"{name}{size}: {black} black points beside the panel's corners")
                beside(design(drawn, name, size), picture).save(out / f"{name}{size}-beside.jpg", quality=88)
                context.close()
        browser.close()
    print("\n".join(dict.fromkeys(wrong)) or "nothing wrong")
    return 1 if wrong else 0


if __name__ == "__main__":
    raise SystemExit(main())
