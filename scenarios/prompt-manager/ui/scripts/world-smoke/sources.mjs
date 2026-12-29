// Isolated browser fixtures. No folder, agent or run mutations reach the server.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { chromium } from 'playwright-core'

const output = resolve(process.argv[2] ?? 'evidence/sources')
mkdirSync(output, { recursive: true })
const origin = 'http://localhost:' + Number(process.env.PM_UI_PORT ?? execFileSync('vrooli',['scenario','port','prompt-manager','UI_PORT']))
const browser = await chromium.launch({ executablePath:'/usr/bin/google-chrome' })
try {
  for (const width of [390,1390]) {
    const page = await browser.newPage({ viewport:{width,height:844}, serviceWorkers:'block' })
    page.setDefaultTimeout(15000)
    const errors = [], calls = []
    const button = name => page.getByRole('button',{ name })
    const link = name => page.getByRole('link',{ name })
    const capture = async name => {
      await page.evaluate(() => document.fonts.ready)
      assert.ok(await page.locator('main').first().evaluate(el => el.scrollWidth <= el.clientWidth))
      await page.screenshot({path:resolve(output,name+'-'+width+'.png')})
    }
    page.on('pageerror', error => errors.push(error.message))
    let scope = 'a'
    await page.route('**/GetLocalProfile', route => route.fulfill({json:{
      kind:'LOCAL_PROFILE_KIND_OPERATOR', storageScope:scope.repeat(64),
    }}))
    await page.route(/\/(CreateAgent|StartConversation|ContinueConversation)$/,route => {
      errors.push('Unexpected write')
      return route.abort()
    })
    const fixture = process.env.PM_FOLDER_FIXTURE
    assert.ok(fixture?.startsWith('http://127.0.0.1:'), 'Run PM_FOLDER_BROWSER=1 go test -v -count=1 ./handlers/folders from api/')
    await page.route('**/api/v1/agent-folders**', route => {
      const req = route.request()
      const action = req.url().split('/').at(-1)
      calls.push(action)
      return page.request.fetch(fixture+new URL(req.url()).pathname,{
        method:req.method(), data:req.postData() ?? undefined, headers:{'Content-Type':'application/json'},
      }).then(response => route.fulfill({response}))
    })
    await page.addInitScript(() => {
      Object.defineProperty(navigator,'clipboard',{value:{
        async writeText(text) {
          if (window.denyCopy) throw new Error('Denied')
          window.copiedNote = text
        },
      }})
    })
    await page.goto(origin+'/')
    await button('More').click()
    await page.getByRole('link',{name:'Connect',exact:true}).click()
    await page.locator('.pm-source-card img').evaluate(el => el.decode())
    await capture('connect')
    assert.deepEqual(calls,[])
    await button(/OpenClaw/).click()
    for (const name of ['OpenClaw','Hermes','Another machine']) {
      await page.getByRole('button',{name,exact:true}).click()
      const question = await page.getByLabel('Compatibility note').inputValue()
      assert.ok(question.includes(name === 'Another machine' ? 'other machine' : name))
      assert.match(question, /Do not open files/)
      await page.getByText(/Direct connection is unavailable/).waitFor()
      if (name === 'Hermes') await capture('runtime-check')
    }
    assert.deepEqual(calls,[])
    await button(/Have a local definition/).click()
    await button(/My agents/).click()
    await page.getByText('Reviewer',{exact:true}).first().click()
    await page.getByText('design/Reviewer/AGENT.md').waitFor()
    assert.equal(await page.getByText('Reviewer',{exact:true}).count(),2)
    await capture('preview')
    await button('Check with another agent').click()
    const note = page.getByLabel('Compatibility note')
    const minimal = await note.inputValue()
    assert.match(minimal,/AGENT\.md/)
    assert.doesNotMatch(minimal,/Reviewer|design|writing|My agents|relativeFile|[a-f0-9]{64}/)
    await page.getByText('Recheck locally with the CLI').click()
    const command = await page.locator('code').filter({hasText:'prompt-manager agent-folder check'}).innerText()
    assert.match(command,/^prompt-manager agent-folder check [a-f0-9]{64} [a-f0-9]{64} --json$/)
    if (process.env.PM_FOLDER_CLI) {
      const result = execFileSync(process.env.PM_FOLDER_CLI,['--api-base',fixture,...command.split(' ').slice(1)],{encoding:'utf8'})
      assert.deepEqual(JSON.parse(result),{adapter:'folder/v1',evidence:'filename',marker:'AGENT.md',readOnly:true})
    }
    await page.getByText('Recheck locally with the CLI').click()
    await page.getByLabel('Include relative path in note').check()
    const review = await note.inputValue()
    assert.match(review,/design\/Reviewer\/AGENT.md/)
    assert.doesNotMatch(review,/writing|private fixture|My agents|\/tmp\//)
    assert.equal(await page.evaluate(() => window.copiedNote),undefined)
    await button('Copy note').click()
    await page.getByText(/Copied. Paste/).waitFor()
    assert.equal(await page.evaluate(() => window.copiedNote),review)
    await capture('compatibility')
    await page.evaluate(() => { window.denyCopy = true })
    await button('Copy note').click()
    await page.getByText(/copy it manually/).waitFor()
    assert.deepEqual(calls,['agent-folders','preview'])
    await button('Check with another agent').click()
    await button('Check with another agent').click()
    assert.equal(await note.inputValue(),minimal)
    await button('Check with another agent').click()
    await button('Link folder').click()
    await button('Unlink folder').click()
    await button('Cancel').click()
    await button('Refresh preview').click()
    await page.getByText(/Folder unavailable/).waitFor()
    await button('Unlink folder').click()
    await button('Remove link').click()
    await page.getByText(/Original files are unchanged/).waitFor()
    assert.deepEqual(calls,['agent-folders','preview','link','preview','unlink'])
    scope = 'b'
    await page.evaluate(() => window.dispatchEvent(new Event('pageshow')))
    await button(/My agents/).waitFor()
    assert.equal(await page.getByText(/Original files are unchanged/).count(),0)
    await button('Back').click()
    await button(/Create agent/).click()
    await page.getByLabel('Agent name').fill('   ')
    assert.ok(await button('Create agent').isDisabled())
    await page.getByLabel('Agent name').fill('Field notes')
    assert.ok(await button('Create agent').isEnabled())
    await button('Back').click()
    await link('Explore the world').click()
    await link('Exit sample').waitFor()
    await button(/^Meet /).first().click()
    assert.equal(await link('Profile').count(),0)
    await link('Exit sample').click()
    await page.getByRole('heading',{name:'Give your agents a home'}).waitFor()
    assert.deepEqual(errors,[])
    console.log('PASS',width,'preview, isolated note and denied clipboard, same names, explicit link, offline unlink, operator change, create form, sample and return')
    await page.close()
  }
} finally { await browser.close() }
