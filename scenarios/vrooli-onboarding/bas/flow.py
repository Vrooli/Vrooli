"""Use the screens as a person would, several paths at the same time.

    python3 bas/flow.py <address of the fixture server> [names or widths...]

Start the server first: node ui/scripts/fixture-server.mjs 4600 <folder of the build>
"""
import base64
import json
import os
import re
import sys
import time
import traceback
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import quote

from playwright.sync_api import Page, expect, sync_playwright

BASE = sys.argv[1]
OTHERS = [{"id": "mini", "name": "Mac mini"}, {"id": "office", "name": "Office PC", "level": 1, "limitedThere": True}]
BOOK = {"id": "book", "name": "MacBook", "asleep": 7}
RENTED = {"id": "rented", "name": "Rented computer", "rental": {"costPerHour": "$0.60", "costSoFar": "$1.80"}}


def title(page: Page, words: str) -> None:
    expect(page.locator("h1")).to_have_text(re.compile(words))


def button(page: Page, name: str):
    return page.get_by_role("button", name=re.compile(name)).first


def link(page: Page, name: str):
    return page.locator("main").get_by_role("link", name=re.compile(name)).first


def row(page: Page, name: str):
    return page.locator("main li").filter(has=page.get_by_role("link", name=re.compile(f"^{name}")))


def place(page: Page, name: str) -> None:
    page.locator("nav").get_by_role("link", name=name).click()


def no_line_starts_with_a_stop(page: Page) -> None:
    """The full stop after a marked part stands in the line of that part."""
    alone = page.evaluate("""() => [...document.querySelectorAll('.keep')].filter((keep) => {
      const mark = keep.querySelector('.slot')?.getBoundingClientRect(), stop = keep.lastChild;
      if (!mark || stop.nodeType !== Node.TEXT_NODE) return false;
      const range = document.createRange(); range.selectNodeContents(stop);
      return range.getBoundingClientRect().top >= mark.bottom - 2;
    }).map((keep) => keep.textContent)""")
    assert not alone, alone


def picked(page: Page) -> tuple[int, int]:
    """A spot in the picture that can be pressed."""
    page.wait_for_selector(".stage canvas")
    page.wait_for_timeout(2500)
    box = page.locator(".stage canvas").bounding_box()
    for down in range(2, 9):
        for right in range(4, 10):
            x, y = int(box["x"] + box["width"] * right / 10), int(box["y"] + box["height"] * down / 10)
            page.mouse.move(x, y)
            page.wait_for_timeout(40)
            over = page.evaluate("([x, y]) => { const e = document.elementFromPoint(x, y); return e?.tagName === 'CANVAS' && getComputedStyle(e).cursor === 'pointer'; }", [x, y])
            if over:
                return x, y
    raise AssertionError("nothing in the picture can be pressed")


def daily(page: Page) -> None:
    title(page, "All quiet")
    link(page, "^Aquila").click()
    title(page, "^Aquila$")
    assert page.evaluate("document.activeElement.tagName") == "H1"
    page.reload()
    title(page, "^Aquila$")
    page.go_back()
    title(page, "All quiet")


def picture(page: Page) -> None:
    x, y = picked(page)
    page.mouse.click(x, y)
    page.wait_for_url(re.compile("/app/|/apps"))
    page.go_back()
    title(page, "All quiet")


def library(page: Page) -> None:
    place(page, "Apps")
    row(page, "Nooch").get_by_role("button", name="When needed").click()
    page.get_by_role("menuitemradio", name=re.compile("Put away")).click()
    expect(row(page, "Nooch").get_by_role("button", name="Bring back")).to_be_visible()
    button(page, "^Undo").click()
    expect(row(page, "Nooch").get_by_role("button", name="When needed")).to_be_visible()


def by_keyboard(page: Page) -> None:
    place(page, "Apps")
    slot = row(page, "Pan").get_by_role("button", name="When needed")
    slot.focus()
    page.keyboard.press("Enter")
    expect(page.get_by_role("menuitemradio", name=re.compile("When needed"))).to_be_focused()
    page.keyboard.press("ArrowUp")
    page.keyboard.press("Enter")
    expect(row(page, "Pan").get_by_role("button", name="Always on")).to_be_visible()


def adding(page: Page) -> None:
    link(page, "Get another app").click()
    page.get_by_role("searchbox").fill("alerts")
    link(page, "^Chimesail").click()
    title(page, "^Chimesail$")
    button(page, "Add Chimesail").click()
    title(page, "Moved in")
    link(page, "Go home").click()
    expect(link(page, "^Chimesail")).to_be_visible()


