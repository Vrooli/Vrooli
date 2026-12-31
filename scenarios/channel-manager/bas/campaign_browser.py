"""Run via TestCampaignBrowser with an isolated database and a built UI."""

import os, sys, re, json
from pathlib import Path
from playwright.sync_api import sync_playwright

out = Path(os.environ["CHANNEL_BROWSER_PROOF"])
out.mkdir(parents=True, exist_ok=True)
base = sys.argv[1]
errors = []
photos = (
    sorted(Path(os.environ.get("CHANNEL_BROWSER_PHOTOS", "")).glob("*.jpg"))
    if os.getenv("CHANNEL_BROWSER_PHOTOS")
    else []
)
axe = os.environ.get("CHANNEL_AXE")
audits = {}
pw = sync_playwright().start()
browser = pw.chromium.launch(channel="chrome", args=["--no-sandbox"])


def device(width, height):
    size = dict(width=width, height=height)
    ctx = browser.new_context(
        viewport=size, record_video_dir=out, record_video_size=size
    )
    if photos:
        ctx.route(
            "https://covers.example/*",
            lambda route: route.fulfill(
                path=photos[int(route.request.url.split("/")[-1])],
                content_type="image/jpeg",
            ),
        )
    if axe:
        ctx.add_init_script(path=axe)
    page = ctx.new_page()
    page.set_default_timeout(3500)
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on(
        "response",
        lambda r: (
            print(
                r.status,
                r.url,
                r.text()[:240] if "/workspace" in r.url and r.status >= 400 else "",
                flush=True,
            )
            if r.status >= 400
            else None
        ),
    )
    return ctx, page


ctx, p = device(1440, 940)


def shot(name):
    if "instagram" in name:
        p.wait_for_function(
            "document.querySelectorAll('.socialItem img').length===6 && [...document.querySelectorAll('.socialItem img')].every(i=>i.naturalWidth>0)"
        )
    p.wait_for_timeout(800)
    p.screenshot(path=out / (name + ".png"))
    assert p.evaluate("document.documentElement.scrollWidth<=innerWidth"), name
    if axe:
        audits[name] = p.evaluate(
            """async()=> (await axe.run({runOnly:{type:'tag',values:['wcag2a','wcag2aa','wcag21aa']}})).violations.map(v=>[v.id,v.impact,v.nodes.map(n=>[n.target,n.failureSummary])])"""
        )
        (out / "accessibility.json").write_text(json.dumps(audits, indent=2))
    assert not errors, errors
    assert not p.locator(".sync.issue").count()


def click(name):
    p.get_by_role("button", name=name, exact=True).filter(visible=True).first.click()
    p.wait_for_timeout(240)


def fill(name, value):
    p.get_by_label(name, exact=True).last.fill(value)


def nav(name):
    p.locator("nav:visible").get_by_text(name, exact=True).first.click()
    p.wait_for_timeout(240)


def finish(label):
    video = p.video
    ctx.close()
    video.save_as(out / (label + ".webm"))
    video.delete()


