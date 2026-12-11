import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest'
import { installExperienceTelemetry, type AgentController } from '../../experience/agent.js'

interface CapturedBody {
  v: number
  sessionId: string
  build?: string
  events: Array<Record<string, unknown>>
}

let controller: AgentController | null = null
let bodies: CapturedBody[] = []
let fetchMock: ReturnType<typeof vi.fn>

beforeAll(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-01-01T00:00:00Z'))
  document.body.innerHTML = `
    <main data-experience-region="workspace">
      <button data-testid="save" aria-label="Save changes">Save</button>
      <input data-testid="password" type="password" name="password" aria-label="Password" />
      <a data-testid="docs" href="/docs">Docs</a>
    </main>
  `

  fetchMock = vi.fn(async (_url: string, init?: { body?: string }) => {
    bodies.push(JSON.parse(String(init?.body)) as CapturedBody)
    return { ok: true } as Response
  })
  vi.stubGlobal('fetch', fetchMock)
  ;(window as unknown as { fetch: typeof fetch }).fetch = fetchMock as unknown as typeof fetch

  controller = installExperienceTelemetry({
    endpoint: '/collect',
    scenario: 'demo',
    sample: 1,
    captureLabels: true,
    performance: false,
    maxEvents: 1000,
    routeParams: { primary: ['commit'] },
    captureAgent: 'agent-current123456',
  })
})

