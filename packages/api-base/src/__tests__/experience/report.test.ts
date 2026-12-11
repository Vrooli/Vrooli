import { afterEach, describe, expect, it } from 'vitest'
import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import {
  analyzeExperience,
  buildSessions,
  loadDeclaredSpec,
  renderFrictionMarkdown,
  routeMatches,
} from '../../experience/report.js'
import type { ExperienceBatch, ExperienceEvent } from '../../experience/types.js'

const dirs: string[] = []

function tempDir(): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'experience-report-'))
  dirs.push(dir)
  return dir
}

afterEach(() => {
  while (dirs.length > 0) fs.rmSync(dirs.pop()!, { recursive: true, force: true })
})

const element = (fp: string, testId: string, name: string) => ({
  tag: 'button', testId, name, role: 'button', path: `button[data-testid="${testId}"]`, fp,
})

function makeSession(sessionId: string, base: number): ExperienceBatch {
  let seq = 0
  const event = (type: string, ts: number, extra: Record<string, unknown>): ExperienceEvent => ({
    type, ts, seq: seq++, ...extra,
  } as ExperienceEvent)

  const events: ExperienceEvent[] = [
    event('session_start', base, { route: '/a', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false }),
    event('route', base, { route: '/a', via: 'load', scrollDepth: 0 }),
    event('action', base + 500, { action: 'click', element: element('save', 'save', 'Save'), hoverMs: 200 }),
    event('action', base + 1000, { action: 'click', element: element('open', 'open', 'Open') }),
    event('friction', base + 1200, { kind: 'dead_click', element: element('save', 'save', 'Save'), route: '/a', detail: { waitedMs: 700 } }),
    event('field', base + 1500, { phase: 'focus', field: { type: 'password', name: '[redacted]', sensitive: true } }),
    event('field', base + 2500, { phase: 'blur', field: { type: 'password', name: '[redacted]', sensitive: true, durationMs: 1000, edited: true } }),
    event('route', base + 3000, { route: '/b', via: 'push', scrollDepth: 0.5 }),
    event('action', base + 3400, { action: 'click', element: element('next', 'next', 'Next') }),
    event('error', base + 3500, { kind: 'error', message: 'boom' }),
    event('session_end', base + 4000, { activeMs: 4000, reason: 'hidden' }),
  ]
  return { v: 1, sessionId, scenario: 'demo', receivedAt: base + 4000, events }
}

function writeSpec(): string {
  const root = tempDir()
  fs.writeFileSync(path.join(root, 'index.json'), JSON.stringify({
    kind: 'experience-index',
    schemaVersion: '1.0.0',
    pages: [
      { id: 'a', path: 'pages/a.json', title: 'A', status: 'active' },
      { id: 'b', path: 'pages/b.json', title: 'B', status: 'active' },
    ],
    journeys: [{ id: 'go', path: 'journeys/go.json', title: 'Go', status: 'active' }],
  }))
  fs.mkdirSync(path.join(root, 'pages'))
  fs.mkdirSync(path.join(root, 'journeys'))
  fs.writeFileSync(path.join(root, 'pages', 'a.json'), JSON.stringify({ page: { id: 'a', routes: ['/a'] } }))
  fs.writeFileSync(path.join(root, 'pages', 'b.json'), JSON.stringify({ page: { id: 'b', routes: ['/b'] } }))
  fs.writeFileSync(path.join(root, 'journeys', 'go.json'), JSON.stringify({
    journey: { id: 'go', title: 'Go somewhere', purpose: 'Complete the declared path' },
    steps: [{ page: 'a', intent: 'Start here' }, { page: 'b', intent: 'Finish here' }],
  }))
  return root
}

describe('buildSessions', () => {
  it('groups batches and removes retried duplicates', () => {
    const batch = makeSession('abcdefgh12345678', 1_000_000)
    const sessions = buildSessions([batch, batch])
    expect(sessions).toHaveLength(1)
    expect(sessions[0]!.events).toHaveLength(11)
    expect(sessions[0]!.startedAt).toBe(1_000_000)
    expect(sessions[0]!.endedAt).toBe(1_004_000)
  })
})