def one_plan(page: Page) -> None:
    """What cannot be undone by one press is shown first, also after a reload. So is what an agent asks for by a link."""
    page.goto(BASE + "/app/pan")
    page.get_by_text("More about Pan").click()
    button(page, "Remove").click()
    title(page, "Is this right")
    page.reload()
    title(page, "Is this right")
    button(page, "Leave it as it is").click()
    title(page, "Pan")
    wishes = base64.urlsafe_b64encode(b'[{"setMode":{"appId":"pan","mode":"MODE_ALWAYS_ON"}}]').decode().rstrip("=")
    page.goto(BASE + "/plan?wishes=" + wishes)
    title(page, "Is this right")
    expect(page.get_by_text("Somebody proposed this. Nothing has happened yet.")).to_be_visible()
    button(page, "Yes, do it").click()
    title(page, "^Done")


def added_by_link(page: Page) -> None:
    """Another app of ours sends a person here to get an app: one that is not here yet, and one nobody knows."""
    def ask(app: str) -> None:
        wishes = base64.urlsafe_b64encode(json.dumps([{"addApp": {"appId": app}}]).encode()).decode().rstrip("=")
        page.goto(BASE + "/plan?wishes=" + wishes)

    ask("nobody-knows")
    title(page, "This cannot be done yet")
    expect(page.get_by_text('There is no app called "nobody-knows" here.')).to_be_visible()
    button(page, "Go home").click()
    title(page, "All quiet")
    ask("chimesail")
    title(page, "Is this right")
    button(page, "Yes, do it").click()
    title(page, "Done|Moved in")
    page.goto(BASE + "/app/chimesail")
    expect(page.get_by_text("More about Chimesail")).to_be_visible()


def standing_still(page: Page) -> None:
    """Nobody does anything for a minute. Every question for news is answered, also with our own server in between."""
    answers: list[int] = []
    page.on("response", lambda response: response.url.endswith("/AwaitChange") and answers.append(response.status))
    page.wait_for_timeout(62_000)
    assert len(answers) >= 5 and set(answers) == {200}, answers


def trouble(page: Page) -> None:
    title(page, "One thing for you")
    link(page, "Records stopped").click()
    button(page, "Start it again").click()
    title(page, "All good again")
    place(page, "Home")
    title(page, "All quiet")


def parts(page: Page) -> None:
    page.goto(BASE + "/apps/parts/speech")
    button(page, "Turn off").click()
    expect(page.get_by_text("Pan cannot work without it, so it goes to the attic too.")).to_be_visible()
    button(page, "Put away Pan and turn Speech off").click()
    button(page, "Turn on").click()
    expect(page.get_by_text("Speech is on again.")).to_be_visible()


def many(page: Page) -> None:
    place(page, "Apps")
    page.get_by_role("searchbox").fill("vega")
    link(page, "^Vega").click()
    title(page, "^Vega$")
    page.go_back()
    expect(page.get_by_role("searchbox")).to_have_value("vega")
    page.get_by_role("searchbox").fill("")
    expect(page.locator("main li")).not_to_have_count(500)
    slowest = page.evaluate(
        """async () => {
          const box = document.querySelector('main input[type=search], main [role=searchbox], main input');
          const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
          let worst = 0;
          for (const word of ['v', 've', 'veg', 've', 'v', '']) {
            const start = performance.now();
            set.call(box, word); box.dispatchEvent(new Event('input', { bubbles: true }));
            await new Promise((done) => requestAnimationFrame(() => setTimeout(done)));
            worst = Math.max(worst, performance.now() - start);
          }
          return worst;
        }"""
    )
    assert slowest < 400, f"typing takes {slowest:.0f} ms"


def scrolling(page: Page) -> None:
    """The picture takes no scroll away from the card."""
    place(page, "Apps")
    page.wait_for_timeout(1500)
    panel = page.get_by_test_id("shell-panel")
    box = panel.bounding_box()
    page.mouse.move(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)
    page.mouse.wheel(0, 400)
    page.wait_for_timeout(500)
    moved = page.evaluate("Math.max(...[...document.querySelectorAll('*')].map((e) => e.scrollTop))")
    assert moved > 0, "the card does not scroll"
    assert page.evaluate("scrollY") == 0


