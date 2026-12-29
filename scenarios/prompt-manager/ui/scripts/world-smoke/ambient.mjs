// Living-world smoke: isolated browser fixtures for Notification Hub asks and
// world display preferences. No request mutations reach the scenario API.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { chromium } from 'playwright-core'

const output = resolve(process.argv[2] ?? 'evidence/ambient')
mkdirSync(output, { recursive: true })
const port = Number(execFileSync('vrooli', ['scenario', 'port', 'prompt-manager', 'UI_PORT']))
const base = `http://localhost:${port}`
const browser = await chromium.launch({ executablePath: '/usr/bin/google-chrome' })

const ASK = {
  id: 'ask/ambient-1',
  sender: 'Aquila Launch Coordinator',
  question: 'Which runtime should I test next?',
  bigPicture: 'The comparison is ready for review.',
  state: 'pending',
}

async function pageWithFixtures({ world = 'meadow', ambientLife = true, asks }) {
  const context = await browser.newContext({ viewport: { width: 1390, height: 930 } })
  const page = await context.newPage()
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
  await context.addInitScript(({ world }) => {
    try {
      localStorage.clear()
      localStorage.setItem('prompt-manager.landscape', world)
    } catch { /* Isolated fixture. */ }
  }, { world })
  await page.route('**/vrooli.prompt_manager.v1.world.WorldService/GetWorldConfig', route => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({
      scene: 'park', qualityProfile: 'ultra', periodMode: 'clock', scale: 1,
      updatedAt: '2026-12-16T00:00:00Z', zoomTarget: 'cursor', ambientLife,
    }),
  }))
  await page.route('**/embedded/notification-hub/vrooli.notification_hub.v1.conversations.ConversationsService/ListAsks', route => {
    const current = asks()
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ totalAwaiting: current.length, asks: current, nextCursor: '' }),
    })
  })
  await page.route('**/embedded/notification-hub/external-url', route => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({ url: 'http://127.0.0.1:48628/attention' }),
  }))
  return { context, page, errors }
}

async function readVitality(page) {
  return page.evaluate(() => {
    try { return JSON.parse(localStorage.getItem('prompt-manager.world-vitality.v1') ?? '{}') }
    catch { return {} }
  })
}

try {
  // Meadow: bunnies, a fox carrying a question, a chase and answer restoration.
  {
    let asks = [ASK]
    const { context, page, errors } = await pageWithFixtures({ asks: () => asks })
    await page.goto(`${base}/world`, { waitUntil: 'domcontentloaded' })
    await page.locator('.pm-island-node').first().waitFor({ timeout: 30000 })
    await page.waitForTimeout(700)
    assert.equal(await page.locator('.pm-critter.pm-fox').count(), 1, 'pending ask did not spawn a fox')
    assert.equal(await page.locator('.pm-bunny').count(), 6, 'initial bunny count changed')
    assert.match(await page.locator('.pm-world-pulse').innerText(), /6 bunnies/)
    assert.match(await page.locator('.pm-world-pulse').innerText(), /0 answered here/)

    const fox = page.locator('.pm-critter.pm-fox').first()
    assert.match(await fox.getAttribute('aria-label') ?? '', /Attention from Aquila Launch Coordinator/)
    await fox.click({ force: true })
    await page.getByRole('dialog').waitFor()
    assert.match(await page.getByRole('dialog').innerText(), /Which runtime should I test next\?/)
    assert.match(await page.getByRole('dialog').innerText(), /Open in Notification Hub/)
    await page.screenshot({ path: resolve(output, 'ambient-ask-1390.png') })
    await page.keyboard.press('Escape')
    await page.getByRole('dialog').waitFor({ state: 'detached' })

    await page.waitForFunction(() => {
      try { return (JSON.parse(localStorage.getItem('prompt-manager.world-vitality.v1') ?? '{}').meadow?.bunnies ?? 6) < 6 }
      catch { return false }
    }, null, { timeout: 25000 })
    assert.equal(await page.locator('.pm-bunny').count(), 5, 'caught bunny did not leave the world')
    assert.match(await page.locator('.pm-world-pulse').innerText(), /5 bunnies/)

    asks = []
    await page.waitForFunction(() => {
      try { return (JSON.parse(localStorage.getItem('prompt-manager.world-vitality.v1') ?? '{}').meadow?.answered ?? 0) >= 1 }
      catch { return false }
    }, null, { timeout: 25000 })
    await page.waitForTimeout(300)
    assert.equal(await page.locator('.pm-critter.pm-fox').count(), 0, 'answered fox stayed in the world')
    assert.equal(await page.locator('.pm-bunny').count(), 7, 'answer did not restore two bunnies')
    assert.match(await page.locator('.pm-world-pulse').innerText(), /7 bunnies/)
    assert.match(await page.locator('.pm-world-pulse').innerText(), /1 answered here/)
    const vitality = await readVitality(page)
    assert.equal(vitality.meadow?.bunnies, 7)
    await page.screenshot({ path: resolve(output, 'ambient-answered-1390.png') })
    assert.deepEqual(errors, [], `meadow errors: ${errors.join('; ')}`)
    await context.close()
  }

  // Orbit: ambient visitors, a request alien, a shield zap and restoration.
  {
    let asks = [ASK]
    const { context, page, errors } = await pageWithFixtures({ world: 'orbit', asks: () => asks })
    await page.goto(`${base}/world`, { waitUntil: 'domcontentloaded' })
    await page.locator('.pm-island-node').first().waitFor({ timeout: 30000 })
    await page.waitForTimeout(700)
    assert.equal(await page.locator('.pm-critter.pm-fox[data-kind="alien"]').count(), 1, 'pending ask did not spawn a visitor')
    assert.equal(await page.locator('.pm-critter.pm-ambient-alien').count(), 2, 'ambient visitors missing')
    assert.match(await page.locator('.pm-world-pulse').innerText(), /Shields 100%/)
    await page.screenshot({ path: resolve(output, 'ambient-orbit-1390.png') })

    let capturedRay = false
    const started = Date.now()
    while (Date.now() - started < 20000) {
      if (!capturedRay && await page.locator('.pm-critter-ray').count()) {
        capturedRay = true
        await page.screenshot({ path: resolve(output, 'ambient-zap-1390.png') })
      }
      const vitality = await readVitality(page)
      if (Object.values(vitality.orbit?.shields ?? {}).some(value => typeof value === 'number' && value < 100)) break
      await page.waitForTimeout(150)
    }
    const zapped = await readVitality(page)
    assert.ok(Object.values(zapped.orbit?.shields ?? {}).some(value => value === 95), 'space visitor did not zap a shield')
    assert.match(await page.locator('.pm-world-pulse').innerText(), /Shields 99%/)

    asks = []
    await page.waitForFunction(() => {
      try {
        const orbit = JSON.parse(localStorage.getItem('prompt-manager.world-vitality.v1') ?? '{}').orbit
        return orbit?.answered >= 1 && Object.values(orbit.shields ?? {}).every(value => value === 100)
      } catch { return false }
    }, null, { timeout: 25000 })
    assert.equal(await page.locator('.pm-critter.pm-fox').count(), 0, 'answered visitor stayed')
    assert.match(await page.locator('.pm-world-pulse').innerText(), /Shields 100%/)
    assert.match(await page.locator('.pm-world-pulse').innerText(), /1 answered here/)
    await page.screenshot({ path: resolve(output, 'ambient-orbit-answered-1390.png') })
    assert.deepEqual(errors, [], `orbit errors: ${errors.join('; ')}`)
    await context.close()
  }
  console.log('PASS ambient')
} finally {
  await browser.close()
}