afterAll(() => {
  controller?.flush(false)
  controller?.disable()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('experience agent', () => {
  it('installs a debug controller on the window', () => {
    expect(controller).not.toBeNull()
    expect((window as unknown as { __vrooliExperience?: AgentController }).__vrooliExperience).toBe(controller)
    expect(controller!.status().sessionId).toMatch(/^[A-Za-z0-9_-]{8,64}$/)
    expect(sessionStorage.getItem('vrooli.experience.session.agent-current123456')).toBe(controller!.status().sessionId)
  })

  it('captures semantic actions, redacted fields, navigation keys, and friction', () => {
    bodies.length = 0
    const button = document.querySelector('[data-testid="save"]') as HTMLButtonElement
    button.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 12, clientY: 24 }))
    vi.advanceTimersByTime(50)

    const password = document.querySelector('[data-testid="password"]') as HTMLInputElement
    password.dispatchEvent(new FocusEvent('focusin', { bubbles: true }))
    password.value = 'super-secret-value'
    password.dispatchEvent(new Event('input', { bubbles: true }))
    vi.advanceTimersByTime(1000)
    password.dispatchEvent(new FocusEvent('focusout', { bubbles: true }))

    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true }))
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', bubbles: true }))
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', ctrlKey: true, bubbles: true }))

    // Let the dead-click heuristic observe a quiet window.
    vi.advanceTimersByTime(900)
    controller!.flush(false)

    expect(bodies).toHaveLength(1)
    const events = bodies[0]!.events
    const types = events.map((event) => event.type)
    expect(types).toContain('session_start')
    expect(types).toContain('route')
    expect(types).toContain('action')
    expect(types).toContain('field')
    expect(types).toContain('key')
    expect(types).toContain('friction')
    expect(events.length).toBe(bodies[0]!.events.length)

    const click = events.find((event) => event.type === 'action') as Record<string, any>
    expect(click.action).toBe('click')
    expect(click.element.testId).toBe('save')
    expect(click.element.name).toBe('Save changes')
    expect(click.element.region).toBe('workspace')

    const blur = events.find((event) => event.type === 'field' && event.phase === 'blur') as Record<string, any>
    expect(blur.field.name).toBe('[redacted]')
    expect(blur.field.sensitive).toBe(true)
    expect(blur.field.durationMs).toBeGreaterThanOrEqual(1000)
    expect(blur.field.edited).toBe(true)

    const keys = events.filter((event) => event.type === 'key').map((event) => event.key)
    expect(keys).toContain('Tab')
    expect(keys).toContain('Mod+Z')
    expect(keys).not.toContain('a')

    const kinds = events.filter((event) => event.type === 'friction').map((event) => event.kind)
    expect(kinds).toContain('undo')
    expect(kinds).toContain('dead_click')

    expect(JSON.stringify(bodies[0])).not.toContain('super-secret-value')
  })

  it('keeps only scenario-approved query values in route events', () => {
    bodies.length = 0
    window.history.pushState({}, '', '/?file=private%2Fname&primary=commit&reviewScenario=ai-gateway#secret')
    controller!.flush(false)
    const routes = bodies.flatMap((body) => body.events).filter((event) => event.type === 'route')
    expect(routes.at(-1)?.route).toBe('/?primary=commit')
    expect(JSON.stringify(routes)).not.toContain('private')
    expect(JSON.stringify(routes)).not.toContain('ai-gateway')
    expect(JSON.stringify(routes)).not.toContain('#secret')
  })

  it('reads the accessible name without visually hidden status labels', () => {
    bodies.length = 0
    const button = document.createElement('button')
    button.setAttribute('data-testid', 'reconnect')
    button.innerHTML = '<span data-testid="button-label">Reconnect to job</span><span class="rcl-visually-hidden" aria-hidden="true">Working…</span>'
    document.body.appendChild(button)
    button.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 40, clientY: 60 }))
    vi.advanceTimersByTime(900)
    controller!.flush(false)

    const click = bodies.flatMap((body) => body.events).find((event) => event.type === 'action' && (event.element as Record<string, unknown> | undefined)?.testId === 'reconnect') as Record<string, any>
    expect(click.element.tag).toBe('button')
    expect(click.element.name).toBe('Reconnect to job')
    expect(click.element.name).not.toContain('Working')
    button.remove()
  })

  it('counts repeated clicks on a non-interactive surface but not a single dead click', () => {
    bodies.length = 0
    const dialog = document.createElement('div')
    dialog.setAttribute('role', 'dialog')
    dialog.setAttribute('data-testid', 'modal')
    const empty = document.createElement('div')
    empty.textContent = 'spacer'
    dialog.appendChild(empty)
    document.body.appendChild(dialog)
    for (let index = 0; index < 4; index += 1) {
      empty.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 120 + index, clientY: 140 }))
    }
    vi.advanceTimersByTime(1200)
    controller!.flush(false)

    const friction = bodies.flatMap((body) => body.events).filter((event) => event.type === 'friction') as Array<Record<string, any>>
    // A single click is not a dead control; four are a missing affordance.
    expect(friction.some((event) => event.kind === 'dead_click' && event.element?.testId === 'modal')).toBe(false)
    expect(friction.some((event) => event.kind === 'repeated_action' && event.element?.testId === 'modal')).toBe(true)
    expect(friction.some((event) => event.kind === 'rage_click' && event.element?.testId === 'modal')).toBe(true)
    const rage = friction.find((event) => event.kind === 'rage_click' && event.element?.testId === 'modal')
    expect(rage?.detail?.interactive).toBe(false)
    dialog.remove()
  })

  it('turns repetition and selection on a warning/error into a message flag', () => {
    bodies.length = 0
    const alert = document.createElement('div')
    alert.setAttribute('role', 'status')
    alert.setAttribute('data-testid', 'queue-blocker')
    const text = document.createElement('p')
    text.textContent = 'Staged files overlap a stale queued group. Open the group to clear it.'
    alert.appendChild(text)
    document.body.appendChild(alert)

    for (let index = 0; index < 4; index += 1) {
      text.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 60 + index, clientY: 90 }))
    }
    const range = document.createRange()
    range.selectNodeContents(text)
    const selection = window.getSelection()!
    selection.removeAllRanges()
    selection.addRange(range)
    document.dispatchEvent(new Event('selectionchange'))
    vi.advanceTimersByTime(1200)
    controller!.flush(false)

    const events = bodies.flatMap((body) => body.events)
    const flags = events.filter((event) => event.type === 'friction' && event.kind === 'message_flag') as Array<Record<string, any>>
    expect(flags.map((event) => event.detail?.via)).toEqual(expect.arrayContaining(['rage', 'repeated', 'selection']))
    expect(flags.every((event) => event.element?.testId === 'queue-blocker')).toBe(true)
    expect(events.some((event) => event.type === 'friction' && event.kind === 'rage_click' && event.element?.testId === 'queue-blocker')).toBe(false)
    expect(events.some((event) => event.type === 'friction' && event.kind === 'repeated_action' && event.element?.testId === 'queue-blocker')).toBe(false)
    expect(JSON.stringify(bodies)).not.toContain('stale queued group')
    alert.remove()
  })

  it('recognizes a message surface that carries no live-region role', () => {
    bodies.length = 0
    const toast = document.createElement('div')
    toast.setAttribute('data-testid', 'feedback.toast')
    toast.textContent = 'Could not save the queued selection.'
    document.body.appendChild(toast)
    for (let index = 0; index < 4; index += 1) {
      toast.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 200 + index, clientY: 300 }))
    }
    vi.advanceTimersByTime(1200)
    controller!.flush(false)
    const flags = bodies.flatMap((body) => body.events).filter((event) => event.type === 'friction' && event.kind === 'message_flag') as Array<Record<string, any>>
    expect(flags.some((event) => event.element?.testId === 'feedback.toast' && event.detail?.via === 'rage')).toBe(true)
    toast.remove()
  })

  it('never records printable keystrokes', () => {
    const joined = JSON.stringify(bodies)
    expect(joined).not.toContain('"key":"a"')
    expect(joined).not.toContain('super-secret-value')
  })

  it('refuses to install when the operator disabled it or sampling excludes the session', () => {
    localStorage.setItem('vrooli.experience.disabled', '1')
    expect(installExperienceTelemetry({ endpoint: '/collect', scenario: 'demo' })).toBeNull()
    localStorage.removeItem('vrooli.experience.disabled')

    expect(installExperienceTelemetry({ endpoint: '/collect', scenario: 'demo', sample: 0 })).toBeNull()
  })
})

