// Live route smoke for the Worlds shell. Read-only except for one local task,
// one saved prompt, one local display preference and a return shortcut, all
// restored before exit.
import { chromium } from 'playwright-core'
import { execFileSync } from 'node:child_process'
import assert from 'node:assert/strict'
import { mkdirSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'

const output = resolve(process.argv[2] ?? 'evidence/worlds')
mkdirSync(output, { recursive: true })
const port = Number(execFileSync('vrooli', ['scenario', 'port', 'prompt-manager', 'UI_PORT']))
const base = `http://localhost:${port}`
const browser = await chromium.launch({ executablePath: '/usr/bin/google-chrome' })

function watch(page, errors) {
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
}

async function fit(page, label, width) {
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `horizontal overflow at ${width} (${label})`)
}

try {
  for (const { width, height } of [{ width: 1390, height: 930 }, { width: 390, height: 844 }]) {
    const page = await browser.newPage({ viewport: { width, height } })
    const errors = []
    watch(page, errors)

    await page.goto(`${base}/`)
    await page.waitForURL(/\/(world|chats)$/)
    await page.getByRole('navigation', { name: 'Workspace' }).waitFor({ timeout: 60000 })
    if (width === 390) {
      const nav = page.getByRole('navigation', { name: 'Workspace' })
      for (const label of ['World', 'Chats', 'Activity', 'Tasks', 'More']) {
        assert.ok(await nav.getByText(label, { exact: true }).isVisible(), `mobile nav missing ${label}`)
      }
      await nav.getByText('More', { exact: true }).click()
      await page.getByRole('dialog').getByRole('button', { name: 'Attention' }).waitFor()
      await page.keyboard.press('Escape')
    } else {
      const nav = page.getByRole('navigation', { name: 'Workspace' })
      for (const label of ['World', 'Chats', 'Activity', 'Teams', 'Tasks', 'Library']) {
        assert.ok(await nav.getByText(label, { exact: true }).isVisible(), `desktop nav missing ${label}`)
      }
      await nav.getByRole('button', { name: 'More', exact: true }).click()
      const moreDialog = page.getByRole('dialog')
      await moreDialog.waitFor()
      const more = moreDialog.getByRole('navigation', { name: 'More destinations' })
      await more.waitFor()
      for (const label of ['Profile', 'Connect', 'Library', 'Settings']) {
        assert.ok(await more.getByText(label, { exact: true }).isVisible(), `More menu missing ${label}`)
      }
      await page.keyboard.press('Escape')
      await page.getByRole('dialog').waitFor({ state: 'detached' })
    }
    await fit(page, 'home', width)

    // The world is a full-bleed connected archipelago with customization.
    await page.goto(`${base}/world`)
    await page.locator('.pm-world-frame > header').waitFor({ timeout: 60000 })
    await page.locator('.pm-island-node').first().waitFor({ timeout: 60000 })
    assert.ok(await page.locator('.pm-island-node').count() >= 1, 'world rendered no islands')
    assert.match(await page.locator('.pm-world-title').innerText(), /Meadow Isles|Starfall Station|Honeywood/)
    assert.ok(await page.locator('.pm-bunny').count() >= 2, 'world rendered no ambient bunnies')
    assert.equal(await page.locator('.pm-world-focusbar').count(), 1, 'island navigation bar missing')
    if (width === 1390) assert.equal(await page.locator('.pm-world-minimap').count(), 1, 'world minimap missing')
    if (width === 390) {
      await page.getByRole('button', { name: /Agents/i }).first().click()
      await page.locator('.pm-world-roster').waitFor({ state: 'visible' })
    }
    await page.screenshot({ path: resolve(output, `world-${width}.png`) })
    await fit(page, 'world', width)

    // Filtering to no agents shows an explanatory empty state and clears.
    await page.locator('.pm-world-roster-search input').fill('zzzz-no-agent')
    await page.getByText('No matching agents').waitFor()
    await page.getByRole('button', { name: 'Clear filters' }).click()
    await page.locator('.pm-world-roster-search input').fill('Aquila Launch')
    await page.waitForFunction(() => document.querySelectorAll('.pm-island-node').length === 1)
    await page.waitForTimeout(500)
    const filteredBox = await page.locator('.pm-island-node').first().boundingBox()
    assert.ok(filteredBox && filteredBox.width > (width === 390 ? 220 : 380), 'filtered island was not framed')
    await page.locator('.pm-world-roster-search input').fill('')
    await page.waitForTimeout(500)
    if (width === 390) {
      await page.getByRole('button', { name: /Agents/i }).first().click()
      await page.locator('.pm-world-roster').waitFor({ state: 'hidden' })
    }

    // Focus an island, return to all islands and pause/resume effects.
    await page.locator('.pm-focus-select').selectOption('2')
    assert.equal(await page.locator('.pm-focus-select').inputValue(), '2')
    assert.match(await page.locator('.pm-focus-select').innerText(), /Island 3/i)
    assert.equal(await page.locator('.pm-island-landmark').count(), 6, 'focused island should expose six destination buildings')
    for (const label of ['Library', 'Post office', 'Notice board', 'Town hall', 'Observatory', 'Boutique']) {
      assert.ok(await page.locator(`.pm-island-landmark[aria-label*="${label}"]`).count() === 1, `missing landmark ${label}`)
    }
    await page.locator('.pm-island-landmark').first().waitFor()
    assert.ok(await page.getByRole('button', { name: /Open Library from island 3/ }).isVisible(), 'library landmark missing')
    assert.ok(await page.getByRole('button', { name: /Open Observatory from island 3/ }).isVisible(), 'observatory landmark missing')
    assert.ok(await page.getByRole('button', { name: /Open Town hall from island 3/ }).isVisible(), 'teams landmark missing')
    await page.getByRole('button', { name: 'Show all islands', exact: true }).click()
    await page.waitForFunction(() => document.querySelector('.pm-focus-select')?.value === 'all')
    const pause = page.locator('.pm-pulse-pause')
    await pause.click()
    assert.equal(await page.locator('.pm-world-stage').getAttribute('data-paused'), 'true')
    await pause.click()
    assert.equal(await page.locator('.pm-world-stage').getAttribute('data-paused'), null)
    await page.locator('.pm-world-secret').click()
    await page.getByRole('dialog').getByRole('heading', { name: 'Firefly Echo' }).waitFor()
    assert.equal(await page.locator('.pm-minigame-firefly').count(), 4, 'meadow mini-game should expose four fireflies')
    await page.getByRole('button', { name: 'Close Firefly Echo' }).click()
    await page.getByRole('dialog').waitFor({ state: 'detached' })

    if (width === 1390) {
      const terrainSources = await page.locator('.pm-island-image').evaluateAll(nodes => [...new Set(nodes.map(node => node.getAttribute('src')).filter(Boolean))])
      assert.ok(terrainSources.length >= 2, 'multi-island worlds should use distinct terrain art')
      const placedSeats = await page.locator('.pm-island-seat').evaluateAll(nodes => nodes.map(node =>
        `${node.getAttribute('data-agent-id')}:${node.getAttribute('data-seat')}`))
      await page.reload()
      await page.waitForFunction(expected => document.querySelectorAll('.pm-island-seat').length === expected, placedSeats.length)
      const reloadedSeats = await page.locator('.pm-island-seat').evaluateAll(nodes => nodes.map(node =>
        `${node.getAttribute('data-agent-id')}:${node.getAttribute('data-seat')}`))
      assert.deepEqual(reloadedSeats, placedSeats, 'seat placement should persist across reload')
    }

    // Selecting an agent frames them, greets them and offers handoff actions.
    if (width === 390) {
      await page.getByRole('button', { name: /Agents/i }).first().click()
      await page.locator('.pm-world-roster').waitFor({ state: 'visible' })
    }
    await page.locator('.pm-world-roster-row').first().click()
    await page.locator('.pm-world-selected').waitFor()
    const selectedName = (await page.locator('.pm-world-selected-head strong').innerText()).trim()
    await page.getByRole('button', { name: 'Say hi', exact: true }).click()
    await page.locator('.pm-agent-speech').first().waitFor()
    await page.getByRole('button', { name: 'Assign task', exact: true }).click()
    await page.getByText(`Added a task for ${selectedName}.`).waitFor()
    await page.locator('.pm-world-selected-close').click()
    await page.locator('.pm-world-selected').waitFor({ state: 'detached' })

    // Walk mode shows the explorer and moves with the keyboard.
    await page.locator('.pm-world-toolbar-button[title="Walk around"]').click()
    await page.locator('.pm-world-walker').waitFor()
    if (width === 1390) {
      const before = await page.locator('.pm-world-walker').getAttribute('style')
      await page.keyboard.down('ArrowRight')
      await page.waitForTimeout(450)
      await page.keyboard.up('ArrowRight')
      await page.waitForTimeout(200)
      const after = await page.locator('.pm-world-walker').getAttribute('style')
      assert.notEqual(before, after, 'walker did not move with keyboard input')
    }
    await page.keyboard.press('Escape')
    await page.locator('.pm-world-walker').waitFor({ state: 'detached' })

    // Customize changes the world and its palette across the shell.
    await page.getByRole('button', { name: /Customize/i }).first().click()
    await page.getByRole('dialog').waitFor()
    await page.getByRole('tab', { name: 'Skins' }).click()
    await page.getByRole('button', { name: /Sunbeam/ }).click()
    await page.getByRole('tab', { name: 'Worlds' }).click()
    await page.getByRole('button', { name: /Starfall Station/ }).click()
    await page.waitForFunction(() => document.querySelector('.pm-world-frame')?.getAttribute('data-world') === 'orbit')
    const orbitSources = await page.locator('.pm-island-image').evaluateAll(nodes => [...new Set(nodes.map(node => node.getAttribute('src')).filter(Boolean))])
    assert.ok(orbitSources.length >= 2, 'orbit world should use distinct terrain art')
    await page.getByRole('button', { name: /Honeywood/ }).click()
    await page.getByText(/Previewing Honeywood/).first().waitFor()
    await page.getByRole('button', { name: /Support the project/i }).click()
    await page.getByRole('dialog').getByRole('heading', { name: 'Support the project' }).waitFor()
    await page.getByRole('button', { name: /preview.*Honeywood/i }).click()
    await page.getByRole('button', { name: /Customize/i }).first().click()
    await page.getByRole('dialog').getByRole('button', { name: /Meadow Isles/ }).click()
    await page.keyboard.press('Escape')
    await page.waitForFunction(() => document.querySelector('.pm-world-frame')?.getAttribute('data-world') === 'meadow')
    await page.evaluate(() => localStorage.removeItem('prompt-manager.world-customization.v1'))

    // Chats is a full route, not a dialog over the world.
    await page.goto(`${base}/chats`)
    await page.locator('.pm-chats').waitFor()
    assert.equal(await page.locator('[role=dialog]').count(), 0)
    await page.locator('.pm-chats li button').first().click()
    await page.locator('.pm-open-chat textarea').first().waitFor()
    if (width === 1390) await page.locator('.pm-chat-inspector').waitFor()
    await page.screenshot({ path: resolve(output, `chats-${width}.png`) })
    assert.ok(page.url().includes('agent='), 'chat selection did not update the address')
    await fit(page, 'chats', width)

    // From the chat inspector, Account offers a return to the same conversation.
    if (width === 1390) {
      await page.getByRole('button', { name: 'Account and plan' }).click()
      await page.getByRole('heading', { name: 'Account' }).waitFor()
      await page.getByRole('link', { name: /Return to Aquila/ }).click()
      await page.waitForURL(/\/chats\?.*agent=/)
      await page.locator('.pm-open-chat textarea').first().waitFor()
    }

    // Activity lists real runs and opens a report without leaving the shell.
    await page.goto(`${base}/activity`)
    await page.getByRole('heading', { name: 'While you were away' }).waitFor()
    const work = page.locator('.pm-activity-work-list a')
    if (await work.count()) {
      await work.first().click()
      await page.getByRole('heading', { name: 'Run report' }).waitFor()
      const executionLink = page.getByRole('link', { name: /Execution history/i })
      if (await executionLink.count()) {
        await executionLink.click()
        await page.locator('.pm-run-detail-card').waitFor()
        await page.getByRole('tab', { name: 'Events' }).waitFor()
        await page.getByRole('link', { name: 'All activity', exact: true }).click()
        await page.getByRole('heading', { name: 'While you were away' }).waitFor()
      } else {
        await page.getByRole('navigation', { name: 'Workspace' }).getByRole('link', { name: 'Activity', exact: true }).click()
        await page.getByRole('heading', { name: 'While you were away' }).waitFor()
      }
    }
    await page.screenshot({ path: resolve(output, `activity-${width}.png`) })
    await fit(page, 'activity', width)

    // Personal tasks persist in this browser profile and can be removed.
    await page.goto(`${base}/tasks`)
    await page.getByText(`Follow up with ${selectedName}`).first().waitFor()
    await page.getByRole('button', { name: `Delete Follow up with ${selectedName}` }).click()
    const input = page.getByRole('textbox', { name: 'New personal task' })
    const personalTitle = `Review launch checklist ${width}`
    await input.fill(personalTitle)
    await page.getByRole('button', { name: 'Add', exact: true }).click()
    await page.getByText(personalTitle).waitFor()
    await page.reload()
    await page.getByText(personalTitle).waitFor()
    const personalRow = page.locator('.pm-personal-tasks li').filter({ hasText: personalTitle })
    await personalRow.getByRole('checkbox').check()
    await personalRow.getByText('Awaiting acceptance').waitFor()
    await personalRow.getByLabel(`Outcome for ${personalTitle}`).fill('Report reviewed and accepted')
    await personalRow.getByLabel(`Outcome for ${personalTitle}`).press('Enter')
    await personalRow.getByRole('button', { name: 'Accept', exact: true }).click()
    await personalRow.getByText('Accepted', { exact: true }).waitFor()
    await personalRow.getByRole('button', { name: 'Reopen', exact: true }).click()
    await personalRow.getByText('Open', { exact: true }).waitFor()
    await personalRow.getByRole('button', { name: 'Block', exact: true }).click()
    await personalRow.getByLabel(`Blocker for ${personalTitle}`).fill('Waiting for launch notes')
    await personalRow.getByLabel(`Blocker for ${personalTitle}`).press('Enter')
    await page.reload()
    await page.locator('.pm-personal-tasks li').filter({ hasText: personalTitle })
      .getByText('Blocked', { exact: true }).waitFor()
    await page.getByRole('button', { name: `Delete ${personalTitle}` }).click()
    await page.screenshot({ path: resolve(output, `tasks-${width}.png`) })
    await fit(page, 'tasks', width)

    // Teams directory and one team detail stay in the Worlds shell.
    await page.goto(`${base}/teams`)
    await page.getByRole('heading', { name: 'Teams', exact: true }).waitFor()
    await page.locator('.pm-team-card').first().waitFor()
    assert.ok(await page.locator('.pm-team-card').count() >= 1, 'teams directory rendered no teams')
    await page.screenshot({ path: resolve(output, `teams-${width}.png`) })
    await fit(page, 'teams', width)
    await page.locator('.pm-team-card').first().click()
    await page.locator('.pm-team-hero').waitFor()
    await page.getByRole('heading', { name: 'Members', exact: true }).waitFor()
    await page.getByRole('button', { name: 'Edit brief', exact: true }).waitFor()
    await page.getByRole('heading', { name: 'Team tasks', exact: true }).waitFor()
    await page.screenshot({ path: resolve(output, `team-${width}.png`) })
    await fit(page, 'team', width)
    await page.getByRole('link', { name: 'All teams', exact: true }).click()
    await page.getByRole('heading', { name: 'Teams', exact: true }).waitFor()
    await page.getByRole('button', { name: /New standing team/i }).click()
    await page.getByRole('dialog').getByRole('heading', { name: 'New standing team' }).waitFor()
    assert.ok(await page.getByRole('button', { name: /Create team/i }).isDisabled(), 'empty team name should stay disabled')
    await page.getByRole('button', { name: /Cancel/i }).click()

    // Team member and task actions are reversible on a low-traffic team.
    await page.getByRole('searchbox', { name: 'Search teams' }).fill('Synthetic Event Memory')
    const teamCards = page.locator('.pm-team-card')
    await teamCards.first().waitFor()
    assert.equal(await teamCards.count(), 1, 'expected the synthetic fixture team match')
    const teamHref = await teamCards.first().getAttribute('href')
    await teamCards.first().click()
    await page.locator('.pm-team-hero').waitFor()
    assert.equal(await page.getByRole('link', { name: /Full team workspace/i }).count(), 0,
      'legacy full team workspace link should be retired')
    await page.getByRole('tab', { name: 'Files' }).click()
    await page.getByRole('heading', { name: 'Shared files' }).waitFor()
    await page.locator('.pm-team-workspace .team-files-surface').waitFor()
    await page.getByRole('tab', { name: 'Prompts' }).click()
    await page.getByRole('heading', { name: 'Prompt matrix' }).waitFor()
    await page.locator('.pm-team-workspace').getByText(/No team members to display|[0-9]+ members?/).first().waitFor()
    await page.getByRole('tab', { name: 'Activity' }).click()
    await page.getByRole('heading', { name: 'Team activity' }).waitFor()
    await page.getByRole('tab', { name: 'Handoffs' }).waitFor()
    await page.getByRole('tab', { name: 'Tasks' }).click()
    await page.locator('.pm-team-workspace').getByRole('button', { name: /Add Task/i }).waitFor()
    await page.getByRole('tab', { name: 'Knowledge' }).click()
    await page.locator('.pm-team-workspace').waitFor()
    await page.getByRole('tab', { name: 'Overview' }).click()
    await page.getByRole('heading', { name: 'Members', exact: true }).waitFor()
    const addMemberSelect = page.getByLabel('Agent to add')
    await addMemberSelect.waitFor()
    const agentOption = await addMemberSelect.locator('option').nth(1).evaluate(option => ({ value: option.value, label: option.textContent }))
    await addMemberSelect.selectOption(agentOption.value)
    await page.getByRole('button', { name: /Add member/i }).click()
    await page.locator('.pm-team-members').getByText(agentOption.label, { exact: true }).waitFor()
    const secondAgentOption = await addMemberSelect.locator('option').nth(1).evaluate(option => ({ value: option.value, label: option.textContent }))
    await addMemberSelect.selectOption(secondAgentOption.value)
    await page.getByRole('button', { name: /Add member/i }).click()
    await page.locator('.pm-team-members').getByText(secondAgentOption.label, { exact: true }).waitFor()

    // Roles and member access are editable and reversible.
    const roleName = `Smoke role ${width} ${Date.now()}`
    await page.getByLabel('New role name').fill(roleName)
    await page.getByLabel('New role description').fill('Temporary smoke role')
    await page.getByRole('button', { name: /Add role/i }).click()
    await page.getByText('Team roles saved.').waitFor()
    await page.locator('.pm-team-roles').getByText(roleName, { exact: true }).waitFor()
    await page.getByRole('button', { name: new RegExp(`Edit ${agentOption.label} roles and status`) }).click()
    const memberEditor = page.locator('.pm-team-member-editor')
    await memberEditor.getByRole('checkbox', { name: new RegExp(roleName) }).check()
    await memberEditor.locator('select').selectOption('pending')
    await memberEditor.getByRole('button', { name: /Save member/i }).click()
    await page.getByText('Member access saved.').waitFor()
    await page.locator('.pm-team-members').getByText(new RegExp(`${roleName}.*pending`, 'i')).waitFor()
    await page.getByRole('button', { name: new RegExp(`Edit ${agentOption.label} roles and status`) }).click()
    await memberEditor.getByRole('checkbox', { name: new RegExp(roleName) }).uncheck()
    await memberEditor.locator('select').selectOption('active')
    await memberEditor.getByRole('button', { name: /Save member/i }).click()
    await page.getByText('Member access saved.').waitFor()

    // Reporting lines are saved and removed reversibly.
    await page.getByLabel('Reporting manager').selectOption(agentOption.value)
    await page.getByLabel('Reporting report').selectOption(secondAgentOption.value)
    await page.getByRole('button', { name: /Save reporting line/i }).click()
    await page.getByText('Reporting line saved.').waitFor()
    const orgLines = page.locator('.pm-team-org-lines')
    await orgLines.getByText(secondAgentOption.label, { exact: true }).waitFor()
    await orgLines.getByText(`Reports to ${agentOption.label}`, { exact: true }).waitFor()
    await page.getByRole('button', { name: `Remove reporting line for ${secondAgentOption.label}` }).click()
    await page.getByText('Reporting line removed.').waitFor()
    await page.locator('.pm-team-org-lines').waitFor({ state: 'detached' })
    await page.getByRole('button', { name: new RegExp(`Remove ${agentOption.label} from this team`) }).click()
    await page.getByRole('button', { name: 'Confirm', exact: true }).click()
    await page.locator('.pm-team-members').getByText(agentOption.label, { exact: true }).waitFor({ state: 'detached' })
    await page.getByRole('button', { name: `Delete role ${roleName}` }).click()
    await page.getByText('Team roles saved.').waitFor()
    await page.locator('.pm-team-roles').getByText(roleName, { exact: true }).waitFor({ state: 'detached' })
    await page.getByRole('button', { name: new RegExp(`Remove ${secondAgentOption.label} from this team`) }).click()
    await page.getByRole('button', { name: 'Confirm', exact: true }).click()
    await page.locator('.pm-team-members').getByText(secondAgentOption.label, { exact: true }).waitFor({ state: 'detached' })

    // Coordination and limits save and restore the fixture's original state.
    const patternSelect = page.getByLabel('Coordination pattern')
    const initialPattern = await patternSelect.inputValue()
    const initialLead = initialPattern === 'leader-led'
      ? await page.getByLabel('Lead agent').inputValue()
      : ''
    const initialMax = await page.getByLabel('Maximum concurrent runs').inputValue()
    const initialScheduling = await page.getByLabel('Scheduling').inputValue()
    await patternSelect.selectOption('peer')
    await page.getByLabel('Maximum concurrent runs').fill('3')
    await page.getByLabel('Scheduling').selectOption('off')
    await page.getByRole('button', { name: /Save coordination/i }).click()
    await page.getByText('Coordination and limits saved.').waitFor()
    await patternSelect.selectOption(initialPattern)
    if (initialPattern === 'leader-led') {
      await page.getByLabel('Lead agent').selectOption(initialLead)
    }
    await page.getByLabel('Maximum concurrent runs').fill(initialMax)
    await page.getByLabel('Scheduling').selectOption(initialScheduling)
    await page.getByRole('button', { name: /Save coordination/i }).click()
    await page.getByText('Coordination and limits saved.').waitFor()

    const taskName = `Smoke task ${width} ${Date.now()}`
    await page.getByRole('button', { name: /New task/i }).click()
    await page.getByLabel('New team task title').fill(taskName)
    await page.getByRole('button', { name: /Add task/i }).click()
    await page.locator('.pm-team-task-detail').waitFor()
    await page.locator('.pm-team-task-detail').getByText(taskName, { exact: true }).waitFor()
    await page.getByLabel('Task status').selectOption('done')
    await page.getByRole('button', { name: /Save task/i }).click()
    await page.getByText('Task updated.').first().waitFor()
    await page.getByRole('button', { name: /Delete task/i }).click()
    await page.getByRole('button', { name: /Confirm delete/i }).click()
    await page.locator('.pm-team-task-detail').waitFor({ state: 'detached' })
    await page.goto(`${base}${teamHref}`)
    await page.locator('.pm-team-hero').waitFor()
    assert.equal(await page.getByText(taskName, { exact: true }).count(), 0, 'deleted task should not remain on the board')
    await page.goto(`${base}/teams`)

    // Settings tabs and local display preference.
    await page.goto(`${base}/settings`)
    await page.getByRole('heading', { name: 'Settings' }).waitFor()
    await page.getByRole('tab', { name: 'Privacy' }).click()
    await page.getByRole('heading', { name: 'Privacy and local access' }).waitFor()
    await page.getByRole('tab', { name: 'Sources' }).click()
    await page.getByRole('heading', { name: 'Sources and integrations' }).waitFor()
    await page.getByText('OpenClaw, Hermes and other machines').waitFor()
    await page.getByRole('tab', { name: 'Automation' }).click()
    await page.getByRole('heading', { name: 'Automation' }).waitFor()
    await page.getByText('Global heartbeat control').waitFor()
    await page.getByRole('tab', { name: 'Usage' }).click()
    await page.getByRole('heading', { name: 'Usage' }).waitFor()
    await page.getByRole('tab', { name: 'Advanced' }).click()
    await page.getByRole('heading', { name: 'Advanced and help' }).waitFor()
    await page.getByText('Keyboard shortcuts').waitFor()
    await page.getByText('Settings support report').waitFor()
    await page.getByRole('tab', { name: 'Display' }).click()
    await page.getByRole('button', { name: 'Dark', exact: true }).click()
    assert.ok(await page.locator('html').evaluate(element => element.classList.contains('dark')), 'dark appearance did not apply')
    await page.getByRole('button', { name: 'System', exact: true }).click()
    const startInChats = page.getByRole('button', { name: /Start in chats/ })
    const pressed = await startInChats.getAttribute('aria-pressed')
    await startInChats.click()
    assert.equal(await startInChats.getAttribute('aria-pressed'), pressed === 'true' ? 'false' : 'true')
    await startInChats.click()
    const pauseWorld = page.getByRole('button', { name: /Pause world effects/ })
    const pausePressed = await pauseWorld.getAttribute('aria-pressed')
    await pauseWorld.click()
    assert.equal(await pauseWorld.getAttribute('aria-pressed'), pausePressed === 'true' ? 'false' : 'true')
    await pauseWorld.click()
    const highContrast = page.getByRole('button', { name: /High contrast/ })
    const contrastBefore = await page.locator('html').getAttribute('data-contrast')
    await highContrast.click()
    assert.equal(await page.locator('html').getAttribute('data-contrast'), contrastBefore === 'high' ? null : 'high')
    await highContrast.click()
    await page.screenshot({ path: resolve(output, `settings-${width}.png`) })
    await fit(page, 'settings', width)

    // Library previews and persists a local prompt template.
    await page.goto(`${base}/library`)
    await page.getByRole('heading', { name: 'Library', exact: true }).waitFor()
    const preview = page.locator('.pm-library-preview output')
    assert.match(await preview.textContent() ?? '', /Compare Lark and Finch on speed and peak memory\./)
    await page.getByLabel('models value', { exact: true }).fill('Alpha and Beta')
    assert.match(await preview.textContent() ?? '', /Compare Alpha and Beta on speed and peak memory\./)
    await page.getByRole('button', { name: 'Save locally', exact: true }).click()
    await page.getByText('Template saved on this device.').waitFor()
    await page.getByRole('heading', { name: 'Saved templates' }).waitFor()
    await page.locator('.pm-library-skill-results li').first().waitFor({ timeout: 30000 })
    await page.getByLabel('Search skills and packs').fill('experiential')
    await page.locator('.pm-library-skill-results a').first().waitFor()
    await page.getByLabel('Search skills and packs').fill('')
    const coreTab = page.getByRole('tab', { name: /^Core \d+/ })
    await coreTab.click()
    await page.getByText(/of \d+ skills?/).waitFor()
    await page.getByRole('tab', { name: /^All \d+/ }).click()
    const firstSkillPin = page.locator('.pm-library-pin').first()
    const firstPinLabel = await firstSkillPin.getAttribute('aria-label')
    assert.match(firstPinLabel ?? '', /^Pin /, 'expected a pinnable skill')
    const pinnedSkillName = (firstPinLabel ?? '').slice(4)
    await firstSkillPin.click()
    await page.getByText('Skill pinned on this device.').waitFor()
    await page.getByRole('button', { name: `Unpin ${pinnedSkillName}` }).waitFor()
    await page.getByRole('button', { name: /Pinned only/ }).click()
    assert.ok(await page.locator('.pm-library-skill-results li').count() >= 1, 'pinned filter should show the pinned skill')
    await page.getByRole('button', { name: /Pinned only/ }).click()
    await page.getByRole('button', { name: `Unpin ${pinnedSkillName}` }).click()
    await page.getByText('Skill unpinned on this device.').waitFor()
    await page.screenshot({ path: resolve(output, `library-${width}.png`) })
    await fit(page, 'library', width)

    // Skill detail, client-only new skill and topic wizard stay in the Worlds shell.
    await page.locator('.pm-library-skill-results a').first().click()
    await page.locator('.pm-worlds-editor-card').waitFor()
    await page.locator('.pm-worlds-frame').waitFor()
    await page.locator('.pm-worlds-editor-card').getByText(pinnedSkillName, { exact: true }).first().waitFor()
    await page.locator('.pm-worlds-editor-card .monaco-editor').waitFor()
    await page.waitForTimeout(250)
    await page.locator('.pm-team-back').click()
    await page.getByRole('heading', { name: 'Library', exact: true }).waitFor()
    await page.getByRole('link', { name: /New skill/i }).click()
    await page.locator('.pm-worlds-editor-card').getByText('New Skill', { exact: true }).first().waitFor()
    await page.locator('.pm-worlds-editor-card .monaco-editor').waitFor()
    await page.waitForTimeout(250)
    await page.locator('.pm-team-back').click()
    await page.getByRole('heading', { name: 'Library', exact: true }).waitFor()
    await page.getByRole('link', { name: /Topic skill wizard/i }).click()
    await page.locator('.pm-worlds-editor-card').getByText('Discover Skills', { exact: true }).waitFor()
    await page.locator('.pm-team-back').click()
    await page.getByRole('heading', { name: 'Library', exact: true }).waitFor()

    // Profile directory and one profile page.
    await page.goto(`${base}/profile`)
    await page.getByRole('heading', { name: 'Your agents' }).waitFor()
    await page.locator('.pm-profile-card').first().click()
    await page.getByRole('button', { name: 'Overview' }).waitFor()
    assert.ok(await page.getByRole('button', { name: 'Chat' }).isEnabled(), 'profile chat should be ready for the default membership')
    await page.getByRole('button', { name: 'Instructions', exact: true }).click()
    await page.getByRole('heading', { name: 'Instructions', exact: true }).waitFor()
    await page.getByLabel('Starting instructions').waitFor()
    assert.ok(await page.getByRole('button', { name: 'Save instructions' }).isDisabled(), 'clean instructions should not save')
    await page.getByRole('button', { name: 'Files', exact: true }).click()
    await page.getByRole('heading', { name: 'Files', exact: true }).waitFor()
    await page.getByLabel('New file path').waitFor()
    await page.getByRole('button', { name: 'Appearance', exact: true }).click()
    await page.getByRole('heading', { name: 'Appearance', exact: true }).waitFor()
    assert.ok((await page.getByLabel('Agent display name').inputValue()).length > 0, 'profile appearance missing agent name')
    assert.ok(await page.getByRole('button', { name: 'Save profile' }).isEnabled(), 'profile edit form should be saveable')
    await page.getByRole('button', { name: 'Overview', exact: true }).click()
    await page.getByText('Profile updated').waitFor()
    await page.screenshot({ path: resolve(output, `profile-${width}.png`) })
    await fit(page, 'profile', width)
    const profileUrl = page.url()
    const agentIdMatch = profileUrl.match(/\/(?:profile|agents)\/([^/?]+)/)
    if (agentIdMatch) {
      await page.goto(`${base}/agents/${encodeURIComponent(decodeURIComponent(agentIdMatch[1]))}`)
      await page.locator('.pm-worlds-editor-card').waitFor()
      await page.locator('.pm-worlds-frame').waitFor()
      await page.getByRole('tab', { name: 'Files' }).waitFor()
      await page.getByRole('tab', { name: 'Prompt' }).click()
      await page.getByRole('tab', { name: 'Prompt' }).waitFor()
    }

    // Connect renders inside the shared shell and keeps its Back path.
    await page.goto(`${base}/connect`)
    await page.getByRole('heading', { name: 'Give your agents a home' }).waitFor()
    await page.getByRole('button', { name: /Choose a folder/ }).click()
    await page.getByRole('heading', { name: 'Agent folders' }).waitFor()
    await page.getByRole('button', { name: /Back/ }).click()
    await page.getByRole('heading', { name: 'Give your agents a home' }).waitFor()
    await page.screenshot({ path: resolve(output, `connect-${width}.png`) })
    await fit(page, 'connect', width)

    // Portable agent definitions are reviewed client-side before creation.
    await page.getByRole('button', { name: /Import agent definition/i }).click()
    await page.getByRole('heading', { name: 'Import an agent' }).waitFor()
    await page.getByLabel('Agent definition text').fill('This text has no agent heading')
    await page.getByRole('button', { name: /Read definition/i }).click()
    await page.getByRole('alert').getByText(/Agent name/i).waitFor()
    const importFirst = resolve(output, `import-first-${width}.md`)
    const importSecond = resolve(output, `import-second-${width}.json`)
    writeFileSync(importFirst, '# Field Scout\n\nReview approved folders and cite evidence.\n')
    writeFileSync(importSecond, JSON.stringify({
      name: 'Field Scout', description: 'Duplicate name should be resolved before import',
      instructions: 'Inspect approved folders only.',
    }))
    await page.getByLabel('Agent definition files').setInputFiles([importFirst, importSecond])
    await page.getByText(/2 definitions selected.*duplicate names/i).waitFor()
    await page.getByRole('alert').getByText(/duplicates another selected definition/i).first().waitFor()
    assert.ok(await page.getByRole('button', { name: /Import 2 agents/i }).isDisabled(), 'duplicate names should block import')
    await page.getByRole('button', { name: `Remove import-second-${width}.json` }).click()
    await page.getByLabel('Agent name').waitFor()
    assert.equal(await page.getByText(/duplicates another selected definition/i).count(), 0, 'duplicate warning should clear')
    assert.ok(await page.getByRole('button', { name: 'Import agent', exact: true }).isEnabled(), 'single reviewed definition should be importable')
    await page.getByRole('button', { name: /Back/ }).click()
    await page.getByRole('heading', { name: 'Give your agents a home' }).waitFor()

    // Explore a sample opens five simulated agents and exits cleanly.
    await page.getByRole('link', { name: /Explore a sample/i }).click()
    await page.waitForURL(/\/world\?sample=1/)
    await page.locator('.pm-world-sample-banner').waitFor()
    assert.match(await page.locator('.pm-world-sample-banner').innerText(), /simulated agents/i)
    assert.equal(await page.locator('.pm-island-seat').count(), 5, 'sample world should show five simulated agents')
    await page.getByRole('button', { name: 'Exit sample', exact: true }).click()
    await page.waitForFunction(() => !window.location.search.includes('sample'))
    await page.locator('.pm-world-sample-banner').waitFor({ state: 'detached' })

    // Account is its own route and the selected world theme carries to it.
    await page.evaluate(() => localStorage.setItem('prompt-manager.landscape', 'orbit'))
    await page.goto(`${base}/account`)
    await page.getByRole('heading', { name: 'Account', exact: true }).waitFor()
    assert.equal(await page.locator('.pm-world-frame').getAttribute('data-world'), 'orbit')
    assert.equal(await page.evaluate(() => getComputedStyle(document.querySelector('.pm-world-frame')).getPropertyValue('--accent').trim()), '#cbb6ff')
    assert.equal(await page.getByRole('link', { name: /Manage billing on Vrooli/i }).getAttribute('href'), 'https://vrooli.com/account')
    assert.equal(await page.getByRole('link', { name: /Compare plans and support development/i }).getAttribute('href'), 'https://vrooli.com/pricing')
    await page.screenshot({ path: resolve(output, `account-${width}.png`) })
    await fit(page, 'account', width)
    await page.goto(`${base}/settings`)
    await page.getByRole('heading', { name: 'Settings' }).waitFor()
    assert.equal(await page.locator('.pm-world-frame').getAttribute('data-world'), 'orbit')
    await page.evaluate(() => localStorage.setItem('prompt-manager.landscape', 'meadow'))

    assert.deepEqual(errors, [], `page errors at ${width}: ${errors.join('; ')}`)
    console.log('PASS', width)
    await page.close()
  }
} finally {
  await browser.close()
}
