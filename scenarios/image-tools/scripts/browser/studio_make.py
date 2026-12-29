"""Phone editing, pose input and blocked preflight, plus a real collage."""
import re
from playwright.sync_api import expect
from browser import CHROME, URL, page_for, ready, sync_playwright
from seed import request, seed
from studio import press, shot, wait_picture


def exercise(page, ids):
    page.goto(URL + "/studio/" + ids["cliff"])
    page.get_by_role("button",name="Ines",exact=True).wait_for()
    shot(page, "ideas")
    press(page, "Light")
    shot(page, "light")
    press(page, "Test strip · Brightness")
    press(page, "50")
    wait_picture(ids["cliff"],1)
    assert page.get_by_role("slider",name="Brightness").input_value()=="50"
    shot(page,"adjust")
    press(page,"Done")
    page.wait_for_url(URL + "/")
    page.goto(URL + "/make")
    page.get_by_role("button", name="Biscuit", exact=True).wait_for()
    shot(page,"make")
    words = "A dog on the moon"
    prompt = page.get_by_role("textbox", name="What should it be?")
    prompt.fill(words)
    press(page, "New picture")
    page.wait_for_url("**/studio/new?*")
    page.get_by_role("button", name="Download", exact=True).wait_for()
    expect(page.locator(".ts-run:enabled")).to_have_count(0)
    expect(prompt).to_have_value(words)
    shot(page,"blank")
    press(page, "Done")
    page.wait_for_url(URL + "/make")
    page.get_by_role("heading",name="Continue in Studio").wait_for()
    resume = page.get_by_role("button",name=re.compile(words))
    expect(resume).to_contain_text("Draft saved")
    resume.click()
    page.wait_for_url("**/studio/new?picture=*")
    # Make and Studio share the prompt label. The address can change while
    # Make's empty field is still mounted and the saved revision is loading.
    page.get_by_role("button", name="Download", exact=True).wait_for()
    expect(prompt).to_have_value(words)
    press(page, "Done")
    page.get_by_role("button",name=re.compile("A pose")).click()
    press(page.get_by_role("dialog"), "Cliff walk")
    page.wait_for_url("**/studio/new?*")
    prompt.fill(words)
    press(page, "A photo, a style, a sketch")
    press(page.get_by_role("dialog"), "Biscuit")
    press(page.get_by_role("dialog"), "Subject")
    page.locator(".ts-pin").wait_for()
    page.wait_for_function("document.querySelector('.ts-hint')?.textContent.length > 4")
    expect(page.locator(".ts-run:enabled")).to_have_count(0)
    shot(page, "pose")
    press(page, "Done")
    page.get_by_role("button",name=re.compile("Several photos")).click()
    picker=page.locator("dialog .ts-grid button")
    picker.nth(0).click()
    picker.nth(1).click()
    press(page,"Choose")
    page.locator(".tm-collage img").first.wait_for()
    shot(page,"collage")
    press(page.get_by_role("dialog"),"Make")
    page.wait_for_url("**/studio/new?picture=*")
    # The disposable installation has no local safety checker. It must withhold
    # the collage before publishing it, keep the source choices and offer retry.
    warning=page.get_by_role("alert")
    warning.get_by_text(re.compile("needs the safety checker")).wait_for()
    shot(page,"held")
    picture_id=page.url.split("picture=")[1]
    held=request("GET","/steps/"+picture_id)
    assert held["status"]=="failed" and held["kind"]=="draft"
    assert len(held["steps"][0]["plates"])==2 and not held.get("photo_id")
    assert "reviewer_unavailable" in held["error"] or "needed for safety review" in held["error"], held["error"]
    assert warning.get_by_role("button",name="Manage models").is_visible() and not held.get("result_ref")
    with page.expect_response(lambda r: r.url.endswith("/steps/"+picture_id+"/render")) as retry:
        press(warning, "Try again")
    assert retry.value.ok
    warning.get_by_text(re.compile("needs the safety checker")).wait_for()
    drafts=request("GET","/steps",params={"kind":"draft"})["items"]
    assert len(drafts)==3 and not any(d.get("result_ref") for d in drafts)
    print("Mobile test strip, unchanged draft, pose with two photos blocked before wait, collage withheld without checker and retried",flush=True)


if __name__=="__main__":
    ready()
    library, ids=seed(["cliff","dog-snow","tree","beach","harbour","ines"], portraits=True)
    with sync_playwright() as pw:
        chrome = pw.chromium.launch(executable_path=CHROME)
        page = page_for(chrome,phone=True)
        page.set_default_timeout(25000)
        try:
            exercise(page,ids)
        except Exception:
            print(page.locator('body').inner_text()[:900],flush=True)
            shot(page,"error-make")
            raise
        finally:
            chrome.close()
