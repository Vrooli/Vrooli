"""Run via TestMigratedRefinement with an isolated archive and local Image Tools."""
import os
import sys

from playwright.sync_api import sync_playwright, expect


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
    page = browser.new_page(viewport={"width": 1440, "height": 980})
    errors = []
    page.on("pageerror", lambda err: errors.append(str(err)))
    page.set_default_timeout(15000)
    page.goto(sys.argv[1])
    page.wait_for_selector("html[data-ready]")

    def click(action):
        page.locator(f'[data-a="{action}"]:visible').first.click()

    def refine(button):
        with page.expect_response(lambda r: r.url.endswith("/RefineCandidate"), timeout=480000) as rpc:
            page.locator(button).click()
        response = rpc.value
        assert response.ok, response.text()
        candidate = response.json()["candidate"]
        page.wait_for_function("id => R.pick === id && !dirty", arg=candidate["id"])
        assert candidate["parentId"] == parent
        print("Saved", candidate["origin"], candidate["id"], "from", parent, flush=True)
        return candidate["id"]

    try:
        parent = page.evaluate("""()=>{
          const b=B.find(b=>b.m && b.att.some(c=>c.parent && !c.v && c.s!=="R" && b.att.some(x=>x.k===c.parent)));
          const c=b.att.find(c=>c.parent && !c.v && c.s!=="R" && b.att.some(x=>x.k===c.parent));
          go("brand",{id:b.id,tab:"logo",mode:"explore",pick:c.k});
          return c.k;
        }""")
        if os.getenv("BRAND_MANAGER_TEST_GENERATION") == "1":
            page.evaluate("SV.maker='only'")
            def local_only(route):
                body = route.request.post_data_json
                if body.get("allowByok") or body.get("fallbackPolicy") != "local_only":
                    route.abort()
                    raise AssertionError("Expected local-only generation")
                route.continue_()
            page.route("**/ExploreCandidates",local_only)
            click("more6")
            page.locator("#mb").fill("Orange four-point star framed by a simple dark compass ring, flat geometric icon")
            page.locator("#mn").select_option("1")
            with page.expect_response(lambda r: r.url.endswith("/ExploreCandidates"),timeout=540000) as rpc:
                click("mGo")
            response=rpc.value
            assert response.ok,response.text()
            result=response.json()
            assert result.get("candidates"),result
            generated=result["candidates"][0]
            key=generated["id"]
            page.wait_for_function("key => cur.att.some(x=>x.k===key)&&!ACT.run.length&&!dirty",arg=key,timeout=90000)
            page.reload()
            page.wait_for_selector("html[data-ready]")
            pixels=page.evaluate("""async key=>{
              const item=cur.att.find(x=>x.k===key);
              const image=await Engine.load(item.src);
              const sample=Engine.mk(64),g=sample.getContext("2d");
              g.drawImage(image,0,0,64,64);
              const colors=new Set(new Uint32Array(g.getImageData(0,0,64,64).data.buffer));
              return [image.naturalWidth,image.naturalHeight,colors.size,item.model];
            }""",key)
            assert min(pixels[:2])>=256 and pixels[2]>8,pixels
            print("Generated locally and reloaded",key,pixels,flush=True)
            page.locator(f'[data-a="pickA:{key}"]').scroll_into_view_if_needed()
            if os.getenv("BRAND_REFINEMENT_PROOF"):
                page.screenshot(path=os.environ["BRAND_REFINEMENT_PROOF"])
            assert not errors,errors
            sys.exit(0)
        expect(page.locator('[data-a="relativeIdea"]').first).to_be_visible()
        if os.getenv("BRAND_MANAGER_TEST_EDITS") == "1":
            click("refineCandidate")
            removed = refine("#cutout")
            click("relativeIdea")
            click("refineCandidate")
            page.locator("#refinement textarea").fill("Keep the bear. Change the blue stars to orange.")
            edited = refine("#editIdea")
            page.reload()
            page.wait_for_selector("html[data-ready]")
            for key in [removed, edited]:
                assert page.evaluate("k=>cur.att.find(x=>x.k===k)?.parent",key) == parent
            assert not errors,errors
            sys.exit(0)
        click("refineCandidate")
        canvas = page.locator("#refinement canvas")
        page.wait_for_function("document.querySelector('#refinement canvas').width !== 300")
        box = canvas.bounding_box()
        page.mouse.move(box["x"]+20, box["y"]+20)
        page.mouse.down()
        page.mouse.move(box["x"]+65, box["y"]+45, steps=8)
        page.mouse.up()
        expect(page.locator("#removeArea")).to_be_enabled()
        page.locator("#clearBrush").click()
        expect(page.locator("#removeArea")).to_be_disabled()
        canvas.click(position={"x": 36, "y": 38})
        expect(page.locator("#removeArea")).to_be_enabled()
        if os.getenv("BRAND_REFINEMENT_PROOF"):
            page.screenshot(path=os.environ["BRAND_REFINEMENT_PROOF"])
        vector = refine("#traceIdea")
        click("relativeIdea")
        assert page.evaluate("R.pick") == parent
        click("refineCandidate")
        page.wait_for_function("document.querySelector('#refinement canvas').width !== 300")
        page.locator("#refinement canvas").click(position={"x": 32, "y": 32})
        masked = refine("#removeArea")
        page.reload()
        page.wait_for_selector("html[data-ready]")
        for key in [vector,masked]:
            assert page.evaluate("k=>cur.att.find(x=>x.k===k)?.parent",key) == parent
        click("mode:adjust")
        click("targetSheet")
        expect(page.locator("#sharedPreview canvas")).to_be_visible()
        assert page.locator("#targetGrid canvas").evaluate_all("list=>list.map(c=>c.width)") == [
            16,16,32,32,64,64,180,180,192,192,512,512]
        assert page.locator("#maskPreview").evaluate("c=>c.width") == 512
        click("closeD")
        click("mode:explore")
        click("cmpM")
        click("pickA:"+vector)
        click("pickA:"+masked)
        click("cmpGo")
        expect(page.locator(".cmp > div")).to_have_count(2)
        click("closeD")
        click("cmpM")
        page.set_viewport_size({"width": 390, "height": 844})
        click("pickA:" + vector)
        click("asideA:" + vector)
        page.wait_for_function("id=>cur.att.find(x=>x.k===id).s==='R'&&!dirty",arg=vector)
        click("aside2")
        click("pickA:" + vector)
        click("asideA:" + vector)
        page.wait_for_function("id=>cur.att.find(x=>x.k===id).s==='N'&&!dirty",arg=vector)
        click("pickA:" + vector)
        click("refineCandidate")
        expect(page.get_by_text("This idea is already a vector.")).to_be_visible()
        assert page.locator("#d").evaluate("el=>el.scrollWidth<=el.clientWidth+1")
        click("closeD")
        click("pickA:" + vector)
        click("useA:" + vector)
        page.wait_for_function("id=>cur.att.find(x=>x.k===id).s==='P'&&R.mode==='adjust'&&!dirty",arg=vector)
        assert not errors, errors
    except Exception:
        print(errors,page.locator("body").inner_text()[-1000:])
        raise
    finally:
        browser.close()
