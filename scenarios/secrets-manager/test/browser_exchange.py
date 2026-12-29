"""Driven by TestNativeBrowserExchange. Only disposable paths and invented logins."""
import json
import os
from pathlib import Path
import subprocess
import sys
from playwright.sync_api import sync_playwright

if not Path(os.environ.get('XAUTHORITY', '')).parent.name.startswith('xvfb-run.'):
    raise RuntimeError('Run only under the isolated Xvfb fixture')
base = Path(sys.argv[1])
browser,site,variant=sys.argv[2:]
live = os.environ.get('PHERKAD_LIVE_DRIVE') == '1'
prefix = 'live' if live else variant
extension = base / 'extension'
subprocess.run(['node', '../test/build-extension.mjs', extension], check=True)
name = 'com.vrooli.secrets_manager'
extension_id = 'glkbmfelkldgpbiogkcbagnifkiedgkb'
for folder in ['profile']:
    hosts = base / folder / 'NativeMessagingHosts'
    hosts.mkdir(parents=True)
    (hosts / (name + '.json')).write_text(json.dumps({
        'name': name, 'description': 'Fixture', 'path': str(base / 'host'),
        'type': 'stdio', 'allowed_origins': [f'chrome-extension://{extension_id}/']}))

with sync_playwright() as engine:
    ctx = engine.chromium.launch_persistent_context(
        base / 'profile', executable_path=browser, headless=False,
        env={**os.environ, 'HOME': str(base), 'XDG_CONFIG_HOME': str(base / '.config')},
        args=['--disable-extensions-except='+str(extension), '--load-extension='+str(extension),
              '--no-sandbox', '--disable-background-networking','--host-resolver-rules=MAP *.example 127.0.0.1'])
    try:
        ctx.set_default_timeout(5000)
        page = ctx.pages[0]
        page.goto(site)
        worker = ctx.service_workers[0] if ctx.service_workers else ctx.wait_for_event('serviceworker')
        assert worker.url.startswith(f'chrome-extension://{extension_id}/')
        worker.evaluate("chrome.action.openPopup()")
        page.wait_for_timeout(900)
        cdp = ctx.new_cdp_session(page)
        targets = cdp.send('Target.getTargets')['targetInfos']
        popup = next(t for t in targets if t['url'].endswith('popup.html'))
        session = cdp.send('Target.attachToTarget', {'targetId':popup['targetId']})['sessionId']
        messages = {}
        def receive(event):
            data = json.loads(event['message'])
            messages[data.get('id')] = data
        cdp.on('Target.receivedMessageFromTarget', receive)
        def send(method, **params):
            number=len(messages)+1
            cdp.send('Target.sendMessageToTarget',{'sessionId':session,'message':json.dumps({'id':number,'method':method,'params':params})})
            for _ in range(100):
                if number in messages:
                    return messages[number]['result']
                page.wait_for_timeout(30)
            raise RuntimeError('No popup response')
        def evaluate(expression):
            return send('Runtime.evaluate',expression=expression,returnByValue=True,awaitPromise=True,userGesture=True)['result'].get('value')
        def click(selector):
            assert evaluate(f"Boolean(document.querySelector({json.dumps(selector)}))"), evaluate('document.body.innerText')
            evaluate(f"document.querySelector({json.dumps(selector)}).click()")
            page.wait_for_timeout(900 if variant=='private' else 500)
        def proof():
            evaluate(f"document.querySelector('input[type=password]').value={json.dumps(os.environ['FIXTURE_PROOF'])}")
        def private_action():
            assert evaluate("document.querySelectorAll('nav button').length === 4 && !document.querySelector('input[type=password],input[type=email]')"),evaluate("document.body.innerText")
            click('.private-action')
        if variant in ('strict','private'):
            click('nav button:nth-child(3)')
            assert evaluate("!!document.querySelector('#length')")
            click('nav button:first-child')
            private_action()
        def join():
            if variant=='strict':
                evaluate("document.querySelector('input[type=email]').value='owner@example.com';document.querySelector('input[type=password]').value='correct horse battery staple'")
                click('.primary')
            elif variant=='private':
                proof()
                click('.primary')
        if variant=='private':
            def owner_post(path,body,token=''):
                import urllib.request
                req=urllib.request.Request(os.environ['SECRETS_MANAGER_NATIVE_HOST_URL']+'/api/v1/'+path,data=json.dumps(body).encode(),headers={'Content-Type':'application/json','Authorization':'Bearer '+token})
                with urllib.request.urlopen(req,timeout=5) as reply:
                    return json.load(reply)
            assert evaluate("document.body.innerText.includes('Join this browser')"),evaluate("document.body.innerText")
            click('.primary')
            code=evaluate("document.querySelector('.pair-code')?.innerText")
            assert code and len(code)==6
            click('.primary')
            assert evaluate("document.querySelector('.pair-code')?.innerText") == code
            owner=owner_post('vaults/personal/unlock',{'passphrase':os.environ['FIXTURE_PROOF']})
            import urllib.error
            try:
                wrong=str((int(code)+1)%1000000).zfill(6)
                owner_post('devices/approve',{'kind':'extension','label':'Browser fixture','code':wrong,'passphrase':os.environ['FIXTURE_PROOF']},owner['owner_token'])
                raise AssertionError('Wrong pairing number accepted')
            except urllib.error.HTTPError as err:
                assert err.code==400 and 'Wrong number' in json.load(err)['message']
            owner_post('devices/approve',{'kind':'extension','label':'Browser fixture','code':code,'passphrase':os.environ['FIXTURE_PROOF']},owner['owner_token'])
            click('.primary')
            assert evaluate("document.body.innerText.includes('Locked')"),evaluate('document.body.innerText')
        join()
        assert evaluate("document.body.innerText.includes('Turn on for this site')"),evaluate('document.body.innerText')
        assert not worker.evaluate("chrome.permissions.contains({origins:['http://127.0.0.1/*']})")
        click('.primary')
        page.wait_for_timeout(800)
        if folder:=os.environ.get("PHERKAD_TEST_SHOTS"):
            from PIL import ImageGrab
            ImageGrab.grab(xdisplay=os.environ['DISPLAY']).save(Path(folder)/(prefix+'-permission.png'))
        subprocess.run(['xdotool','key','Tab','Return'],check=True)
        page.wait_for_timeout(900)
        assert worker.evaluate("chrome.permissions.contains({origins:['http://127.0.0.1/*']})")
        # Reopen after Chrome's permission dialog takes focus.
        cdp.send('Target.closeTarget',{'targetId':popup['targetId']})
        page.wait_for_timeout(150)
        worker.evaluate("chrome.action.openPopup()")
        page.wait_for_timeout(750)
        popup=next(t for t in cdp.send('Target.getTargets')['targetInfos'] if t['url'].endswith('popup.html'))
        session=cdp.send('Target.attachToTarget',{'targetId':popup['targetId']})['sessionId']
        def capture(name):
            if folder := os.environ.get("PHERKAD_TEST_SHOTS"):
                import base64
                (Path(folder) / (prefix+"-"+name+".png")).write_bytes(base64.b64decode(send("Page.captureScreenshot")["data"]))
        capture("popup")
        assert evaluate("document.querySelector('header strong').textContent==='Pherkad' && document.querySelector('button.art') && document.body.scrollWidth===380")
        assert evaluate("document.body.offsetWidth===380")
        if variant=='open':
            click('.heading button')
            evaluate("document.querySelector('input[aria-label=Name]').value='Spare account';document.querySelector('input[aria-label=Username]').value='spare@example.test';document.querySelector('main input[type=password]').value='invented-only'")
            click('.primary')
            assert evaluate("document.querySelectorAll('.go').length===2 && document.body.innerText.includes('spare@example.test')")
            click('.actions button')
            assert evaluate("document.querySelectorAll('.go').length===1")
        click("nav button:nth-child(2)")
        assert evaluate("document.querySelectorAll('.go').length===300"),evaluate("document.body.innerText.slice(0,300)")
        evaluate("const find=document.querySelector('#find');find.value='atlas 000';find.dispatchEvent(new Event('input'))")
        assert evaluate("document.querySelectorAll('.go').length===1 && document.body.innerText.includes('Atlas 000')")
        click("nav button:last-child")
        def press(label):
            selector = f"[...document.querySelectorAll('main button')].find(button=>button.innerText==={json.dumps(label)})"
            assert evaluate(f"Boolean({selector})"),evaluate("document.body.innerText")
            evaluate(selector+'.click()')
            page.wait_for_timeout(900)
        if variant!='open':
            assert evaluate("document.body.innerText.includes('4 at your door')"),evaluate('document.body.innerText')
            capture('queue')
            press('Nora · Refund · $38.00 USD')
            assert evaluate("['$38.00 USD','Refund a customer','Fixture customer','txn-fixture-38'].every(x=>document.body.innerText.includes(x))")
            assert evaluate("!document.querySelector('main .primary') && document.querySelector('main').scrollHeight<=document.querySelector('main').clientHeight+1")
            capture('money')
            press('Back to Agents')
            press('juniper · Needs your hands')
            proof()
            press('I’ll do it')
            assert evaluate("document.body.innerText.includes('Give it back to juniper')"),evaluate("document.body.innerText")
            capture('hands')
            evaluate("document.querySelector('input[type=password]').value='wrong proof'")
            press('Give it back to juniper')
            assert evaluate("document.body.innerText.includes('Give it back to juniper')")
            proof()
            press('Give it back to juniper')
            assert evaluate("document.body.innerText.includes('Returned to juniper') && !document.body.innerText.includes('Needs your hands')"),evaluate("document.body.innerText")
        press('Echo · 1 place')
        assert evaluate("document.body.innerText.includes('Check the inbox')"),evaluate("document.body.innerText")
        assert evaluate("document.body.offsetHeight<=600 && document.querySelector('nav').hidden && document.querySelector('#find').hidden")
        assert evaluate("document.body.innerText.includes('may do anything you can here')")
        capture("ask")
        if variant!='open':
            evaluate("document.querySelector('input[type=password]').value='wrong proof'")
            click('.primary')
            assert evaluate("document.body.innerText.includes('Check the inbox')")
            proof()
        click('.primary')
        def wait_text(text):
            for _ in range(100):
                if evaluate(f"document.body.innerText.includes({json.dumps(text)})"):
                    return
                page.wait_for_timeout(100)
            raise AssertionError(evaluate('document.body.innerText'))
        wait_text('Ask Echo to leave')
        if variant == 'strict':
            actor = 'Echo' if live else 'juniper'
            location = site if live else 'https://atlas.example'
            wait_text(actor+' is driving')
            wait_text(location)
            assert not evaluate("document.body.innerText.includes('planet:')")
            capture('driving')
            press('Pause '+actor)
            wait_text('Your turn')
            wait_text(location)
            capture('paused')
            if live:
                evaluate("document.querySelector('input[type=password]').value='wrong proof'")
                press('Give control back to '+actor)
                wait_text('Your turn')
            proof()
            press('Give control back to '+actor)
            wait_text(actor+' is driving')
            capture('resumed')
            press('Ask '+actor+' to leave')
            wait_text(actor+' has left.')
            wait_text(location)
            wait_text('The site may still be signed in.')
            assert page.locator('[type=password]').input_value() == ''
            capture('left')
            press('Done')
        if not live:
            press('Ask Echo to leave')
        assert not evaluate("document.body.innerText.includes('Ask Echo to leave')")
        click("nav button:first-child")
        assert page.locator('form').get_attribute('data-sent') is None
        click('.details')
        click('.secondary')
        capture('editor')
        evaluate("document.querySelector('input[aria-label=Name]').value='Updated login'")
        click('.primary')
        assert evaluate("document.body.innerText.includes('Updated login')"), evaluate('document.body.innerText')
        click('.details')
        click('.primary')
        assert page.locator('form').get_attribute('data-sent') is None
        assert page.locator('[type=password]').input_value() == 'fixture-secret'
        page.locator('[type=password]').fill('')
        click('.details')
        click('.secondary')
        evaluate("document.querySelector('input[aria-label=Name]').value='Cedar Post'")
        click('.primary')
        click('.go')
        assert page.locator('form').get_attribute('data-sent') == 'yes',evaluate('document.body.innerText')
        assert page.locator('#greeting').text_content()=='Hello, Flower'
        assert page.locator('[autocomplete=username]').input_value() == 'flower@example.test'
        assert page.locator('[type=password]').input_value() == 'fixture-secret'
        assert len(page.locator('[autocomplete=one-time-code]').input_value()) == 6
        click('[title="Copy code"]')
        assert evaluate("document.body.innerText.includes('Copied code')"),evaluate("document.body.innerText")
        click("nav button:nth-child(3)")
        assert evaluate("document.querySelector('.generated code').textContent.length===24")
        evaluate("const slider=document.querySelector('#length');slider.value='32';slider.dispatchEvent(new Event('input'))")
        generated = evaluate("document.querySelector('.generated code').textContent")
        assert len(generated)==32
        capture('create')
        click('.regenerate')
        assert generated != evaluate("document.querySelector('.generated code').textContent")
        generated = evaluate("document.querySelector('.generated code').textContent")
        click('.primary')
        assert page.locator('[type=password]').input_value() == generated
        press('Update flower@example.test')
        assert evaluate("document.body.innerText.includes('Updated')"),evaluate("document.body.innerText")
        press('Save new login')
        assert evaluate("document.body.innerText.includes('Saved')"),evaluate("document.body.innerText")
        assert evaluate("document.querySelectorAll('.go').length===2")
        capture('saved')
        press('Undo')
        assert evaluate("document.body.innerText.includes('Save undone') && document.querySelectorAll('.go').length===1"),evaluate('document.body.innerText')
        if variant!='open':
            page.evaluate("""() => { const k=document.createElement('code'); k.textContent='SYNTHETIC_SELECTED_KEY'; document.body.append(k);window.getSelection().selectAllChildren(k); }""")
            click('nav button:nth-child(3)')
            press('Keep a selected API key')
            assert evaluate("document.body.innerText.includes('Key kept for you only')"),evaluate("document.body.innerText")
            press('Choose now')
            assert evaluate("document.body.innerText.includes('Who can use it?')")
            capture('key')
            proof()
            press('Some agents')
            assert evaluate("document.body.innerText.includes('Sharing choice saved')"),evaluate('document.body.innerText')
            click('nav button:first-child')
            assert evaluate("document.body.innerText.includes('Copy key')")
        storage = worker.evaluate("Promise.all([chrome.storage.session.get(),chrome.storage.local.get()])")
        assert 'fixture-secret' not in str(storage) and 'SYNTHETIC_SELECTED_KEY' not in str(storage)
        assert 'JBSWY3DPEHPK3PXP' not in str(storage)
        assert page.locator('[type=password]').input_value() not in str(storage)
        if variant=='private':
            click('nav button:last-child')
            press('Pine · 1 place')
            proof()
            press('Yes, for this job')
            assert evaluate("document.body.innerText.includes('Ask Pine to leave')"),evaluate('document.body.innerText')
            capture('active')
        click('#lock')
        assert page.locator('[type=password]').input_value()==''
        assert not evaluate('document.body.innerText.includes("Cedar Post") || document.body.innerText.includes("flower@example.test")')
        capture('locked')
        private_action()
        if variant=='private':
            click('button.danger')
            assert evaluate("document.body.innerText.includes('Access ended')"),evaluate('document.body.innerText')
        join()
        if variant!='private':
            if variant=='strict': proof()
            click('.primary')
        assert evaluate('document.body.innerText.includes("Cedar Post")')
        if variant=='private':
            click('nav button:last-child')
            assert evaluate("!document.body.innerText.includes('Ask Pine to leave') && !document.body.innerText.includes('Who has access')")
            capture('cleared')
        click('nav button:nth-child(2)')
        evaluate("document.querySelector('#find').value='atlas 003';document.querySelector('#find').dispatchEvent(new Event('input'))")
        cdp.send('Target.closeTarget',{'targetId':popup['targetId']})
        page.wait_for_timeout(300)
        worker.evaluate("chrome.action.openPopup()")
        page.wait_for_timeout(1100)
        popup=next(t for t in cdp.send('Target.getTargets')['targetInfos'] if t['url'].endswith('popup.html'))
        session=cdp.send('Target.attachToTarget',{'targetId':popup['targetId']})['sessionId']
        assert evaluate("document.querySelector('#find').value==='atlas 003' && document.querySelectorAll('.go').length===1")
        capture('reopened')
        click('#dock')
        contexts=worker.evaluate("chrome.runtime.getContexts({})")
        assert any(context['contextType']=='SIDE_PANEL' for context in contexts),contexts
        targets=cdp.send('Target.getTargets')['targetInfos']
        panel=next(t for t in targets if t['url'].endswith('popup.html?panel'))
        session=cdp.send('Target.attachToTarget',{'targetId':panel['targetId']})['sessionId']
        assert evaluate("document.querySelector('#find').value==='atlas 003' && document.querySelectorAll('.go').length===1"),evaluate("document.body.innerText.slice(0,180)")
        capture('panel')
        click('nav button:first-child')
        assert evaluate("document.body.classList.contains('panel') && document.body.scrollWidth<=document.body.clientWidth")
        capture('panel-site')
        if variant=='open':
            ctx.route("https://*.example/**",lambda route: route.fulfill(status=200,body='<input type=password>',content_type='text/html'))
            page.goto('https://at1as.example/')
            page.wait_for_timeout(1300)
            assert evaluate("document.body.innerText.includes('Filling is off') && !document.querySelector('.go')"),evaluate("document.body.innerText")
            assert page.locator('input').input_value()==''
            capture('lookalike')
            with ctx.expect_page() as opened:
                press('Open https://atlas.example')
            page.wait_for_timeout(700)
            tabs=worker.evaluate('chrome.tabs.query({}).then(t=>t.map(tab=>tab.url))')
            assert 'https://atlas.example/' in tabs,(tabs,opened.value.url)
        if variant=='private':
            import urllib.request
            url=os.environ['SECRETS_MANAGER_NATIVE_HOST_URL']+'/api/v1'
            owner=owner_post('vaults/personal/unlock',{'passphrase':os.environ['FIXTURE_PROOF']})
            request=urllib.request.Request(url+'/devices',headers={'Authorization':'Bearer '+owner['owner_token']})
            with urllib.request.urlopen(request) as reply:
                devices=json.load(reply)['devices']
            extension_device=next(d for d in devices if d['kind']=='extension')
            owner_post('devices/'+extension_device['id']+'/revoke',{'passphrase':os.environ['FIXTURE_PROOF']},owner['owner_token'])
            evaluate("location.reload()")
            page.wait_for_timeout(950)
            private_action()
            assert evaluate("document.body.innerText.includes('Join this browser')"),evaluate("document.body.innerText.slice(0,100)")
    finally:
        ctx.close()