def world(page: Page) -> None:
    page.goto(BASE + "/world")
    # The bar a phone draws above the page goes on where the sky ends.
    for light, top in (("Day", "#4c93d0"), ("Night", "#16193f")):
        button(page, f"^{light}$").click()
        expect(page.locator("meta[name=theme-color]")).to_have_attribute("content", top)
    button(page, "Castle").click()
    button(page, "Stay the night").click()
    expect(page.get_by_text(re.compile("Yours until morning"))).to_be_visible()
    place(page, "Home")
    link(page, "The castle goes home").click()
    button(page, "Send it home").click()
    expect(page.get_by_text(re.compile("Yours until morning"))).to_have_count(0)


def computers(page: Page) -> None:
    """Only to look at one, and a whole visit to another. The computer that is asked is always the one in the address."""
    place(page, "Computers")
    link(page, "^Office PC").click()
    title(page, "Office PC")
    place(page, "Apps")
    assert "target=office" in page.url
    page.reload()
    expect(page.get_by_text("You may only look.")).to_be_visible()
    assert page.locator("main .slot.row-slot:not([disabled])").count() == 0
    place(page, "Computers")
    link(page, "^Mac mini").click()
    title(page, "Mac mini")
    place(page, "Apps")
    button(page, "When needed").click()
    page.get_by_role("menuitemradio", name=re.compile("Always on")).click()
    expect(page.get_by_text(re.compile("now starts with the computer"))).to_be_visible()
    page.goto(BASE + "/apps")
    expect(button(page, "When needed")).to_be_visible()


def asleep(page: Page) -> None:
    """What is asked of a sleeping computer waits, and can be taken away."""
    page.goto(BASE + "/apps?target=book")
    expect(page.get_by_text("MacBook sleeps. Changes wait until it wakes.")).to_be_visible()
    button(page, "When needed").click()
    page.get_by_role("menuitemradio", name=re.compile("Always on")).click()
    expect(page.get_by_text("This waits until MacBook wakes.")).to_be_visible()
    page.goto(BASE + "/computers/book")
    button(page, "^Take away").click()
    expect(page.get_by_text("Waits until MacBook wakes")).to_have_count(0)


def joining(page: Page) -> None:
    """Check the three words and start with look-only access."""
    place(page, "Computers")
    link(page, "^Garage PC wants to join").click()
    expect(page.get_by_text("river", exact=True)).to_be_visible()
    expect(page.get_by_role("radio", name="Look only")).to_be_checked()
    button(page, "Yes, same words").click()
    title(page, "Your computers")
    expect(link(page, "^Garage PC")).to_be_visible()


def moving(page: Page) -> None:
    page.goto(BASE + "/app/pan")
    page.get_by_text("More about Pan").click()
    link(page, "Move to another computer").click()
    expect(page.get_by_text("What it knows and its rules")).to_be_visible()
    expect(page.get_by_text("Gmail goes along, encrypted")).to_be_visible()
    button(page, "^Move it$").click()
    title(page, "Pan lives on Mac mini now")
    link(page, "See it on Mac mini").click()
    assert "target=mini" in page.url


def limiting(page: Page) -> None:
    """A limit is set and lifted from here. Nobody is asked over there."""
    page.goto(BASE + "/computers/mini")
    button(page, "^Do anything$").click()
    page.get_by_role("menuitemradio", name="Look only").click()
    expect(page.get_by_text("On Mac mini you may now: Look only.")).to_be_visible()
    page.goto(BASE + "/apps?target=mini")
    button(page, "^Lift the limit$").click()
    expect(page.get_by_text("All of this happens on Mac mini.")).to_be_visible()
    expect(link(page, "Ask for more")).to_have_count(0)


def giving_back(page: Page) -> None:
    """It says that a rental is gone only when its provider says so."""
    page.goto(BASE + "/computers/rented")
    button(page, "Give it back").click()
    button(page, "Delete Rented computer").click()
    title(page, "It is gone")
    link(page, "Good").click()
    title(page, "Your computers")
    expect(link(page, "^Rented computer")).to_have_count(0)


def pasting(page: Page) -> None:
    """A key goes to one address only, after the yes, and stays nowhere."""
    secret, sent = "sk-or-made-up-1234", []
    page.on("request", lambda request: secret in (request.post_data or "") + request.url and sent.append(request.url))
    place(page, "Keys")
    link(page, "Paste a key").click()
    page.get_by_label("Paste it here").fill(secret)
    save = button(page, "Save for OpenRouter")
    expect(save).to_be_visible()
    assert not sent, f"sent before the yes: {sent}"
    save.click()
    expect(page.get_by_text("OpenRouter works.")).to_be_visible()
    title(page, "^OpenRouter$")
    assert [url.rsplit("/", 1)[1] for url in sent] == ["ProvisionCredential"], sent
    kept = page.evaluate("document.documentElement.outerHTML + location.href + JSON.stringify(history.state) + JSON.stringify({ ...localStorage, ...sessionStorage })")
    assert secret not in kept
    button(page, "Show it once").click()
    button(page, "^Show it$").click()
    expect(page.get_by_text(secret)).to_be_visible()
    button(page, "Hide it").click()
    expect(page.get_by_text(secret)).to_have_count(0)