try:
    p.route("**/api/v1/workspace", lambda route: route.abort(), times=1)
    p.goto(base)
    p.get_by_role("button", name="Try again").wait_for()
    shot("offline")
    click("Try again")
    p.locator(".boarding").wait_for()
    shot("welcome")
    p.get_by_text("Make a sale", exact=True).click()
    click("Continue")
    fill("Campaign name", "Aquila launch")
    fill("Destination", "https://vrooli.com/apps/aquila")
    click("Continue")
    p.get_by_role("button", name=re.compile("LinkedIn")).click()
    click("Continue")
    shot("summary")
    click("Open workspace")
    shot("first-day")
    click("Write a draft")
    p.locator("textarea").first.fill(
        "What happens if your payment succeeds but the receipt never arrives? Try the Aquila example to see how retries work."
    )
    fill("Post title", "The double charge")
    shot("composer")
    click("Save draft")
    click("Set up LinkedIn")
    fill("Public account name", "Vrooli")
    click("Continue")
    fill("Dedicated browser profile", "Launch team")
    fill("Region", "US")
    fill("Ownership check reference", "QA-421")
    p.get_by_role("checkbox").check()
    click("Finish manual setup")
    shot("today")
    nav("Planner")
    p.get_by_text("The double charge", exact=True).first.click()
    click("Approve & schedule")
    shot("planner")
    p.get_by_text("The double charge", exact=True).first.click()
    click("Manual handoff")
    fill("Public URL or platform receipt", "https://www.linkedin.com/posts/aquila-001")
    tagged = p.locator("dialog .bubble").last.inner_text().split()[-1]
    assert "utm_medium=cm-" in tagged
    shot("handoff")
    click("Record publication")
    shot("published")
    p.reload()
    p.get_by_text("Published", exact=True).filter(visible=True).first.wait_for()
    nav("Inbox")
    shot("inbox")
    click("Check replies")
    fill("Public name", "Maya Chen")
    fill("Comment", "Can I test my code before buying?")
    fill("Comment link", "https://www.linkedin.com/posts/aquila-comment-101")
    click("Import reply")
    shot("conversation")
    fill(
        "Reply",
        "Hi Maya! Yes, the example project lets you compare the two retries before buying.",
    )
    click("Review reply")
    shot("review-reply")
    fill(
        "Public URL or platform receipt",
        "https://www.linkedin.com/posts/aquila-response-102",
    )
    click("Record publication")
    shot("resolved")
    nav("Results")
    post = p.request.get(base + "/api/v1/workspace").json()["state"]["s"]["posts"][0]
    assert "utm_content=" + str(post["id"]) in tagged
    for kind, field, value in [
        ("views", "count", "8420"),
        ("visit", "taggedUrl", tagged),
        ("activation", "visit", "visit-01"),
        ("order", "visit", "visit-01"),
    ]:
        click("Record event")
        p.locator("dialog select").first.select_option(kind)
        p.locator(f"dialog [name={field}]").fill(value)
        p.locator("dialog [name=ref]").fill(kind + "-01")
        p.locator("dialog .primary").last.click()
        p.locator("dialog[open]").wait_for(state="hidden")
        p.wait_for_timeout(400)
    p.get_by_text("1 of 1", exact=True).first.wait_for()
    shot("results")
    nav("Accounts")
    p.locator(".accRow").first.click()
    shot("profile")
    if len(photos) >= 6:
        click("Add account")
        click("Continue")
        fill("Public account name", "aquila")
        click("Continue")
        fill("Dedicated browser profile", "Launch team")
        fill("Region", "US")
        fill("Ownership check reference", "QA-422")
        p.locator("dialog input[type=checkbox]").last.check()
        click("Finish manual setup")
        state = p.request.get(base + "/api/v1/workspace").json()
        for i in range(5):
            state["state"]["s"]["posts"].append(
                dict(
                    id=100 + i,
                    a=1,
                    rev=1,
                    d=post["d"],
                    t="",
                    approx=True,
                    art=1,
                    external=True,
                    copy="Launch journal " + str(i),
                    name="Journal " + str(i),
                    st="Published",
                    receipt="https://instagram.com/p/Journal" + str(i) + "/",
                    mediaURL="https://covers.example/" + str(i),
                    alt="Journal cover " + str(i),
                )
            )
        result = p.request.put(base + "/api/v1/workspace", data=state)
        assert result.ok, result.text()
        p.reload()
        p.locator("aside .nt4").first.click()
        click("Add published post")
        fill("Public post link", "https://instagram.com/p/AquilaNews/")
        click("Check link")
        fill("What did you publish?", "Inside the Aquila launch")
        fill("Posted on", post["d"])
        fill("Public cover image (optional)", "https://covers.example/5")
        fill("Describe the cover", "Aquila launch journal")
        p.locator("dialog input[type=checkbox]").last.check()
        click("Add to profile")
        p.locator(".socialItem").nth(5).wait_for()
        shot("instagram")
    click("Open settings")
    shot("settings")
    click("My profile")
    click("Edit profile")
    fill("Display name", "Alex Rivera")
    click("Save profile")
    shot("private-profile")
    for section in [
        "Notifications",
        "Appearance",
        "Plan & credits",
        "Integrations",
        "Publishing",
        "Privacy & activity",
    ]:
        click("Overview")
        click(section)
        shot(section.split()[0].lower())
        if section == "Plan & credits":
            p.get_by_text("What would a task cost?", exact=True).click()
            p.get_by_text("Vrooli credits", exact=True).last.click()
            shot("cost-preview")
            p.keyboard.press("Escape")
    click("Overview")
    nav("Today")
    shot("dashboard")
    p.reload()
    p.get_by_text("Alex Rivera", exact=True).first.wait_for()
    state = p.request.get(base + "/api/v1/workspace").json()["state"]
    assert state["s"]["accounts"][0]["h"] == "Vrooli"
    assert state["s"]["msgs"][0]["sent"].startswith("Hi Maya")
    assert state["prefs"]["name"] == "Alex Rivera"
    finish("desktop")
    ctx, p = device(390, 844)
    p.goto(base)
    p.locator(".hero").wait_for()
    shot("phone-today")
    for name in ["Planner", "Inbox", "Results", "Accounts"]:
        nav(name)
        shot("phone-" + name)
    if photos:
        p.locator(".accRow").first.click()
        shot("phone-instagram")
    click("Menu")
    click("Settings")
    shot("phone-settings")
    click("Appearance")
    shot("phone-appearance")
    finish("phone")
    assert not any(audits.values()), audits
except Exception:
    print(errors, p.locator("body").inner_text()[-1400:], flush=True)
    p.screenshot(path=out / "error.png")
    raise
finally:
    browser.close()
    pw.stop()
