import os
prefix="fixture-installed"
from playwright.sync_api import sync_playwright, expect
from pathlib import Path
from urllib.parse import urlparse
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=os.getenv('CHROME_BIN'))
 root=Path(os.environ['WC_REVIEW_BUILD'])/'archive'
 out=Path(os.environ['WC_REVIEW_OUTPUT'])
 page=b.new_page()
 errors=[]
 page.on('pageerror',lambda e:errors.append(str(e)))
 attempts=[]
 def handle(r):
  url=urlparse(r.request.url)
  if url.hostname!="fixture.local":return r.abort()
  if url.path=="/api/v1/auth/subscription/access-token":
   return r.fulfill(json={"access_token":"local-fixture","expires_at":"2099-01-01T00:00:00Z"})
  if url.path.endswith('/Recover'):
   attempts.append(r.request.headers.get('x-idempotency-key'))
   return r.abort('internetdisconnected')
  path=url.path
  if path=='/':return r.fulfill(content_type='text/html',body='<html><head><link rel="stylesheet" href="/style.css"></head><body><script type=module src="/app.js"></script></body></html>')
  file=(root/path.lstrip('/')).resolve()
  if root in file.parents and file.is_file():return r.fulfill(path=str(file))
  r.abort()
 page.route('**/*',handle)
 # Leave Recover on the actual Connect transport. A lost response must
 # suspend the batch and a manual retry must replay the same intent.
 page.set_viewport_size(dict(width=390,height=740))
 page.set_default_timeout(4000)
 for width in [390,1200]:
  page.set_viewport_size(dict(width=width,height=800))
  page.goto("http://fixture.local/?repair")
  manage=page.get_by_test_id("archive-manage-agent")
  reader=page.get_by_test_id("messages-scroll").element_handle()
  for repaired in [False,True]:
   manage.click()
   panel=page.get_by_test_id("launcher-agent-management")
   expect(page.get_by_test_id("launcher-agent-install-codex")).to_be_visible()
   page.keyboard.press("Tab")
   expect(panel.locator(":focus")).to_have_count(1)
   if repaired:
    page.evaluate("window.repaired = true")
    page.get_by_test_id("launcher-management-back").click()
    expect(page.get_by_test_id("archive-reopen")).to_be_enabled()
    expect(page.get_by_test_id("archive-reopen")).to_be_focused()
   else:
    page.keyboard.press("Escape")
    expect(manage).to_be_focused()
   expect(panel).to_be_hidden()
   assert reader.evaluate("el => el.isConnected")
  print("PASS archive agent repair",width)
 page.set_viewport_size(dict(width=390,height=740))
 page.goto("http://fixture.local/?crash")
 for attempt in [1,2]:
  page.get_by_role("button",name="Resume all").first.click()
  page.get_by_test_id("archive-batch-confirm").click()
  page.get_by_text("Batch stopped.",exact=False).first.wait_for()
  assert len(attempts)==attempt and attempts[0] and attempts[-1]==attempts[0],len(attempts)
 print("PASS interrupted recovery replay")
 for w,mode in [(390,"archived"),(390,"crash"),(320,"archived"),(320,"crash"),(1200,"archived")]:
  page.set_viewport_size(dict(width=w,height=740))
  page.goto("http://fixture.local/?"+mode)
  page.wait_for_timeout(600)
  page.set_default_timeout(2300)
  v=page.locator("[data-rcl-virtual-list-viewport]")
  v.wait_for()
  if w==390 and mode=="archived":
   grabber=page.get_by_test_id("archive-drawer.grabber")
   def drag_handle(delta):
    box=grabber.bounding_box()
    assert box["height"]>=44
    x,y=box["x"]+box["width"]/2,box["y"]+box["height"]/2
    assert y+delta>0
    page.mouse.move(x,y)
    page.mouse.down()
    page.mouse.move(x,y+delta,steps=6)
    page.wait_for_timeout(250) # deliberately release without flick velocity
    page.mouse.up()
   settled=grabber.bounding_box()["y"]
   drag_handle(-24)
   page.wait_for_function("() => document.querySelector('[data-rcl-full-page-drawer][data-expanded=true]')")
   assert grabber.bounding_box()["y"] < settled
   drag_handle(24)
   page.wait_for_function("() => document.querySelector('[data-rcl-full-page-drawer][data-expanded=false]')")
   page.wait_for_function("""(y) => document.querySelector('[data-testid="archive-drawer.grabber"]')?.getBoundingClientRect().top === y""",arg=settled)
  scope=page.get_by_test_id("archive-search-mode")
  field=page.get_by_test_id("archive-search-input")
  initial=scope.input_value()
  assert scope.evaluate("el=>getComputedStyle(el).appearance !== 'none'")
  if w==320:
   field.fill("Desktop")
   for choice in ["text","semantic","node","sessions",initial]:
    scope.select_option(choice)
    assert field.input_value()=="Desktop"
    assert scope.input_value()==choice
    assert scope.evaluate("el=>el.getBoundingClientRect().right<=innerWidth && el.scrollWidth<=el.clientWidth+1")
    assert field.bounding_box()["width"]>=40, (choice,field.bounding_box())
   field.fill("")
   v.wait_for()
  if mode=='archived':
   page.get_by_test_id("archive-search-mode").select_option("text")
   if w == 390:
    field.fill("obsolete")
    page.wait_for_function("() => window.searchSignal && !window.searchSignal.aborted")
    field.fill("")
    page.wait_for_function("() => window.searchSignal.aborted")
    v.wait_for()
    assert not page.get_by_test_id("archive-hit-late").count()
   page.get_by_test_id("archive-filters").click()
   page.locator('label:has([data-testid="archive-all-states"])').click()
   assert page.get_by_test_id("archive-all-states").is_checked()
   page.get_by_test_id("archive-filters").click()
   page.get_by_test_id("archive-search-mode").select_option("sessions")
  page.get_by_test_id("archive-filters").click()
  grouping=page.get_by_test_id('archive-grouping')
  group=page.get_by_text("web-console",exact=True).first
  group.wait_for()
  heading=page.get_by_role("heading",name="web-console").first
  assert heading.inner_text().endswith("495")
  assert heading.evaluate("el=>!el.closest('[data-rcl-collection-key]')")
  heading.click()
  assert grouping.is_visible()
  grouping.select_option("date")
  group.wait_for(state="hidden")
  grouping.select_option("project")
  page.get_by_test_id("archive-filters").click()
  group.wait_for()
  assert page.get_by_test_id("archive-search-input").bounding_box()['width']>=70
  for _ in range(4):
   v.evaluate("e=>e.scrollTop=e.scrollHeight")
   page.wait_for_timeout(140)
  row=page.locator('[data-rcl-collection-key]').last
  key=row.get_attribute('data-rcl-collection-key')
  print(w,mode,key,v.evaluate("e=>[e.scrollTop,e.clientHeight,e.scrollHeight]"))
  # Measuring new virtual rows can change total height. Preserve the user's
  # visible anchor and distance from the end even when absolute offsets shift.
  before=row.bounding_box()['y']
  bottom=v.evaluate("e=>e.scrollHeight-e.clientHeight-e.scrollTop")
  assert row.evaluate("""el => {
    const content = el.querySelector('[data-rcl-collection-content]')
    const date = content.querySelector('time').getBoundingClientRect()
    const title = content.querySelector('strong').getBoundingClientRect()
    if (date.height > title.height + 1) return false
    return content.scrollWidth <= content.clientWidth + 1 && title.right <= date.left && date.right <= innerWidth
  }""")
  page.get_by_text("notification-hub",exact=True).first.wait_for()
  if mode == 'archived' and w == 390:
   for index, label, glyph in [(495,"Read-only","file-text"),(496,"Already open","arrow-up-right"),
                               (497,"Resume unavailable","file-text"),(498,"Can resume","play")]:
    item = page.get_by_test_id(f"archive-session-s{index}")
    assert label in item.inner_text(), item.inner_text()
    assert item.locator(f'[aria-hidden="true"] svg.lucide-{glyph}').count()==1
  page.screenshot(path=str(out/f'{prefix}-list-{mode}-{w}.png'))
  row.click()
  page.locator('[data-testid="archive-drawer"] [data-read-only="true"] [data-event-id]').first.wait_for()
  page.locator('[data-timeline-kind="user"]').first.wait_for()
  assert page.locator('[data-timeline-kind="user"]').first.evaluate("e=>e.getBoundingClientRect().left >= e.parentElement.getBoundingClientRect().left-1")
  page.screenshot(path=str(out/f'{prefix}-{mode}-{w}.png'))
  if w>=700:
   assert page.get_by_test_id('archive-reopen').bounding_box()['x']<w-100
   assert page.locator('[data-timeline-kind="user"]').first.bounding_box()['y']<220
  if w<700:
   back=page.get_by_test_id('archive-back')
   back.wait_for()
   boxes=back.evaluate("""e=>[...e.closest('header').querySelectorAll('button, [title]:not(button)')].map(b=>b.getBoundingClientRect().toJSON())""")
   minimum=140
   assert boxes[1]['width']>=minimum,boxes
   assert page.get_by_test_id("archive-drawer.close").count()==0
   print("reader title width",w,boxes[1]["width"])
   assert all(a['right']<=b['left']+1 for a,b in zip(boxes,boxes[1:])),boxes
   assert boxes[-1]['right']<=w,boxes
   assert back.evaluate("e=>e===document.activeElement")
   if mode=="archived":
    reader=page.locator('[data-read-only="true"]').first.element_handle()
    assert page.locator('[data-rcl-collection-reader]').count()==1
    page.get_by_test_id('archive-more').click()
    page.get_by_role("menuitem",name="Close session archive").wait_for()
    page.get_by_role('menuitem',name='Session details').click()
    details=page.get_by_role('region',name='Session details')
    assert reader.evaluate("e=>e.isConnected")
    assert "Long note" in details.get_by_test_id("archive-note").inner_text()
    assert details.evaluate("e=>e.scrollHeight>e.clientHeight && e.scrollWidth<=e.clientWidth+1 && e.clientHeight<=e.parentElement.clientHeight*.41")
    assert page.locator('[data-read-only="true"]').first.bounding_box()['height']>340
   back.click()
   page.wait_for_timeout(450)
   print("returned",v.evaluate("e=>[e.scrollTop,document.activeElement.dataset.rclCollectionKey]"))
   assert v.evaluate("e=>document.activeElement.dataset.rclCollectionKey") == key
   assert row.get_attribute('data-rcl-collection-key') == key
   assert abs(row.bounding_box()['y'] - before) < 2
   assert abs(v.evaluate("e=>e.scrollHeight-e.clientHeight-e.scrollTop") - bottom) < 2
  assert page.evaluate("document.documentElement.scrollWidth<=innerWidth")

  if mode=="archived":
   page.get_by_test_id("archive-search-mode").select_option("semantic")
   page.get_by_test_id("archive-search-input").fill("Recovery")
   page.get_by_test_id("archive-remote-hit-semantic-remote").click()
   preview=page.get_by_test_id("archive-remote-preview")
   preview.wait_for()
   assert "final line" in preview.inner_text()
   assert preview.evaluate("e=>e.scrollWidth<=e.clientWidth+1 && e.scrollHeight>e.clientHeight && e.clientHeight>100"),preview.evaluate("e=>[e.scrollWidth,e.clientWidth,e.scrollHeight,e.clientHeight]")
   preview.press("End")
   page.wait_for_timeout(350)
   assert preview.evaluate("e=>e.scrollTop+e.clientHeight>=e.scrollHeight-2")

 for width in [320,1200]:
  page.set_viewport_size(dict(width=width,height=360))
  page.goto("http://fixture.local/?bounded")
  report=page.locator('[data-reading]')
  report.wait_for()
  source=page.get_by_role("region",name="Source")
  assert source.evaluate("e=>e.clientHeight>0 && e.scrollHeight>e.clientHeight && e.scrollWidth<=e.clientWidth+1")
  assert report.bounding_box()["height"]>=120,report.bounding_box()
  action=page.get_by_role("button",name="Download").bounding_box()
  assert action["y"]+action["height"]<=321,action
  print("bounded",width,report.bounding_box()["height"])
  page.goto("http://fixture.local/?bounded-list")
  report.wait_for(state="attached")
  assert report.is_visible()==(width>=896)

 assert not errors,errors
 b.close()