def asked_for_a_key(page: Page) -> None:
    """Another app sends a person here for one key, and gets them back with how it went."""
    page.goto(f"{BASE}/keys/voices/value?back=" + quote("/apps/more?step=2"))
    expect(link(page, "^Not now$")).to_have_attribute("href", "/apps/more?step=2&key=none")
    page.get_by_label("Paste it here").fill("sk-or-made-up-1234")
    button(page, "Save for OpenRouter").click()
    link(page, "^Back to Pan$").click()
    page.wait_for_url("**/apps/more?step=2&key=works")
    page.goto(f"{BASE}/keys/agent/value?back=" + quote("//example.com"))
    title(page, "Claude Code")
    expect(link(page, "^Back")).to_have_count(0)


def answering(page: Page) -> None:
    """Setup left a question open: Home leads to it, a wrong answer is said, and the passphrase travels in one request only."""
    sent = []
    page.on("request", lambda request: sent.append((request.url, request.post_data or "")))
    page.goto(BASE + "/")
    link(page, "Vrooli has a question for you").click()
    title(page, "Studio PC")
    page.get_by_label("Type it here").fill("not-the-one")
    assert button(page, "^Open$").evaluate("(one) => { one.scrollIntoView({ block: 'nearest' }); const { left, top, width, height } = one.getBoundingClientRect(); return one.contains(document.elementFromPoint(left + width / 2, top + height / 2)); }"), "something lies over the answer"
    button(page, "^Open$").click()
    expect(page.get_by_text("That didn't open your saved keys")).to_be_visible()
    expect(page.get_by_label("Type it here")).to_have_value("")
    page.get_by_label("Type it here").fill(" made-up words ")
    page.keyboard.press("Enter")
    expect(page.get_by_role("heading", name="Open your saved keys")).to_have_count(0)
    place(page, "Home")
    expect(link(page, "Vrooli has a question for you")).to_have_count(0)
    for secret in ("not-the-one", "made-up words"):
        assert [url.rsplit("/", 1)[-1] for url, body in sent if secret in url or secret in body] == ["ResolveOperatorInputs"], secret
        assert secret not in page.evaluate("JSON.stringify([location.href, history.state, {...localStorage}, {...sessionStorage}])")


def signing_in(page: Page) -> None:
    """The website asks who it is. Here is only the way there, and the answer."""
    place(page, "Rules")
    link(page, "^Your account$").click()
    button(page, "^Sign in$").click()
    title(page, "Type this code")
    expect(page.get_by_text("KITE-4821")).to_be_visible()
    title(page, "You are signed in")
    button(page, "Sign out").click()
    title(page, "Sign in to vrooli.com")


def supporting(page: Page) -> None:
    """One payment on the website, and every world is open. Nobody asks again."""
    page.goto(BASE + "/world")
    button(page, "Castle").click()
    link(page, "^Support Vrooli$").click()
    title(page, "Help us keep building")
    pay = link(page, "Support with")
    expect(pay).to_have_attribute("href", "https://site.example/pay/1")
    with page.expect_popup() as paying:
        pay.click()
    paying.value.close()
    button(page, "Look again").click()
    title(page, "Thank you")
    link(page, "Try the others").click()
    expect(page.get_by_text("You support Vrooli. All of it is open.")).to_be_visible()
    expect(link(page, "^Support Vrooli$")).to_have_count(0)


def morning_after(page: Page) -> None:
    title(page, "Good morning|Welcome back")
    button(page, "That was nice").click()
    title(page, "All quiet")
    page.reload()
    title(page, "All quiet")


def permissions(page: Page) -> None:
    page.goto(BASE + "/keys/who")
    button(page, "Keys on other computers").click()
    button(page, "Take back").click()
    button(page, "Take back").click()
    expect(page.get_by_text(re.compile("no longer has Gmail"))).to_be_visible()