describe('analyzeExperience', () => {
  const batches = [makeSession('abcdefgh12345678', 1_000_000), makeSession('abcdefgh87654321', 2_000_000)]

  it('derives totals, routes, controls, friction, fields, and errors', () => {
    const { report } = analyzeExperience(batches, { scenario: 'demo', minFlowCount: 2 })
    expect(report.totals.sessions).toBe(2)
    expect(report.totals.actions).toBe(6)
    expect(report.totals.routes).toBe(2)

    const routeA = report.routes.find((route) => route.route === '/a')!
    expect(routeA.visits).toBe(2)
    expect(routeA.medianDwellMs).toBe(3000)
    expect(routeA.firstActionMs).toBe(500)
    expect(routeA.actionsPerVisit).toBe(2)

    const save = report.controls.find((control) => control.testId === 'save')!
    expect(save.count).toBe(2)
    expect(save.medianHoverMs).toBe(200)
    expect(save.friction).toBe(2)

    const dead = report.friction.find((item) => item.kind === 'dead_click')!
    expect(dead.count).toBe(2)
    expect(dead.elements[0]!.testId).toBe('save')

    const field = report.fields.find((item) => item.name === '[redacted]')!
    expect(field.focuses).toBe(2)
    expect(field.editRate).toBe(1)
    expect(field.abandonmentRate).toBe(0)

    expect(report.errors[0]!.message).toBe('Error')
    expect(report.errors[0]!.count).toBe(2)
  })

  it('redacts legacy exception text and URL secrets from generated reports', () => {
    const batch = makeSession('secreterror123456', 3_000_000)
    batch.events = batch.events.map((event) => event.type === 'error'
      ? { ...event, message: 'TypeError: token=legacy-secret', source: 'https://app.example/main.js?token=legacy-secret#private' }
      : event)
    const { report } = analyzeExperience([batch], { scenario: 'demo' })
    const serialized = JSON.stringify(report)
    const markdown = renderFrictionMarkdown(report)

    expect(report.errors[0]).toMatchObject({ message: 'TypeError', sources: ['https://app.example/main.js'] })
    expect(serialized).not.toContain('legacy-secret')
    expect(serialized).not.toContain('private')
    expect(markdown).not.toContain('legacy-secret')
    expect(markdown).not.toContain('private')
  })

  it('ranks repeated flows and recommends the dead-click fix', () => {
    const { report, observedFlows } = analyzeExperience(batches, { scenario: 'demo', minFlowCount: 2 })
    expect(report.flows.length).toBeGreaterThan(0)
    expect(report.flows[0]!.count).toBeGreaterThanOrEqual(2)
    expect(observedFlows[0]!.kind).toBe('experience-observed-flow')
    expect(report.recommendations.some((item) => item.id === 'dead-clicks' && item.severity === 'high')).toBe(true)
    expect(report.notes.some((note) => note.includes('Fewer than three sessions'))).toBe(true)
  })

  it('compares declared journeys and keeps undeclared flows separate', () => {
    const specDir = writeSpec()
    const { report } = analyzeExperience(batches, { scenario: 'demo', specDir, minFlowCount: 2 })
    const journey = report.journeys.find((item) => item.journeyId === 'go')!
    expect(journey.sessionsMatched).toBe(2)
    expect(journey.coverage).toBe(1)
    expect(journey.medianDurationMs).toBe(3000)
    expect(journey.friction).toBe(2)
    expect(report.undeclaredFlows).toHaveLength(0)
  })

  it('renders a reviewable markdown report', () => {
    const { report } = analyzeExperience(batches, { scenario: 'demo', minFlowCount: 2 })
    const markdown = renderFrictionMarkdown(report)
    expect(markdown).toContain('# Experience friction: demo')
    expect(markdown).toContain('## What to fix first')
    expect(markdown).toContain('## Where time goes')
    expect(markdown).toContain('## Friction signals')
  })

  it('summarizes durable task spans without exposing task or job IDs', () => {
    const base = 1_000_000
    const taskSession: ExperienceBatch = {
      v: 1,
      sessionId: 'task-session-123456',
      scenario: 'demo',
      receivedAt: base + 7000,
      events: [
        { type: 'session_start', ts: base, seq: 0, route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false },
        { type: 'action', ts: base + 400, seq: 1, action: 'click', element: element('draft', 'draft', 'Draft') },
        { type: 'signal', ts: base + 500, seq: 2, name: 'task.start', detail: { operation: 'staged-message', taskId: 'request-12345678' } },
        { type: 'signal', ts: base + 6500, seq: 3, name: 'task.finish', detail: { operation: 'staged-message', taskId: 'request-12345678', jobId: 'message-12345678', status: 'succeeded', backendDurationMs: 5000 } },
        { type: 'signal', ts: base + 6600, seq: 4, name: 'task.start', detail: { operation: 'queue-admission', taskId: 'receipt-12345678', step: 'receipt_lookup' } },
        { type: 'signal', ts: base + 6900, seq: 5, name: 'task.finish', detail: { operation: 'queue-admission', taskId: 'receipt-12345678', step: 'receipt_lookup', status: 'succeeded' } },
        { type: 'session_end', ts: base + 7000, seq: 6, activeMs: 7000, reason: 'unload' },
      ],
    }
    const { report } = analyzeExperience([taskSession], { scenario: 'demo', taskOperations: ['staged-message', 'queue-admission'] })
    expect(report.tasks).toEqual([{
      operation: 'staged-message', starts: 1, linkedJobs: 1, finished: 1,
      medianDurationMs: 6000, totalDurationMs: 6000, backendMeasured: 1,
      medianBackendDurationMs: 5000, medianUiOverheadMs: 1000,
      outcomes: [{ status: 'succeeded', count: 1 }],
    }])
    expect(renderFrictionMarkdown(report)).toContain('## Task time')
    expect(renderFrictionMarkdown(report)).toContain('| staged-message | 1 | 1 | 1 | 1/1 |')
    expect(JSON.stringify(report)).not.toContain('request-12345678')
    expect(JSON.stringify(report)).not.toContain('message-12345678')
    expect(analyzeExperience([taskSession], { scenario: 'demo' }).report.tasks).toBeUndefined()
  })

  it('does not complete a task with a finish from another browser session', () => {
    const base = 1_000_000
    const detail = { operation: 'queue-admission', taskId: 'shared-task-1234' }
    const first: ExperienceBatch = {
      v: 1,
      sessionId: 'first-session-1234',
      scenario: 'demo',
      receivedAt: base + 500,
      automation: false,
      events: [
        { type: 'action', ts: base, seq: 0, action: 'click', element: element('queue', 'queue', 'Queue') },
        { type: 'signal', ts: base + 100, seq: 1, name: 'task.start', detail },
      ],
    }
    const second: ExperienceBatch = {
      ...first,
      sessionId: 'second-session-1234',
      receivedAt: base + 1000,
      events: [
        { type: 'action', ts: base + 600, seq: 0, action: 'click', element: element('queue', 'queue', 'Queue') },
        { type: 'signal', ts: base + 700, seq: 1, name: 'task.finish', detail: { ...detail, status: 'succeeded', jobId: 'foreign-job-1234' } },
        { type: 'signal', ts: base + 800, seq: 2, name: 'task.start', detail },
        { type: 'signal', ts: base + 900, seq: 3, name: 'task.finish', detail: { ...detail, status: 'failed' } },
      ],
    }
    const { report } = analyzeExperience([first, second], { scenario: 'demo', taskOperations: ['queue-admission'] })
    expect(report.tasks).toMatchObject([{
      starts: 2, finished: 1, linkedJobs: 0, medianDurationMs: 100,
      outcomes: [{ status: 'failed', count: 1 }],
    }])
    expect(renderFrictionMarkdown(report)).toContain('| queue-admission | 2 | 0 | 1 | 0/1 |')
  })

  it('handles an empty dataset without throwing', () => {
    const { report } = analyzeExperience([], { scenario: 'empty' })
    expect(report.totals.sessions).toBe(0)
    expect(report.notes.some((note) => note.includes('Fewer than three sessions'))).toBe(true)
    expect(report.window.from).toBeNull()
  })

  it('explains a corpus where every session had zero actions', () => {
    const idle: ExperienceBatch = {
      v: 1,
      sessionId: 'idlesession12345',
      scenario: 'demo',
      receivedAt: 1_011_000,
      events: [
        { type: 'session_start', ts: 1_000_000, seq: 0, route: '/', viewport: { width: 1440, height: 900, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false } as ExperienceEvent,
        { type: 'route', ts: 1_000_000, seq: 1, route: '/', via: 'load', scrollDepth: 0 } as ExperienceEvent,
        { type: 'session_end', ts: 1_011_000, seq: 2, activeMs: 11_000, reason: 'unload' } as ExperienceEvent,
      ],
    }
    const { report } = analyzeExperience([idle], { scenario: 'demo' })
    expect(report.totals.actions).toBe(0)
    expect(report.notes.some((note) => note.includes('No actions were recorded in any session'))).toBe(true)
    expect(report.sessionRefs?.[0]).toMatchObject({ actions: 0, returns: 0, activeMs: 11_000 })

    const markdown = renderFrictionMarkdown(report)
    expect(markdown).toContain('## Sessions')
    expect(markdown).toContain('| idlesess |')
  })

  it('caps visible idle gaps so an abandoned tab is not counted as work', () => {
    const base = 1_000_000
    const session: ExperienceBatch = {
      v: 1,
      sessionId: 'idle-gap-session-123',
      scenario: 'demo',
      receivedAt: base + 3 * 24 * 60 * 60 * 1000,
      automation: false,
      events: [
        { type: 'session_start', ts: base, seq: 0, route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false },
        { type: 'route', ts: base, seq: 1, route: '/', via: 'load', scrollDepth: 0 },
        { type: 'action', ts: base + 1000, seq: 2, action: 'click', element: element('a', 'a', 'A') },
        { type: 'action', ts: base + 10 * 60 * 1000, seq: 3, action: 'click', element: element('b', 'b', 'B') },
        { type: 'session_end', ts: base + 3 * 24 * 60 * 60 * 1000, seq: 4, activeMs: 0, reason: 'unload' },
      ],
    }
    const { report } = analyzeExperience([session], { scenario: 'demo' })
    expect(report.totals.activeMs).toBe(10 * 60 * 1000 + 1000)
    expect(report.routes[0]!.dwellMs).toBe(10 * 60 * 1000 + 1000)
    expect(report.totals.activeMs).toBeLessThan(3 * 24 * 60 * 60 * 1000)
    expect(report.notes.some((note) => note.includes('gaps over 5 minutes are capped'))).toBe(true)
  })

  it('drops undeclared query values and fragments from captured and historical routes', () => {
    const base = 1_000_000
    const session: ExperienceBatch = {
      v: 1,
      sessionId: 'route-session-id-123',
      scenario: 'demo',
      receivedAt: base + 1000,
      events: [
        { type: 'session_start', ts: base, seq: 0, route: '/?file=private%2Fname&primary=commit&reviewScenario=ai-gateway#secret', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false },
        { type: 'route', ts: base, seq: 1, route: '/?file=private%2Fname&primary=commit&reviewScenario=ai-gateway#secret', via: 'load', scrollDepth: 0 },
        { type: 'action', ts: base + 500, seq: 2, action: 'click', element: element('save', 'save', 'Save') },
        { type: 'session_end', ts: base + 1000, seq: 3, activeMs: 1000, reason: 'unload' },
      ],
    }
    const { report } = analyzeExperience([session], { scenario: 'demo', routeParams: { primary: ['commit'] } })
    expect(report.routes[0]!.route).toBe('/?primary=commit')
    expect(JSON.stringify(report)).not.toContain('private')
    expect(JSON.stringify(report)).not.toContain('ai-gateway')
    expect(JSON.stringify(report)).not.toContain('#secret')
  })

  it('can scope reports to recent sessions without deleting retained history', () => {
    const { report } = analyzeExperience(batches, { scenario: 'demo', sinceMs: 1_500_000 })
    expect(report.totals.sessions).toBe(1)
    expect(report.totals.actions).toBe(3)
    expect(report.notes.some((note) => note.includes('older data remains stored'))).toBe(true)
  })
})

describe('attribution', () => {
  function clickBatch(sessionId: string, base: number, automation: boolean): ExperienceBatch {
    let seq = 0
    const event = (type: string, ts: number, extra: Record<string, unknown>): ExperienceEvent => ({
      type, ts, seq: seq++, ...extra,
    } as ExperienceEvent)
    return {
      v: 1,
      sessionId,
      scenario: 'demo',
      receivedAt: base + 5000,
      ...(automation ? { automation: true } : { automation: false }),
      events: [
        event('session_start', base, { route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation }),
        event('route', base, { route: '/', via: 'load', scrollDepth: 0 }),
        event('action', base + 1000, { action: 'click', element: element('save', 'save', 'Save') }),
        event('session_end', base + 5000, { activeMs: 5000, reason: 'unload' }),
      ],
    }
  }

  it('excludes automation sessions from non-automated metrics and labels both sources', () => {
    const { report } = analyzeExperience([
      clickBatch('session1234567890', 1_000_000, false),
      clickBatch('robot1234567890', 2_000_000, true),
    ], { scenario: 'demo' })

    expect(report.totals.sessions).toBe(1)
    expect(report.totals.actions).toBe(1)
    expect(report.totals.automationSessions).toBe(1)
    expect(report.sessionRefs).toHaveLength(2)
    expect(report.sessionRefs?.map((session) => session.attribution).sort()).toEqual(['automation', 'non-automated'])
    expect(report.notes.some((note) => note.includes('automation-driven session(s) were excluded'))).toBe(true)
    expect(report.notes.some((note) => note.includes('does not confirm that a person was present'))).toBe(true)
    expect(report.recommendations.every((item) => item.id !== 'dead-clicks')).toBe(true)
  })

  it('includes automation sessions only when asked', () => {
    const { report } = analyzeExperience([
      clickBatch('session1234567890', 1_000_000, false),
      clickBatch('robot1234567890', 2_000_000, true),
    ], { scenario: 'demo', includeAutomation: true })

    expect(report.totals.sessions).toBe(2)
    expect(report.totals.actions).toBe(2)
    expect(report.totals.automationSessions).toBe(1)
  })

  it('keeps unattributed sessions out of non-automated and automation metrics', () => {
    const unknown = clickBatch('unknown12345678', 2_000_000, false)
    delete unknown.automation
    unknown.events = unknown.events.map((event) => {
      if (event.type !== 'session_start') return event
      const { automation: _automation, ...withoutAttribution } = event
      return withoutAttribution as ExperienceEvent
    })
    const batches = [
      clickBatch('session1234567890', 1_000_000, false),
      unknown,
      clickBatch('robot1234567890', 3_000_000, true),
    ]

    const defaultReport = analyzeExperience(batches, { scenario: 'demo' }).report
    expect(defaultReport.totals.sessions).toBe(1)
    expect(defaultReport.totals.actions).toBe(1)
    expect(defaultReport.sessionRefs?.map((session) => session.attribution).sort()).toEqual(['automation', 'non-automated', 'unknown'])
    expect(defaultReport.notes.some((note) => note.includes('unknown automation attribution were excluded'))).toBe(true)

    const optedInReport = analyzeExperience(batches, { scenario: 'demo', includeAutomation: true }).report
    expect(optedInReport.totals.sessions).toBe(2)
    expect(optedInReport.totals.actions).toBe(2)
  })

  it('ignores a partial session that never sent session_start and has no actions', () => {
    const fragment: ExperienceBatch = {
      v: 1,
      sessionId: 'fragment12345678',
      scenario: 'demo',
      receivedAt: 1_005_000,
      events: [
        { type: 'visibility', ts: 1_000_000, seq: 0, state: 'hidden' } as ExperienceEvent,
      ],
    }
    const { report } = analyzeExperience([fragment, clickBatch('session1234567890', 2_000_000, false)], { scenario: 'demo' })
    expect(report.totals.sessions).toBe(1)
    expect(report.sessionRefs).toHaveLength(1)
    expect(report.notes.some((note) => note.includes('partial session(s)'))).toBe(true)
  })
})

describe('leaving and returning', () => {
  function makeAwaySession(sessionId: string, base: number): ExperienceBatch {
    let seq = 0
    const event = (type: string, ts: number, extra: Record<string, unknown>): ExperienceEvent => ({
      type, ts, seq: seq++, ...extra,
    } as ExperienceEvent)
    return {
      v: 1,
      sessionId,
      scenario: 'demo',
      receivedAt: base + 80_000,
      events: [
        event('session_start', base, { route: '/slow', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false }),
        event('route', base, { route: '/slow', via: 'load', scrollDepth: 0 }),
        event('visibility', base + 2_000, { state: 'hidden' }),
        event('visibility', base + 42_000, { state: 'visible' }),
        event('visibility', base + 45_000, { state: 'hidden' }),
        event('visibility', base + 75_000, { state: 'visible' }),
        event('session_end', base + 80_000, { activeMs: 10_000, reason: 'hidden' }),
      ],
    }
  }

  it('attributes hidden time to the current route and excludes it from active time', () => {
    const { report } = analyzeExperience([makeAwaySession('awaysession12345', 1_000_000)], { scenario: 'demo' })
    expect(report.totals.returns).toBe(2)
    expect(report.totals.awayMs).toBe(70_000)
    expect(report.totals.activeMs).toBe(10_000)

    const route = report.routes.find((item) => item.route === '/slow')!
    expect(route.returns).toBe(2)
    expect(route.awayMs).toBe(70_000)
    expect(route.medianAwayMs).toBe(35_000)
    // Dwell is foreground time: the 70 s away is not counted as time on route.
    expect(route.medianDwellMs).toBe(10_000)
  })

  it('raises an advisory recommendation but never a verdict', () => {
    const { report } = analyzeExperience([makeAwaySession('awaysession12345', 1_000_000)], { scenario: 'demo' })
    const friction = report.friction.find((item) => item.kind === 'leave_and_return')!
    expect(friction.count).toBe(2)
    expect(friction.routes[0]).toEqual({ route: '/slow', count: 2 })

    const recommendation = report.recommendations.find((item) => item.id === 'leave-and-return')!
    expect(recommendation.severity).toBe('high')
    expect(recommendation.evidence).toContain('median 35s away')

    const markdown = renderFrictionMarkdown(report)
    expect(markdown).toContain('## Leaving and returning')
    expect(markdown).toContain('| /slow | 2 |')
  })

  it('does not flag a brief or single hide', () => {
    const batch = makeAwaySession('awaysession67890', 1_000_000)
    batch.events = batch.events.filter((event) => event.ts !== 1_045_000 && event.ts !== 1_075_000)
    const { report } = analyzeExperience([batch], { scenario: 'demo' })
    expect(report.totals.returns).toBe(1)
    expect(report.friction.some((item) => item.kind === 'leave_and_return')).toBe(false)
    expect(report.recommendations.some((item) => item.id === 'leave-and-return')).toBe(false)
  })
  it('does not attribute the global dead-click count to the top element', () => {
    const { report } = analyzeExperience([
      {
        v: 1,
        sessionId: 'deadclick123456',
        scenario: 'demo',
        receivedAt: 1_010_000,
        events: [
          { type: 'session_start', ts: 1_000_000, seq: 0, route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false } as ExperienceEvent,
          { type: 'route', ts: 1_000_000, seq: 1, route: '/', via: 'load', scrollDepth: 0 } as ExperienceEvent,
          ...Array.from({ length: 3 }, (_v, index) => ({ type: 'friction', ts: 1_001_000 + index, seq: 2 + index, kind: 'dead_click', element: { fp: 'a', testId: 'first', tag: 'button', path: 'button', name: 'First', count: 1 }, route: '/' } as unknown as ExperienceEvent)),
          ...Array.from({ length: 7 }, (_v, index) => ({ type: 'friction', ts: 1_002_000 + index, seq: 10 + index, kind: 'dead_click', element: { fp: 'b', testId: 'second', tag: 'button', path: 'button', name: 'Second', count: 1 }, route: '/' } as unknown as ExperienceEvent)),
          { type: 'session_end', ts: 1_010_000, seq: 30, activeMs: 10_000, reason: 'unload' } as ExperienceEvent,
        ],
      },
    ], { scenario: 'demo' })
    const recommendation = report.recommendations.find((item) => item.id === 'dead-clicks')!
    expect(recommendation.title).toContain('second')
    expect(recommendation.evidence).toContain('7 click(s) on second')
    expect(recommendation.evidence).toContain('10 across 2 control(s)')
  })
})

describe('capture attribution', () => {
  function containerSession(): ExperienceBatch {
    return {
      v: 1,
      sessionId: 'containers123456',
      scenario: 'demo',
      receivedAt: 1_010_000,
      events: [
        { type: 'session_start', ts: 1_000_000, seq: 0, route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false } as ExperienceEvent,
        { type: 'route', ts: 1_000_000, seq: 1, route: '/', via: 'load', scrollDepth: 0 } as ExperienceEvent,
        ...Array.from({ length: 9 }, (_v, index) => ({
          type: 'friction', ts: 1_001_000 + index, seq: 2 + index, kind: 'dead_click',
          element: { fp: 'dialog', testId: 'commit-message-suggestions', role: 'dialog', tag: 'section', path: 'section', count: 1 },
          route: '/', detail: { waitedMs: 700 },
        } as unknown as ExperienceEvent)),
        { type: 'session_end', ts: 1_010_000, seq: 30, activeMs: 10_000, reason: 'unload' } as ExperienceEvent,
      ],
    }
  }

  it('reports repeated clicks on a surface that is not a control', () => {
    const base = containerSession()
    const bursts = Array.from({ length: 2 }, (_v, index) => ({
      type: 'friction', ts: 1_002_000 + index, seq: 20 + index, kind: 'rage_click',
      element: { fp: 'row', testId: 'queued-group-row', tag: 'li', path: 'li', count: 1, interactive: false },
      route: '/', detail: { clicks: 4, windowMs: 1500, interactive: false },
    } as unknown as ExperienceEvent))
    const { report } = analyzeExperience([{ ...base, events: [...base.events, ...bursts] }], { scenario: 'demo' })
    const rage = report.recommendations.find((item) => item.id === 'rage-clicks')!
    expect(rage.title).toContain('no action')
    expect(rage.evidence).toContain('queued-group-row')
    expect(rage.suggestion).toContain('non-interactive surface')
  })

  it('does not revive an old non-control rage without the interactive flag', () => {
    const base = containerSession()
    const legacy = Array.from({ length: 2 }, (_v, index) => ({
      type: 'friction', ts: 1_002_000 + index, seq: 20 + index, kind: 'rage_click',
      element: { fp: 'dialog', testId: 'commit-message-suggestions', role: 'dialog', tag: 'section', path: 'section', count: 1 },
      route: '/', detail: { clicks: 6, windowMs: 1500 },
    } as unknown as ExperienceEvent))
    const { report } = analyzeExperience([{ ...base, events: [...base.events, ...legacy] }], { scenario: 'demo' })
    expect(report.friction.find((item) => item.kind === 'rage_click')?.count).toBe(2)
    expect(report.recommendations.some((item) => item.id === 'rage-clicks')).toBe(false)
  })

  it('does not blame the application shell for clicks on empty chrome', () => {
    const base = containerSession()
    const shell = Array.from({ length: 2 }, (_v, index) => ({
      type: 'friction', ts: 1_002_000 + index, seq: 20 + index, kind: 'repeated_action',
      element: { fp: 'root', testId: 'git-control-tower', role: 'application', tag: 'div', path: 'div', count: 1, interactive: false },
      route: '/', detail: { count: 4, windowMs: 10000, interactive: false },
    } as unknown as ExperienceEvent))
    const { report } = analyzeExperience([{ ...base, events: [...base.events, ...shell] }], { scenario: 'demo' })
    expect(report.friction.find((item) => item.kind === 'repeated_action')?.count).toBe(2)
    expect(report.recommendations.some((item) => item.id === 'repeated-actions')).toBe(false)
  })

  it('marks a session that mixes stamped and unstamped batches as untracked', () => {
    const base = containerSession()
    const stamped: ExperienceBatch = { ...base, agent: 'agent-one' }
    const { report } = analyzeExperience([base, stamped], { scenario: 'demo' })
    expect(report.agents).toEqual(['agent-one'])
    expect(report.captureAgent).toBe('untracked')
  })

  it('marks two capture agents in one session as mixed', () => {
    const base = containerSession()
    const { report } = analyzeExperience([{ ...base, agent: 'agent-one' }, { ...base, agent: 'agent-two' }], { scenario: 'demo' })
    expect(report.agents).toEqual(['agent-one', 'agent-two'])
    expect(report.captureAgent).toBe('mixed')
  })

  it('does not recommend fixing clicks that landed on a dialog surface', () => {
    const { report } = analyzeExperience([containerSession()], { scenario: 'demo' })
    expect(report.friction.find((item) => item.kind === 'dead_click')?.count).toBe(9)
    expect(report.recommendations.some((item) => item.id === 'dead-clicks')).toBe(false)
  })
})

describe('operator flags on messages', () => {
  function flaggedSession(): ExperienceBatch {
    const element = { fp: 'msg', testId: 'queue-blocker', role: 'status', tag: 'div', path: 'div', count: 1 }
    return {
      v: 1,
      sessionId: 'messageflag12345',
      scenario: 'demo',
      receivedAt: 1_010_000,
      agent: 'agent-flag',
      events: [
        { type: 'session_start', ts: 1_000_000, seq: 0, route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'dark', automation: false } as ExperienceEvent,
        { type: 'route', ts: 1_000_000, seq: 1, route: '/', via: 'load', scrollDepth: 0 } as ExperienceEvent,
        { type: 'friction', ts: 1_001_000, seq: 2, kind: 'message_flag', element, route: '/', detail: { via: 'rage', clicks: 4, textLength: 128 } } as unknown as ExperienceEvent,
        { type: 'friction', ts: 1_001_500, seq: 3, kind: 'message_flag', element, route: '/', detail: { via: 'repeated', count: 4, textLength: 128 } } as unknown as ExperienceEvent,
        { type: 'select', ts: 1_002_000, seq: 4, length: 64, inAlert: false, inMessage: true, element } as unknown as ExperienceEvent,
        { type: 'friction', ts: 1_002_100, seq: 5, kind: 'message_flag', element, route: '/', detail: { via: 'selection', textLength: 128, selectedLength: 64 } } as unknown as ExperienceEvent,
        { type: 'session_end', ts: 1_010_000, seq: 6, activeMs: 10_000, reason: 'unload' } as ExperienceEvent,
      ],
    }
  }

  it('re-reads old rage and repeated clicks on a message as an annotation', () => {
    const element = { fp: 'legacy', testId: 'queue-commit-blocker', role: 'status', tag: 'div', path: 'div', count: 1 }
    const session = {
      v: 1,
      sessionId: 'legacyflags12345',
      scenario: 'demo',
      receivedAt: 1_010_000,
      agent: 'agent-old',
      events: [
        { type: 'session_start', ts: 1_000_000, seq: 0, route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'dark', automation: false } as ExperienceEvent,
        { type: 'route', ts: 1_000_000, seq: 1, route: '/', via: 'load', scrollDepth: 0 } as ExperienceEvent,
        { type: 'friction', ts: 1_001_000, seq: 2, kind: 'rage_click', element, route: '/', detail: { clicks: 5, windowMs: 1500 } } as unknown as ExperienceEvent,
        { type: 'friction', ts: 1_001_500, seq: 3, kind: 'repeated_action', element, route: '/', detail: { count: 4, windowMs: 10000 } } as unknown as ExperienceEvent,
        { type: 'session_end', ts: 1_010_000, seq: 4, activeMs: 10_000, reason: 'unload' } as ExperienceEvent,
      ],
    } as ExperienceBatch
    const { report } = analyzeExperience([session], { scenario: 'demo' })
    const recommendation = report.recommendations.find((item) => item.id === 'message-flags')!
    expect(recommendation).toBeDefined()
    expect(recommendation.title).toContain('queue-commit-blocker')
    expect(report.recommendations.some((item) => item.id === 'rage-clicks')).toBe(false)
    expect(report.recommendations.some((item) => item.id === 'repeated-actions')).toBe(false)
    expect(report.friction.find((item) => item.kind === 'message_flag')?.count).toBe(2)
  })

  it('reports a flagged message as a message problem, not a missing button', () => {
    const { report } = analyzeExperience([flaggedSession()], { scenario: 'demo' })
    const recommendation = report.recommendations.find((item) => item.id === 'message-flags')!
    expect(recommendation.severity).toBe('high')
    expect(recommendation.title).toContain('queue-blocker')
    expect(recommendation.evidence).toContain('3 flag(s)')
    expect(recommendation.suggestion).toContain('not a direct report')
    expect(report.recommendations.some((item) => item.id === 'rage-clicks')).toBe(false)
    expect(report.recommendations.some((item) => item.id === 'repeated-actions')).toBe(false)
    expect(report.recommendations.some((item) => item.id === 'text-selection')).toBe(false)
  })
})

describe('scroll restoration', () => {
  it('reports a restore that lands far from the saved position', () => {
    const session = {
      v: 1,
      sessionId: 'scrollrestore123',
      scenario: 'demo',
      receivedAt: 1_010_000,
      agent: 'agent-scroll',
      events: [
        { type: 'session_start', ts: 1_000_000, seq: 0, route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'dark', automation: false } as ExperienceEvent,
        { type: 'route', ts: 1_000_000, seq: 1, route: '/', via: 'load', scrollDepth: 0 } as ExperienceEvent,
        { type: 'signal', ts: 1_001_000, seq: 2, name: 'scroll_restore', detail: { container: 'changes-scroll-region', scope: 'overview', expected: 808, actual: 4 } } as unknown as ExperienceEvent,
        { type: 'signal', ts: 1_002_000, seq: 3, name: 'scroll_restore', detail: { container: 'changes-scroll-region', scope: 'overview', expected: 1200, actual: 100 } } as unknown as ExperienceEvent,
        { type: 'session_end', ts: 1_010_000, seq: 4, activeMs: 10_000, reason: 'unload' } as ExperienceEvent,
      ],
    } as ExperienceBatch
    const { report } = analyzeExperience([session], { scenario: 'demo' })
    const recommendation = report.recommendations.find((item) => item.id === 'scroll-restore')!
    expect(recommendation.severity).toBe('high')
    expect(recommendation.evidence).toContain('1200px')
    expect(recommendation.evidence).toContain('overview')
  })
})

describe('error-state frustration', () => {
  function errorFightSession(): ExperienceBatch {
    let seq = 0
    const event = (type: string, ts: number, extra: Record<string, unknown>): ExperienceEvent => ({
      type, ts, seq: seq++, ...extra,
    } as ExperienceEvent)
    return {
      v: 1,
      sessionId: 'errorfight123456',
      scenario: 'demo',
      receivedAt: 1_050_000,
      events: [
        event('session_start', 1_000_000, { route: '/', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false }),
        event('route', 1_000_000, { route: '/', via: 'load', scrollDepth: 0 }),
        event('alert', 1_001_000, { state: 'shown', textLength: 41, element: element('alert', 'commit-drafting-progress', 'Status is temporarily unavailable') }),
        event('select', 1_002_000, { length: 41, inAlert: true, element: element('alert', 'commit-drafting-progress', 'Status is temporarily unavailable') }),
        event('friction', 1_003_000, { kind: 'rage_click', element: element('reconnect', 'commit-message-primary', 'Reconnect to job'), route: '/', detail: { clicks: 3, windowMs: 1500 } }),
        event('friction', 1_005_000, { kind: 'pointer_agitation', element: element('panic', 'panic', 'Left panel'), route: '/', detail: { travelPx: 2400, reversals: 14, durationMs: 1800 } }),
        event('error', 1_006_000, { kind: 'error', message: 'error' }),
        event('alert', 1_043_000, { state: 'hidden', textLength: 41, visibleMs: 42_000, element: element('alert', 'commit-drafting-progress', 'Status is temporarily unavailable') }),
        event('session_end', 1_050_000, { activeMs: 50_000, reason: 'unload' }),
      ],
    }
  }

  it('ties frustration to the alert and names the recovery attempt', () => {
    const { report } = analyzeExperience([errorFightSession()], { scenario: 'demo' })

    expect(report.alerts).toHaveLength(1)
    expect(report.alerts[0]).toMatchObject({ route: '/', count: 1, medianVisibleMs: 42_000, friction: 2, selections: 1 })

    const kinds = report.friction.map((item) => item.kind)
    expect(kinds).toContain('pointer_agitation')
    expect(kinds).toContain('text_selection')
    const compound = report.friction.find((item) => item.kind === 'error_frustration')!
    expect(compound.count).toBe(3)

    const ids = report.recommendations.map((item) => item.id)
    expect(ids).toContain('error-frustration')
    expect(ids).toContain('pointer-agitation')
    expect(ids).toContain('message-flags')
    expect(ids).toContain('unhelpful-error')

    const markdown = renderFrictionMarkdown(report)
    expect(markdown).toContain('## Error states')
    expect(markdown).toContain('| / | 1 | 42.0s | 2 | 1 |')
  })
})

describe('declared capabilities', () => {
  function makeClickSession(sessionId: string, base: number, clicks: number): ExperienceBatch {
    let seq = 0
    const event = (type: string, ts: number, extra: Record<string, unknown>): ExperienceEvent => ({
      type, ts, seq: seq++, ...extra,
    } as ExperienceEvent)
    const events: ExperienceEvent[] = [
      event('session_start', base, { route: '/commit', viewport: { width: 1280, height: 800, dpr: 1 }, reducedMotion: false, theme: 'light', automation: false }),
      event('route', base, { route: '/commit', via: 'load', scrollDepth: 0 }),
    ]
    for (let index = 0; index < clicks; index += 1) {
      events.push(event('action', base + 500 + index * 1000, { action: 'click', element: element('other', 'other', 'Other') }))
    }
    events.push(event('session_end', base + 500 + clicks * 1000, { activeMs: 500 + clicks * 1000, reason: 'unload' }))
    return { v: 1, sessionId, scenario: 'demo', receivedAt: base + 500 + clicks * 1000, events }
  }

  it('reports a declared capability that recorded no clicks', () => {
    const { report } = analyzeExperience([makeClickSession('clicker12345678', 1_000_000, 12)], {
      scenario: 'demo',
      capabilities: [{ id: 'stage-queue', label: 'Queue files', testId: 'stage-during-suggestion-queue' }],
    })
    expect(report.capabilities).toHaveLength(1)
    expect(report.capabilities[0]).toMatchObject({ id: 'stage-queue', exercised: 0, state: 'unobserved' })

    const recommendation = report.recommendations.find((item) => item.id === 'capability-unobserved')!
    expect(recommendation.title).toContain('Queue files')
    expect(recommendation.suggestion).toContain('discovery')

    const markdown = renderFrictionMarkdown(report)
    expect(markdown).toContain('## Declared capabilities')
    expect(markdown).toContain('| Queue files | 0 | unobserved |')
  })

  it('does not judge a capability from too little interaction', () => {
    const { report } = analyzeExperience([makeClickSession('clicker87654321', 1_000_000, 3)], {
      scenario: 'demo',
      capabilities: [{ id: 'stage-queue', testId: 'stage-during-suggestion-queue' }],
    })
    expect(report.capabilities[0]!.state).toBe('insufficient-evidence')
    expect(report.recommendations.some((item) => item.id === 'capability-unobserved')).toBe(false)
  })

  it('marks a capability exercised when its control is clicked', () => {
    const batch = makeClickSession('clicker11112222', 1_000_000, 12)
    batch.events.push({
      type: 'action',
      ts: 1_012_000,
      seq: 99,
      action: 'click',
      element: element('queue', 'stage-during-suggestion-queue', 'Queue files'),
    } as ExperienceEvent)
    const { report } = analyzeExperience([batch], {
      scenario: 'demo',
      capabilities: [{ id: 'stage-queue', testId: 'stage-during-suggestion-queue' }],
    })
    expect(report.capabilities[0]).toMatchObject({ exercised: 1, state: 'exercised' })
  })
})

describe('loadDeclaredSpec', () => {
  it('degrades to no journeys for missing or malformed specs', () => {
    expect(loadDeclaredSpec(undefined).journeys).toEqual([])
    expect(loadDeclaredSpec(path.join(tempDir(), 'absent')).journeys).toEqual([])
    const broken = tempDir()
    fs.writeFileSync(path.join(broken, 'index.json'), '{oops')
    expect(loadDeclaredSpec(broken).journeys).toEqual([])
  })
})

describe('routeMatches', () => {
  it('honours parameters and wildcards but not extra segments', () => {
    expect(routeMatches('/repo/:id', '/repo/abc')).toBe(true)
    expect(routeMatches('/repo/:id', '/repo/abc/diff')).toBe(false)
    expect(routeMatches('/settings/*', '/settings/theme')).toBe(true)
    expect(routeMatches('/', '/')).toBe(true)
    expect(routeMatches('/a?tab=1', '/a')).toBe(true)
  })
})