describe('element identity and text safety', () => {
  it('attributes a click on an inner label span to its button', () => {
    document.body.insertAdjacentHTML('beforeend', '<button data-testid="stage-all"><span data-testid="button-label">Stage All</span></button>')
    bodies.length = 0
    document.querySelector('[data-testid="button-label"]')!.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 10, clientY: 10 }))
    controller!.flush(false)
    const action = bodies
      .flatMap((body) => body.events)
      .find((event) => event.type === 'action' && (event.element as Record<string, unknown> | undefined)?.name === 'Stage All')
    expect(action).toBeTruthy()
    expect((action!.element as Record<string, unknown>).tag).toBe('button')
  })

  it('never reads a field value as its name', () => {
    document.body.insertAdjacentHTML(
      'beforeend',
      '<textarea data-testid="commit-message-description">Generated commit message with private details</textarea>',
    )
    const field = document.querySelector('[data-testid="commit-message-description"]') as HTMLTextAreaElement
    field.value = 'Typed commit message with private details'
    bodies.length = 0
    field.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }))
    controller!.flush(false)
    const json = JSON.stringify(bodies)
    expect(json).not.toContain('private details')
  })

  it('keeps exception class and source location while dropping error text and URL secrets', () => {
    bodies.length = 0
    window.dispatchEvent(new ErrorEvent('error', {
      message: 'TypeError: token=exception-secret',
      filename: 'https://app.example/assets/main.js?token=url-secret#private-fragment',
      lineno: 42,
      error: new TypeError('token=exception-secret'),
    }))
    controller!.flush(false)

    const error = bodies.flatMap((body) => body.events).find((event) => event.type === 'error')
    expect(error).toMatchObject({
      type: 'error', message: 'TypeError', source: 'https://app.example/assets/main.js', line: 42,
    })
    expect(JSON.stringify(bodies)).not.toContain('exception-secret')
    expect(JSON.stringify(bodies)).not.toContain('url-secret')
    expect(JSON.stringify(bodies)).not.toContain('private-fragment')
  })

  it('never copies alert or container text into an element name', () => {
    document.body.insertAdjacentHTML(
      'beforeend',
      '<div role="alert" data-testid="feedback.toast">Could not save queued selection [already_exists] secret-path</div>'
      + '<section data-testid="queued-stage-selections">Queued commit selections with lots of detail</section>',
    )
    bodies.length = 0
    document.querySelector('[data-testid="feedback.toast"]')!.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }))
    document.querySelector('[data-testid="queued-stage-selections"]')!.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }))
    controller!.flush(false)
    const json = JSON.stringify(bodies)
    expect(json).not.toContain('secret-path')
    expect(json).not.toContain('lots of detail')
  })

  it('records explicit UI signals with scalar-only detail', () => {
    bodies.length = 0
    controller!.signal('scroll_restore', { container: 'changes-scroll-region', scope: 'overview', expected: 808, actual: 4, ok: false, note: 'line one\nline two' })
    controller!.flush(false)

    const events = bodies.flatMap(body => body.events)
    const signal = events.find(event => event.type === 'signal') as Record<string, unknown> | undefined
    expect(signal).toMatchObject({ name: 'scroll_restore', detail: { container: 'changes-scroll-region', scope: 'overview', expected: 808, actual: 4, ok: false, note: 'line one line two' } })
  })

  it('captures queue task markers without collecting undeclared detail', () => {
    bodies.length = 0
    const detail = {
      operation: 'queue-admission',
      taskId: 'a4ecce50-1748-4081-917a-58f833e10827',
      selectionId: 'ca27e18a-8351-4ac1-8c37-2c3e4df1b8dd',
    }
    controller!.signal('task.start', { ...detail, actionToRequestMs: 12, path: '/private/repo/file' })
    controller!.signal('task.finish', { ...detail, status: 'succeeded', backendDurationMs: 145, message: 'private text' })
    controller!.signal('task.start', { ...detail, taskId: '/private/repo/file' })
    controller!.flush(false)

    const signals = bodies.flatMap(body => body.events).filter(event => event.type === 'signal')
    expect(signals.map(({ name, detail }) => ({ name, detail }))).toEqual([
      { name: 'task.start', detail: { ...detail, actionToRequestMs: 12 } },
      { name: 'task.finish', detail: { ...detail, status: 'succeeded', backendDurationMs: 145 } },
    ])
  })

})
