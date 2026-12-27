"""Check first-run, owner actions, export, guest and trash in a disposable home install."""
import base64
from io import BytesIO
from PIL import Image
from playwright.sync_api import expect
from browser import API, CHROME, URL, page_for, ready, sync_playwright, requests


def button(page, name):
    return page.get_by_role("button", name=name, exact=True)


def tile(page, name):
    return page.locator(".photo-open").and_(button(page, name))


def cliff_ideas(page):
    """The server-rendered print starts with an original-sized placeholder."""
    button(page, "A little warmer").wait_for()
    preview = button(page, "Lino print").locator('img[src^="blob:"]')
    preview.wait_for()
    preview.evaluate("image => image.decode()")


def picture(page, name, color):
    payload = page.evaluate("""color=>{
      const c = document.createElement("canvas")
      c.width=720;c.height=480
      const pen=c.getContext('2d')
      pen.fillStyle=color;pen.fillRect(0,0,720,480)
      pen.fillStyle="#fcd964";pen.fillRect(25,25,325,166)
      return c.toDataURL().split(',')[1]
    }""", color)
    return {"name":name+".png","mimeType":"image/png","buffer":base64.b64decode(payload)}


def enter(page):
    page.goto(URL)
    page.get_by_role("heading",name="Your photos, at home").wait_for()
    page.get_by_role("button",name="My phone").click()
    page.get_by_role("heading",name="Look for people and pets?").wait_for()


def bring_in(page):
    enter(page)
    button(page, "Not now").click()
    files=[picture(page, title, tone) for title, tone in [("Bay","#01836e"), ("Rock","#704031"), ("Lake","#053894")]]
    page.locator("input[type=file]").set_input_files(files)
    tile(page,"Lake").wait_for()
    expect(page.locator(".photo-open")).to_have_count(3,timeout=10000)
    lib=requests.get(API+"/library/libraries", timeout=5).json()["libraries"][0]["id"]
    return API+"/library/libraries/"+lib


def check_export(page):
    button(page,"Send out").click()
    page.get_by_role("button",name="Square post").click()
    with page.expect_response(lambda r:r.url.endswith("/safety/send")) as result, page.expect_download() as download:
        button(page,"Save to Downloads").click()
    assert result.value.status==200
    assert result.value.headers["x-decision-id"]
    content=download.value.path().read_bytes()
    with Image.open(BytesIO(content)) as image:
        assert image.format=="JPEG" and image.size==(1080,1080)
        assert not image.getexif() and not image.info.get("xmp")
    print("Square download",len(content),"bytes, no identifying metadata",flush=True)


def private_and_trash(page, lib):
    tile(page, "Rock").click()
    photo=page.url.split("/")[-1]
    button(page, "Details").click()
    page.get_by_text("Notes, rating and categories").click()
    note = page.get_by_role("textbox", name="Note", exact=True)
    note.fill("From the lake")
    with page.expect_response(lambda r:r.request.method=="PATCH" and r.url.endswith("/assets/review/batch")):
        note.blur()
    button(page, "Favourite").click()
    expect(button(page, "Favourite")).to_have_attribute("aria-pressed","true",timeout=10000)
    review=requests.get(lib+"/assets/"+photo+"/review",timeout=5).json()["review"]
    assert review["favorite"] and review["note"]=="From the lake"
    button(page, "Move to Private").click()
    expect(page.locator(".photo-open")).to_have_count(2)
    expect(tile(page, "Rock")).to_have_count(0)
    tile(page, "Bay").click()
    check_export(page)
    button(page, "Move to trash").click()
    expect(page.locator(".photo-open")).to_have_count(1)
    button(page, "Undo").click()
    tile(page, "Bay").click()
    button(page, "Move to trash").click()
    expect(page.locator(".photo-open")).to_have_count(1)
    page.get_by_role("link", name="Collections").click()
    page.get_by_role("link", name="Trash").click()
    tile(page, "Bay").wait_for()
    button(page, "Empty").click()
    button(page, "Delete permanently").click()
    page.get_by_role("heading",name="The trash is empty").wait_for()
    assert requests.get(lib+"/summary", timeout=4).json()["trash"]==0
    print("Review, favourite, private, undo and permanent delete passed",flush=True)
    return photo


def guest(page, lib, hidden):
    page.get_by_role("link", name="Settings").click()
    button(page,"Start Guest view").click()
    page.get_by_label("6–12 digit code").fill("912458")
    page.locator("dialog .solid").click()
    button(page, "Leave guest view").wait_for()
    page.reload()
    expect(page.locator(".photo-open")).to_have_count(1)
    assert not page.get_by_role("link", name="Settings").count()
    assert requests.get(lib+"/assets/"+hidden+"/details", timeout=5).status_code in (403,404)
    assert requests.get(lib+"/assets/"+hidden, timeout=5).status_code in (403,404)
    button(page, "Leave guest view").click()
    page.get_by_label("6–12 digit code").fill("912458")
    page.locator("dialog .solid").click()
    page.get_by_role("link", name="Settings").wait_for()
    page.get_by_role("link", name="Collections").click()
    page.get_by_role("link", name="Private").click()
    tile(page, "Rock").click()
    if button(page, "Show this photo").is_visible(): button(page, "Show this photo").click()
    button(page, "Details").click()
    button(page, "Return to Photos").click()
    expect(tile(page, "Rock")).to_have_count(0)
    page.get_by_role("link",name="Photos").click()
    tile(page, "Rock").wait_for()
    print("Guest persisted across reload. Private original inaccessible. Owner restored photo.",flush=True)


def main():
    ready()
    with sync_playwright() as p:
        browser=p.chromium.launch(executable_path=CHROME)
        errors=[]
        def open_page(phone=False):
            page=page_for(browser,phone)
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.set_default_timeout(12000)
            return page
        mobile=open_page(True)
        enter(mobile)
        mobile.context.close()
        page=open_page()
        try:
            lib=bring_in(page)
            hidden=private_and_trash(page,lib)
            guest(page,lib,hidden)
            page.context.close()
            page=open_page(True)
            page.goto(URL)
            tile(page, "Rock").tap()
            page.locator(".tz-zoom img").wait_for()
            page.locator(".tz-zoom").dblclick()
            button(page,"Fit photo").click()
            button(page, "Details").tap()
            expect(page.get_by_role("dialog")).to_be_visible()
            page.keyboard.press("Escape")
            expect(button(page,"Details")).to_be_focused()
            button(page, "Back").tap()
            tile(page, "Rock").wait_for()
            assert not errors,errors
        except Exception:
            if not page.is_closed():
                print(page.url, page.locator("body").inner_text()[:650],flush=True)
            raise
        finally:
            browser.close()


if __name__=="__main__":
    main()