def house_rules(page: Page) -> None:
    place(page, "Rules")
    button(page, "on Sundays at 04:00").click()
    page.get_by_role("menuitemradio", name=re.compile("When I say so")).click()
    expect(button(page, "when I say so")).to_be_visible()
    button(page, "^Undo").click()
    expect(button(page, "on Sundays at 04:00")).to_be_visible()
    page.get_by_role("searchbox").fill("memory max")
    link(page, "^Agent session containment").click()
    page.get_by_role("textbox", name="Memory max percent").fill("70")
    button(page, "^Save$").click()
    expect(page.get_by_text("Saved.")).to_be_visible()
    page.go_back()
    expect(page.get_by_role("searchbox")).to_have_value("memory max")


def ways_out(page: Page) -> None:
    page.goto(BASE + "/rules/recovery")
    button(page, "Practise it").click()
    title(page, "Practising")
    page.goto(BASE + "/rules/leaving")
    title(page, "Take Vrooli off")
    expect(page.get_by_text("vrooli uninstall --plan")).to_be_visible()
    assert page.get_by_role("button", name=re.compile("Take it off|Remove")).count() == 0
    page.goto(BASE + "/rules/copy")
    with page.expect_download() as saved:
        button(page, "Save as a file").click()
    text = open(saved.value.path(), encoding="utf-8").read()
    assert json.loads(text)["apps"] and "secret" not in text


def nowhere_kept(page: Page, *secrets: str) -> None:
    """Not in the address, the title, the history, or anything the browser stores for this page."""
    kept = page.evaluate(
        """async () => {
          const found = [location.href, document.title, JSON.stringify(history.state), JSON.stringify({ ...localStorage, ...sessionStorage }), document.cookie];
          for (const name of await caches.keys()) for (const one of await (await caches.open(name)).keys()) found.push(one.url, await (await caches.match(one)).text());
          for (const { name, version } of await indexedDB.databases()) found.push(name + version);
          return found.join('\\n');
        }"""
    )
    for secret in secrets:
        assert secret not in kept


def recovery_sheet(page: Page) -> None:
    """The sheet is made at a press. Its words are shown once, and the file is saved here."""
    page.goto(BASE + "/rules/recovery")
    link(page, "Print the sheet").click()
    button(page, "Make it").click()
    words = page.locator(".secret").first.inner_text()
    assert re.fullmatch(r"([A-Z2-7]{4}-){5}[A-Z2-7]{4}", words)
    name = re.search(r"\S+\.recovery", page.locator(".paper").inner_text())[0]
    nowhere_kept(page, words, name)
    with page.expect_download() as saved:
        button(page, "Save the file").click()
    assert saved.value.suggested_filename.endswith(".recovery")
    page.emulate_media(media="print")
    expect(page.locator(".paper")).to_be_visible()
    expect(page.locator("nav").first).to_be_hidden()
    for sort in ("nav", ".top", ".acts", ".back", "canvas"):
        assert not any(one.is_visible() for one in page.locator(sort).all()), sort
    page.emulate_media(media="screen")
    link(page, "If this computer dies").click()
    nowhere_kept(page, words, name)
    assert name not in page.content()
    assert words not in page.content() and words not in page.url


def bringing(page: Page) -> None:
    """One yes, and the old computer's apps arrive one after another. It can be stopped."""
    page.goto(BASE + "/computers")
    link(page, "Bring the old house along").click()
    link(page, "^Mac mini").click()
    title(page, "Bring Mac mini along")
    button(page, "^Bring it$").click()
    title(page, "Mac mini is coming")
    button(page, "Stop after this one").click()
    expect(button(page, "^Go on$")).to_be_visible()


def first_day(page: Page) -> None:
    page.wait_for_url(re.compile("/welcome$"))
    title(page, "Put this computer to work")
    assert page.locator("nav").count() == 0
    link(page, "Look around").click()
    title(page, "Plenty of room")
    link(page, "Choose what moves in").click()
    button(page, "^Fix my code").click()
    button(page, "^Type by talking").click()
    button(page, "^Next").click()
    title(page, "Aquila and Pan move in")
    page.reload()
    title(page, "Aquila and Pan move in")
    no_line_starts_with_a_stop(page)
    button(page, "^on Sundays").click()
    page.get_by_role("menuitemradio", name=re.compile("Every night")).click()
    button(page, "^Move in").click()
    title(page, "Moved in")
    link(page, "Give Aquila its first job").click()
    a_job(page)


def a_job(page: Page) -> None:
    if "/job" not in page.url:
        page.goto(BASE + "/app/aquila/job")
    title(page, "Run the tests in")
    button(page, "^Start").click()
    title(page, "3 broke. 3 fixed.")
    page.get_by_text("cart/total.ts").first.click()
    expect(page.locator("main")).to_contain_text("round2(sum")
    page.reload()
    title(page, "3 broke. 3 fixed.")
    button(page, "Keep the fixes").click()
    title(page, "Same again")
    button(page, "Yes, do that").click()
    title(page, "All quiet")
    page.goto(BASE + "/app/aquila")
    expect(page.get_by_text(re.compile("Every night at 02:00"))).to_be_visible()


def drawn_flat(page: Page) -> None:
    """A computer without a graphics chip gets a flat drawing, and the same product."""
    page.wait_for_selector(".vhw-flat svg, svg.vhw-flat")
    library(page)
    place(page, "Home")
    adding(page)


def no_picture(page: Page) -> None:
    """The picture never arrives. Every row still works."""
    page.route(re.compile(r"/assets/react-.*\.js$"), lambda route: route.abort())
    page.goto(BASE + "/world")
    title(page, "No picture here")
    drawn = page.locator(".stage canvas")
    expect(drawn).to_have_count(0)
    library(page)
    place(page, "Home")
    adding(page)


FLOWS = {
    daily: {}, picture: {}, library: {}, by_keyboard: {}, adding: {}, one_plan: {}, added_by_link: {}, standing_still: {},
    trouble: {"apps": 100, "trouble": True}, parts: {}, many: {"apps": 500}, scrolling: {"apps": 100},
    world: {}, pasting: {}, asked_for_a_key: {}, answering: {"question": "passphrase"}, signing_in: {"code": True, "signIn": "yes", "slow": True}, morning_after: {"night": {"house": "castle", "place": "clouds", "light": 1}}, supporting: {"amounts": True, "signedIn": True, "paid": True}, permissions: {"others": OTHERS}, house_rules: {}, ways_out: {}, first_day: {"apps": 0}, a_job: {}, computers: {"others": OTHERS}, asleep: {"others": [BOOK]}, joining: {"others": OTHERS, "knocks": True}, moving: {"others": OTHERS}, limiting: {"others": OTHERS}, giving_back: {"others": [RENTED]}, recovery_sheet: {}, bringing: {"others": OTHERS}, drawn_flat: {}, no_picture: {},
}


def run(job) -> str:
    flow, width, height = job
    lights = ["--disable-gpu", "--disable-3d-apis"] if flow is drawn_flat else ["--use-angle=gl-egl", "--ignore-gpu-blocklist"]
    wrong: list[str] = []
    with sync_playwright() as play:
        browser = play.chromium.launch(executable_path="/usr/bin/google-chrome", args=lights)
        context = browser.new_context(viewport={"width": width, "height": height}, has_touch=width < 700, service_workers="block")
        context.add_cookies([{"name": "fake", "value": quote(json.dumps({**FLOWS[flow], "flow": f"{flow.__name__}{width} {time.time()}"})), "url": BASE}])
        page = context.new_page()
        page.set_default_timeout(15000)
        page.on("pageerror", lambda error: wrong.append(str(error)))
        page.on("console", lambda message: message.type == "error" and flow not in (drawn_flat, no_picture) and wrong.append(message.text))
        try:
            page.goto(BASE + "/")
            page.wait_for_selector("h1")
            flow(page)
            said = "ok" if not wrong else f"errors {wrong[:3]}"
        except Exception as error:  # one broken path must not hide the others
            line = [step for step in traceback.extract_tb(error.__traceback__) if step.filename == __file__][-1]
            said = f"FAIL line {line.lineno}: {line.line} | {str(error)[:300]} | at {page.url} | {wrong[:3]}"
        browser.close()
    return f"{flow.__name__} {width}: {said}"


def main() -> int:
    wanted = sys.argv[2:]
    jobs = [(flow, width, height) for flow in FLOWS for width, height in ((1440, 900), (390, 844))]
    jobs = [job for job in jobs if not wanted or job[0].__name__ in wanted or str(job[1]) in wanted]
    if not jobs:
        raise SystemExit("No matching browser flows.")
    workers = max(1, int(os.environ.get("ONBOARDING_BROWSER_WORKERS", 4)))
    passed = True
    with ThreadPoolExecutor(workers) as pool:
        for line in pool.map(run, jobs):
            print(line, flush=True)
            passed = passed and line.endswith(": ok")
    return 0 if passed else 1


if __name__ == "__main__":
    raise SystemExit(main())
