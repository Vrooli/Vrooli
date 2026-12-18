/**
 * Offline analysis of recorded experience sessions.
 *
 * The analyzer is deliberately dependency-free and deterministic. It answers
 * "where does time go, what do I repeat, where do I stall, and what never gets
 * used", then emits machine-readable findings a person or an agent can turn
 * into a redesign. It does not guess intent; hesitation is an inference from
 * timing and pointer reversals and is labelled as such.
 */

import * as fs from 'node:fs'
import * as path from 'node:path'
import { computeReportDigest } from './contracts.js'
import { safeErrorDetails } from './agent.js'
import { experienceTaskIdPattern, reduceTaskLifecycles } from './taskLifecycle.js'
import {
  EXPERIENCE_DEFAULTS,
  type ExperienceActionEvent,
  type ExperienceAlertEvent,
  type ExperienceAlertMetric,
  type ExperienceBatch,
  type ExperienceCapabilityDeclaration,
  type ExperienceCapabilityMetric,
  type ExperienceControlMetric,
  type ExperienceElementRef,
  type ExperienceFieldMetric,
  type ExperienceFlowMetric,
  type ExperienceFrictionMetric,
  type ExperienceFrictionReport,
  type ExperienceJourneyDiff,
  type ExperienceObservedFlow,
  type ExperienceRecommendation,
  type ExperienceRouteMetric,
  type ExperienceSelectEvent,
  type ExperienceSession,
  type ExperienceSignalEvent,
  type ExperienceTaskMetric,
  type ExperienceTotals,
} from './types.js'

interface FlowToken {
  label: string
  display: string
  ts: number
  route: string
  element?: ExperienceElementRef
}

interface FlowAccumulator {
  steps: string[]
  count: number
  durations: number[]
}

interface DeclaredJourney {
  id: string
  title: string
  pages: string[]
}

interface DeclaredSpec {
  routesByPage: Map<string, string[]>
  journeys: DeclaredJourney[]
}

export interface AnalyzeOptions {
  scenario: string
  /** Directory containing experience/index.json, or a scenario root. */
  specDir?: string
  /**
   * Capabilities expected from the scenario policy.
   * One with no observed clicks is reported as unobserved, so an alternative
   * path that exists but is not discovered becomes visible.
   */
  capabilities?: ExperienceCapabilityDeclaration[]
  /** Exact query values safe to retain in route labels; all others are dropped. */
  routeParams?: Record<string, string[]>
  /** Scenario-declared operation labels accepted in task lifecycle signals. */
  taskOperations?: string[]
  /** Exclude sessions that started before this epoch timestamp. */
  sinceMs?: number
  /** Include automation-driven sessions in the metrics. Default: false. */
  includeAutomation?: boolean
  minFlowCount?: number
  maxFlows?: number
  now?: number
}

/** Strip query values and fragments unless the scenario explicitly declares an exact safe value. */
function sanitizeExperienceRoute(value: string, routeParams: Record<string, string[]> = {}): string {
  try {
    const parsed = new URL(value, 'http://experience.local')
    const params = new URLSearchParams()
    Object.keys(routeParams).sort().forEach((key) => {
      const allowed = new Set(routeParams[key] ?? [])
      parsed.searchParams.getAll(key).forEach((item) => {
        if (allowed.has(item)) params.append(key, item)
      })
    })
    const query = params.toString()
    return `${parsed.pathname}${query ? `?${query}` : ''}`.slice(0, 300)
  } catch {
    return value.split(/[?#]/, 1)[0]!.slice(0, 300) || '/'
  }
}

export interface AnalyzeResult {
  report: ExperienceFrictionReport
  observedFlows: ExperienceObservedFlow[]
}

function round(value: number): number {
  return Math.round(value)
}

function median(values: number[]): number | null {
  if (values.length === 0) return null
  const sorted = [...values].sort((a, b) => a - b)
  const middle = Math.floor(sorted.length / 2)
  if (sorted.length % 2 === 1) return sorted[middle]!
  return (sorted[middle - 1]! + sorted[middle]!) / 2
}

function ratio(numerator: number, denominator: number): number {
  return denominator === 0 ? 0 : numerator / denominator
}

export function summarizeTasks(sessions: ExperienceSession[], declaredOperations: string[] = []): ExperienceTaskMetric[] {
  const operations = new Set(declaredOperations.filter((operation) => /^[a-z][a-z0-9-]{0,39}$/.test(operation)))
  const tasks = reduceTaskLifecycles(sessions, {
    taskIdPattern: experienceTaskIdPattern,
    acceptEvent: (_session, event) => {
      const detail = event.detail ?? {}
      const operation = typeof detail.operation === 'string' ? detail.operation : ''
      return operations.has(operation) && !(operation === 'queue-admission' && detail.step === 'receipt_lookup')
    },
  })

  const grouped = new Map<string, { starts: number; linkedJobs: number; durations: number[]; backendDurations: number[]; uiOverheads: number[]; outcomes: Map<string, number> }>()
  for (const task of tasks.values()) {
    const value = grouped.get(task.operation) ?? { starts: 0, linkedJobs: 0, durations: [], backendDurations: [], uiOverheads: [], outcomes: new Map<string, number>() }
    value.starts += 1
    const jobId = task.finishDetail?.jobId
    if (typeof jobId === 'string' && experienceTaskIdPattern.test(jobId)) value.linkedJobs += 1
    if (task.finishedAt !== undefined && task.status) {
      const duration = Math.max(0, task.finishedAt - task.startedAt)
      value.durations.push(duration)
      const backendDurationMs = task.finishDetail?.backendDurationMs
      if (typeof backendDurationMs === 'number' && Number.isFinite(backendDurationMs) && backendDurationMs >= 0 && backendDurationMs <= duration) {
        value.backendDurations.push(backendDurationMs)
        value.uiOverheads.push(duration - backendDurationMs)
      }
      value.outcomes.set(task.status, (value.outcomes.get(task.status) ?? 0) + 1)
    }
    grouped.set(task.operation, value)
  }
  return Array.from(grouped.entries()).map(([operation, value]) => ({
    operation,
    starts: value.starts,
    linkedJobs: value.linkedJobs,
    finished: value.durations.length,
    medianDurationMs: median(value.durations) === null ? null : round(median(value.durations)!),
    totalDurationMs: value.durations.reduce((sum, duration) => sum + duration, 0),
    backendMeasured: value.backendDurations.length,
    medianBackendDurationMs: median(value.backendDurations) === null ? null : round(median(value.backendDurations)!),
    medianUiOverheadMs: median(value.uiOverheads) === null ? null : round(median(value.uiOverheads)!),
    outcomes: Array.from(value.outcomes.entries()).sort(([a], [b]) => a.localeCompare(b)).map(([status, count]) => ({ status, count })),
  })).sort((a, b) => b.totalDurationMs - a.totalDurationMs || a.operation.localeCompare(b.operation))
}

function hash(input: string): string {
  let h = 0x811c9dc5
  for (let i = 0; i < input.length; i += 1) {
    h ^= input.charCodeAt(i)
    h = Math.imul(h, 0x01000193)
  }
  return (h >>> 0).toString(36)
}

/** Group append-only batches into sessions and de-duplicate retried events. */
export function buildSessions(batches: ExperienceBatch[]): ExperienceSession[] {
  const byId = new Map<string, ExperienceSession>()
  const seen = new Map<string, Set<string>>()

  batches.forEach((batch) => {
    let session = byId.get(batch.sessionId)
    if (!session) {
      session = {
        id: batch.sessionId,
        scenario: batch.scenario,
        ...(batch.build ? { build: batch.build } : {}),
        ...(batch.automation === true ? { automation: true } : batch.automation === false ? { automation: false } : {}),
        startedAt: Number.POSITIVE_INFINITY,
        endedAt: 0,
        events: [],
      }
      byId.set(batch.sessionId, session)
      seen.set(batch.sessionId, new Set())
    } else if (batch.automation === true) {
      session.automation = true
    }
    if (batch.agent) {
      session.agents = Array.from(new Set([...(session.agents ?? []), batch.agent]))
    } else {
      session.agentUntracked = true
    }
    const keys = seen.get(batch.sessionId)!
    batch.events.forEach((event) => {
      const key = `${event.ts}:${event.seq}:${event.type}`
      if (keys.has(key)) return
      keys.add(key)
      session!.events.push(event)
      if (event.type === 'session_start' && typeof (event as { automation?: boolean }).automation === 'boolean') {
        const flag = (event as { automation: boolean }).automation
        if (flag) session!.automation = true
        else if (session!.automation === undefined) session!.automation = false
      }
      if (event.ts < session!.startedAt) session!.startedAt = event.ts
      if (event.ts > session!.endedAt) session!.endedAt = event.ts
    })
  })

  return Array.from(byId.values())
    .filter((session) => Number.isFinite(session.startedAt) && session.events.length > 0)
    .map((session) => ({ ...session, events: [...session.events].sort((a, b) => a.ts - b.ts || a.seq - b.seq) }))
    .sort((a, b) => a.startedAt - b.startedAt)
}

function readJson(file: string): unknown {
  try {
    return JSON.parse(fs.readFileSync(file, 'utf-8'))
  } catch {
    return null
  }
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' ? value as Record<string, unknown> : null
}

function stringArray(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : []
}

/**
 * Read a scenario's experience spec. Accepts the experience directory or its
 * parent. Missing or malformed files degrade to "no declared journeys" rather
 * than failing the report.
 */
export function loadDeclaredSpec(specDir: string | undefined): DeclaredSpec {
  const spec: DeclaredSpec = { routesByPage: new Map(), journeys: [] }
  if (!specDir) return spec

  const candidates = [specDir, path.join(specDir, 'experience')]
  const root = candidates.find((candidate) => fs.existsSync(path.join(candidate, 'index.json')))
  if (!root) return spec

  const index = asRecord(readJson(path.join(root, 'index.json')))
  const pages = Array.isArray(index?.pages) ? index!.pages : []
  pages.forEach((entry) => {
    const ref = asRecord(entry)
    if (!ref || typeof ref.id !== 'string' || typeof ref.path !== 'string') return
    const page = asRecord(readJson(path.join(root, ref.path)))
    const identity = asRecord(page?.page)
    const routes = stringArray(identity?.routes)
    if (routes.length > 0) spec.routesByPage.set(ref.id, routes)
  })

  const journeyFiles = new Set<string>()
  const indexJourneys = Array.isArray(index?.journeys) ? index!.journeys : []
  indexJourneys.forEach((entry) => {
    const ref = asRecord(entry)
    if (ref && typeof ref.path === 'string') journeyFiles.add(ref.path)
  })
  try {
    fs.readdirSync(path.join(root, 'journeys'))
      .filter((name) => name.endsWith('.json'))
      .forEach((name) => journeyFiles.add(path.join('journeys', name)))
  } catch {
    // No journeys directory.
  }

  journeyFiles.forEach((relative) => {
    const document = asRecord(readJson(path.join(root, relative)))
    const journey = asRecord(document?.journey)
    if (!journey || typeof journey.id !== 'string') return
    const steps = Array.isArray(document?.steps) ? document!.steps : []
    const pages = steps
      .map((step) => asRecord(step)?.page)
      .filter((page): page is string => typeof page === 'string')
    if (pages.length === 0) return
    spec.journeys.push({
      id: journey.id,
      title: typeof journey.title === 'string' ? journey.title : journey.id,
      pages,
    })
  })

  return spec
}

/** Match a declared route pattern (`/repo/:id`, `*`) against an observed path. */
export function routeMatches(pattern: string, route: string): boolean {
  const cleanPattern = pattern.split('?')[0] || '/'
  const cleanRoute = route.split('?')[0] || '/'
  if (cleanPattern === cleanRoute || cleanPattern === '*') return true
  const patternParts = cleanPattern.split('/').filter(Boolean)
  const routeParts = cleanRoute.split('/').filter(Boolean)
  if (patternParts.length !== routeParts.length) return false
  for (let i = 0; i < patternParts.length; i += 1) {
    const expected = patternParts[i]!
    const actual = routeParts[i]!
    if (expected === '*') return true
    if (expected.startsWith(':')) continue
    if (expected !== actual) return false
  }
  return true
}

function displayElement(element: ExperienceElementRef | undefined): string {
  if (!element) return 'unknown'
  return element.testId || element.name || element.role || element.fp
}

function sessionsForJourney(
  pages: string[],
  routesByPage: Map<string, string[]>,
  session: ExperienceSession,
): { matched: boolean; start: number; end: number } | null {
  const routeTimes: Array<{ route: string; ts: number }> = []
  session.events.forEach((event) => {
    if (event.type === 'route') routeTimes.push({ route: (event as { route: string }).route, ts: event.ts })
  })
  if (routeTimes.length === 0) return null

  let cursor = 0
  let start = 0
  let end = 0
  for (const page of pages) {
    const patterns = routesByPage.get(page)
    if (!patterns || patterns.length === 0) return null
    let found = false
    for (; cursor < routeTimes.length; cursor += 1) {
      const candidate = routeTimes[cursor]!
      if (patterns.some((pattern) => routeMatches(pattern, candidate.route))) {
        found = true
        if (start === 0) start = candidate.ts
        end = candidate.ts
        cursor += 1
        break
      }
    }
    if (!found) return null
  }
  return { matched: true, start, end }
}

export function analyzeExperience(batches: ExperienceBatch[], options: AnalyzeOptions): AnalyzeResult {
  const allSessions = buildSessions(batches).filter((session) => options.sinceMs === undefined || session.startedAt >= options.sinceMs)
  const fragments = allSessions.filter((session) =>
    !session.events.some((event) => event.type === 'session_start')
    && !session.events.some((event) => event.type === 'action'))
  const completeSessions = allSessions.filter((session) => !fragments.includes(session))
  const automationSessions = completeSessions.filter((session) => session.automation === true)
  const unattributedSessions = completeSessions.filter((session) => session.automation === undefined)
  const sessions = options.includeAutomation
    ? completeSessions.filter((session) => session.automation !== undefined)
    : completeSessions.filter((session) => session.automation === false)
  sessions.forEach((session) => session.events.forEach((event) => {
    if (event.type === 'session_start' || event.type === 'route') event.route = sanitizeExperienceRoute(event.route, options.routeParams)
    if (event.type === 'route' && event.from) event.from = sanitizeExperienceRoute(event.from, options.routeParams)
    if (event.type === 'friction' && event.route) event.route = sanitizeExperienceRoute(event.route, options.routeParams)
  }))
  const spec = loadDeclaredSpec(options.specDir)
  const minFlowCount = options.minFlowCount ?? 3
  const maxFlows = options.maxFlows ?? 12
  const generatedAt = new Date(options.now ?? Date.now()).toISOString()

  const routeStats = new Map<string, { visits: number; dwell: number[]; firstAction: number[]; actions: number; scroll: number[]; returns: number; away: number[] }>()
  const controlStats = new Map<string, { testId?: string; name?: string; role?: string; count: number; hover: number[]; gap: number[] }>()
  const frictionByKind = new Map<string, { count: number; routes: Map<string, number>; elements: Map<string, { testId?: string; name?: string; role?: string; tag?: string; count: number; interactive?: boolean }> }>()
  const selectionStats = new Map<string, { count: number; inAlert: number; inMessage: number; routes: Map<string, number>; elements: Map<string, { testId?: string; name?: string; count: number }> }>()
  const alertStats = new Map<string, { count: number; durations: number[]; friction: number; selections: number }>()
  const fieldStats = new Map<string, { type: string; focuses: number; durations: number[]; edited: number; abandoned: number }>()
  const errorStats = new Map<string, { message: string; count: number; routes: Set<string>; sources: Set<string> }>()
  const scrollRestores: Array<{ expected: number; actual: number; scope: string; container: string }> = []
  const flows = new Map<string, FlowAccumulator>()
  let actionCount = 0
  let eventCount = 0
  let awayTotalMs = 0
  let returnsTotal = 0
  const engagedMs: number[] = []
  const foregroundSessionMs: number[] = []
  const sessionStats = new Map<string, { actions: number; returns: number; activeMs: number }>()

  const sessionsForFlows = sessions.map((session) => {
    const tokens: FlowToken[] = []
    let route = ''
    let routeEnteredAt = session.startedAt
    let routeEngagedMs = 0
    let engagementAnchor: number | null = null
    let routeActions = 0
    let firstActionRecorded = false
    let previousEventAt: number | null = null
    let previousTokenLabel: string | null = null
    let hiddenAt: number | null = null
    let sessionActions = 0
    let sessionReturns = 0
    let sessionAwayMs = 0
    let sessionEngagedMs = 0
    const openAlerts: Array<{ start: number; route: string }> = []

    const accountEngagement = (at: number): void => {
      if (hiddenAt !== null) {
        engagementAnchor = at
        return
      }
      if (engagementAnchor !== null) {
        const gap = Math.max(0, at - engagementAnchor)
        const credited = Math.min(gap, EXPERIENCE_DEFAULTS.maxIdleGapMs)
        sessionEngagedMs += credited
        routeEngagedMs += credited
      }
      engagementAnchor = at
    }

    const closeRoute = (endTs: number, scrollDepth: number | undefined): void => {
      if (!route) return
      const entry = routeStats.get(route) || { visits: 0, dwell: [], firstAction: [], actions: 0, scroll: [], returns: 0, away: [] }
      entry.visits += 1
      if (engagementAnchor !== null) accountEngagement(endTs)
      entry.dwell.push(routeEngagedMs)
      entry.actions += routeActions
      if (scrollDepth !== undefined && Number.isFinite(scrollDepth)) entry.scroll.push(scrollDepth)
      routeStats.set(route, entry)
    }

    session.events.forEach((event) => {
      eventCount += 1
      const currentRoute = route || '/'
      if (event.type === 'key' || event.type === 'scroll') accountEngagement(event.ts)
      if (event.type === 'route') {
        const routeEvent = event as { route: string; scrollDepth?: number }
        const nextRoute = routeEvent.route || '/'
        if (nextRoute !== route) {
          if (route) accountEngagement(event.ts)
          closeRoute(event.ts, routeEvent.scrollDepth)
          route = nextRoute
          routeEnteredAt = event.ts
          routeEngagedMs = 0
          engagementAnchor = event.ts
          routeActions = 0
          firstActionRecorded = false
        }
        const label = `route:${route}`
        if (previousTokenLabel !== label) {
          if (tokens.length > 0 && event.ts - tokens[tokens.length - 1]!.ts > EXPERIENCE_DEFAULTS.maxIdleGapMs) {
            tokens.length = 0
            previousTokenLabel = null
          }
          tokens.push({ label, display: route, ts: event.ts, route })
          previousTokenLabel = label
        }
        return
      }

      if (event.type === 'signal') {
        const signal = event as ExperienceSignalEvent
        if (signal.name === 'scroll_restore') {
          const expected = Number(signal.detail?.expected)
          const actual = Number(signal.detail?.actual)
          if (Number.isFinite(expected) && Number.isFinite(actual) && expected > 80 && actual < expected - 32) {
            scrollRestores.push({
              expected: round(expected),
              actual: round(actual),
              scope: String(signal.detail?.scope ?? ''),
              container: String(signal.detail?.container ?? ''),
            })
          }
        }
        return
      }

      if (event.type === 'action') {
        const action = event as ExperienceActionEvent
        accountEngagement(event.ts)
        actionCount += 1
        sessionActions += 1
        routeActions += 1
        const element = action.element
        if (!firstActionRecorded) {
          const entry = routeStats.get(currentRoute) || { visits: 0, dwell: [], firstAction: [], actions: 0, scroll: [], returns: 0, away: [] }
          entry.firstAction.push(Math.min(Math.max(0, event.ts - routeEnteredAt), EXPERIENCE_DEFAULTS.maxIdleGapMs))
          routeStats.set(currentRoute, entry)
          firstActionRecorded = true
        }

        const control = controlStats.get(element.fp) || {
          ...(element.testId ? { testId: element.testId } : {}),
          ...(element.name ? { name: element.name } : {}),
          ...(element.role ? { role: element.role } : {}),
          count: 0,
          hover: [],
          gap: [],
        }
        control.count += 1
        if (typeof action.hoverMs === 'number' && action.hoverMs >= 0) control.hover.push(action.hoverMs)
        if (previousEventAt !== null) control.gap.push(Math.max(0, event.ts - previousEventAt))
        controlStats.set(element.fp, control)

        const label = `act:${element.fp}`
        if (previousTokenLabel !== label) {
          if (tokens.length > 0 && event.ts - tokens[tokens.length - 1]!.ts > EXPERIENCE_DEFAULTS.maxIdleGapMs) {
            tokens.length = 0
            previousTokenLabel = null
          }
          tokens.push({ label, display: displayElement(element), ts: event.ts, route: currentRoute, element })
          previousTokenLabel = label
        }
        previousEventAt = event.ts
        return
      }

      if (event.type === 'visibility') {
        // A hidden tab records a visibility change; a visible event records a
        // return. Attribute the gap to the current route without inferring why
        // the page was hidden.
        const visibility = event as { state: 'hidden' | 'visible' }
        if (visibility.state === 'hidden') {
          if (engagementAnchor !== null) accountEngagement(event.ts)
          engagementAnchor = null
          hiddenAt = event.ts
        } else if (hiddenAt !== null) {
          const away = Math.max(0, event.ts - hiddenAt)
          hiddenAt = null
          engagementAnchor = event.ts
          awayTotalMs += away
          returnsTotal += 1
          sessionReturns += 1
          sessionAwayMs += away
          const entry = routeStats.get(currentRoute) || { visits: 0, dwell: [], firstAction: [], actions: 0, scroll: [], returns: 0, away: [] }
          entry.returns += 1
          entry.away.push(away)
          routeStats.set(currentRoute, entry)
        }
        return
      }

      if (event.type === 'select') {
        accountEngagement(event.ts)
        const selection = event as ExperienceSelectEvent
        const bucket = selectionStats.get('selection') || { count: 0, inAlert: 0, inMessage: 0, routes: new Map(), elements: new Map() }
        bucket.count += 1
        if (selection.inMessage) bucket.inMessage += 1
        bucket.routes.set(currentRoute, (bucket.routes.get(currentRoute) || 0) + 1)
        if (selection.element) {
          const existing = bucket.elements.get(selection.element.fp) || {
            ...(selection.element.testId ? { testId: selection.element.testId } : {}),
            ...(selection.element.name ? { name: selection.element.name } : {}),
            count: 0,
          }
          existing.count += 1
          bucket.elements.set(selection.element.fp, existing)
        }
        if (selection.inAlert || openAlerts.length > 0) {
          bucket.inAlert += 1
          const routeKey = openAlerts[openAlerts.length - 1]?.route || currentRoute
          const alert = alertStats.get(routeKey) || { count: 0, durations: [], friction: 0, selections: 0 }
          alert.selections += 1
          alertStats.set(routeKey, alert)
        }
        // Captures made before `inMessage` existed only marked a selection
        // inside an alert. That is still an annotation of the message.
        if (selection.inAlert && !selection.inMessage) {
          const flags = frictionByKind.get('message_flag') || { count: 0, routes: new Map(), elements: new Map() }
          flags.count += 1
          flags.routes.set(currentRoute, (flags.routes.get(currentRoute) || 0) + 1)
          if (selection.element) {
            const existing = flags.elements.get(selection.element.fp) || {
              ...(selection.element.testId ? { testId: selection.element.testId } : {}),
              ...(selection.element.name ? { name: selection.element.name } : {}),
              ...(selection.element.role ? { role: selection.element.role } : {}),
              ...(selection.element.tag ? { tag: selection.element.tag } : {}),
              count: 0,
            }
            existing.count += 1
            flags.elements.set(selection.element.fp, existing)
          }
          frictionByKind.set('message_flag', flags)
        }
        selectionStats.set('selection', bucket)
        return
      }

      if (event.type === 'alert') {
        const alert = event as ExperienceAlertEvent
        if (alert.state === 'shown') {
          openAlerts.push({ start: event.ts, route: currentRoute })
        } else {
          const open = openAlerts.shift()
          if (open) {
            const bucket = alertStats.get(open.route) || { count: 0, durations: [], friction: 0, selections: 0 }
            bucket.count += 1
            bucket.durations.push(Math.max(0, event.ts - open.start))
            alertStats.set(open.route, bucket)
          }
        }
        return
      }

      if (event.type === 'friction') {
        const friction = event as { kind: string; element?: ExperienceElementRef; route?: string; detail?: { interactive?: boolean; via?: string } }
        // Sessions recorded before message flags existed classified a deliberate
        // annotation of a warning/error as a rage/repeated click. Re-read those
        // gestures by their target so an old capture still means "fix this
        // message" instead of "make this message clickable".
        const annotationVia =
          friction.kind === 'rage_click' ? 'rage'
            : friction.kind === 'repeated_action' ? 'repeated'
              : null
        const annotated = annotationVia !== null && isMessageSurface(friction.element)
        const kind = annotated ? 'message_flag' : friction.kind
        const detail = annotated ? { ...(friction.detail ?? {}), via: annotationVia } : friction.detail
        const bucket = frictionByKind.get(kind) || { count: 0, routes: new Map(), elements: new Map() }
        bucket.count += 1
        const frictionRoute = friction.route || currentRoute
        bucket.routes.set(frictionRoute, (bucket.routes.get(frictionRoute) || 0) + 1)
        if (friction.element) {
          const existing = bucket.elements.get(friction.element.fp) || {
            ...(friction.element.testId ? { testId: friction.element.testId } : {}),
            ...(friction.element.name ? { name: friction.element.name } : {}),
            ...(friction.element.role ? { role: friction.element.role } : {}),
            ...(friction.element.tag ? { tag: friction.element.tag } : {}),
            count: 0,
          }
          existing.count += 1
          // `false` wins: if any burst hit a surface with no control, the
          // finding should describe that, not talk past it as a control.
          if (typeof detail?.interactive === 'boolean') {
            existing.interactive = existing.interactive === false ? false : detail.interactive
          }
          bucket.elements.set(friction.element.fp, existing)
        }
        frictionByKind.set(kind, bucket)
        // A selection flag is already counted once as a selection, not as an
        // extra frustration inside the alert.
        const selectionFlag = kind === 'message_flag' && detail?.via === 'selection'
        if (openAlerts.length > 0 && !selectionFlag) {
          const routeKey = openAlerts[openAlerts.length - 1]!.route
          const alert = alertStats.get(routeKey) || { count: 0, durations: [], friction: 0, selections: 0 }
          alert.friction += 1
          alertStats.set(routeKey, alert)
        }
        return
      }

    if (event.type === 'field') {
        accountEngagement(event.ts)
        const fieldEvent = event as { phase: 'focus' | 'blur'; field: { type: string; name: string; durationMs?: number; edited?: boolean } }
        const key = `${fieldEvent.field.type}|${fieldEvent.field.name}`
        const bucket = fieldStats.get(key) || { type: fieldEvent.field.type, focuses: 0, durations: [], edited: 0, abandoned: 0 }
        if (fieldEvent.phase === 'focus') {
          bucket.focuses += 1
        } else {
          const duration = typeof fieldEvent.field.durationMs === 'number' ? Math.max(0, fieldEvent.field.durationMs) : 0
          bucket.durations.push(duration)
          if (fieldEvent.field.edited) bucket.edited += 1
          else if (duration >= 2000) bucket.abandoned += 1
        }
        fieldStats.set(key, bucket)
        return
      }

      if (event.type === 'error') {
        const error = event as { message: string; source?: string; line?: number }
        const safe = safeErrorDetails(error.message, error.source)
        const bucket = errorStats.get(safe.message) || { message: safe.message, count: 0, routes: new Set<string>(), sources: new Set<string>() }
        bucket.count += 1
        bucket.routes.add(currentRoute)
        if (safe.source) bucket.sources.add(error.line ? `${safe.source}:${error.line}` : safe.source)
        errorStats.set(safe.message, bucket)
      }
    })

    if (route) closeRoute(session.endedAt, undefined)

    openAlerts.forEach((open) => {
      const bucket = alertStats.get(open.route) || { count: 0, durations: [], friction: 0, selections: 0 }
      bucket.count += 1
      bucket.durations.push(Math.max(0, session.endedAt - open.start))
      alertStats.set(open.route, bucket)
    })

    engagedMs.push(sessionEngagedMs)
    foregroundSessionMs.push(Math.max(0, session.endedAt - session.startedAt - sessionAwayMs))
    sessionStats.set(session.id, {
      actions: sessionActions,
      returns: sessionReturns,
      activeMs: sessionEngagedMs,
    })
    return { session, tokens: tokens.slice(0, 120) }
  })

  // n-gram flow mining (2..4 tokens), contiguous, per session.
  sessionsForFlows.forEach(({ tokens }) => {
    for (let size = 2; size <= 4; size += 1) {
      for (let start = 0; start + size <= tokens.length; start += 1) {
        const window = tokens.slice(start, start + size)
        const labels = window.map((token) => token.label)
        const key = labels.join('>')
        const accumulator = flows.get(key) || {
          steps: window.map((token) => token.display),
          count: 0,
          durations: [],
        }
        accumulator.count += 1
        accumulator.durations.push(Math.max(0, window[window.length - 1]!.ts - window[0]!.ts))
        flows.set(key, accumulator)
      }
    }
  })

  const flowMetrics: ExperienceFlowMetric[] = Array.from(flows.entries())
    .map(([key, value]) => ({
      id: hash(key),
      steps: value.steps,
      count: value.count,
      medianDurationMs: round(median(value.durations) ?? 0),
      totalDurationMs: round((median(value.durations) ?? 0) * value.count),
    }))
    .filter((flow) => flow.count >= minFlowCount)
    .sort((a, b) => b.totalDurationMs - a.totalDurationMs)

  // Drop a shorter n-gram when a longer one covers the same occurrences.
  const dedupedFlows: ExperienceFlowMetric[] = []
  flowMetrics.forEach((candidate) => {
    const contained = dedupedFlows.some((kept) => {
      if (kept.count < candidate.count) return false
      if (kept.steps.length <= candidate.steps.length) return false
      for (let start = 0; start + candidate.steps.length <= kept.steps.length; start += 1) {
        if (kept.steps.slice(start, start + candidate.steps.length).join('>') === candidate.steps.join('>')) return true
      }
      return false
    })
    if (!contained) dedupedFlows.push(candidate)
  })

  const topFlows = dedupedFlows.slice(0, maxFlows)

  // Declared journey coverage.
  const journeyDiffs: ExperienceJourneyDiff[] = spec.journeys.map((journey) => {
    let matched = 0
    const durations: number[] = []
    let friction = 0
    sessions.forEach((session) => {
      const result = sessionsForJourney(journey.pages, spec.routesByPage, session)
      if (!result) return
      matched += 1
      durations.push(Math.max(0, result.end - result.start))
      friction += session.events.filter((event) => {
        if (event.type !== 'friction') return false
        return event.ts >= result.start && event.ts <= result.end
      }).length
    })
    return {
      journeyId: journey.id,
      title: journey.title,
      declaredPages: journey.pages,
      sessionsMatched: matched,
      coverage: ratio(matched, sessions.length),
      medianDurationMs: median(durations) === null ? null : round(median(durations)!),
      friction,
    }
  })
  journeyDiffs.sort((a, b) => b.coverage - a.coverage)

  const declaredRouteOrder = new Set<string>()
  spec.journeys.forEach((journey) => {
    for (let i = 0; i + 1 < journey.pages.length; i += 1) {
      const from = spec.routesByPage.get(journey.pages[i]!) || []
      const to = spec.routesByPage.get(journey.pages[i + 1]!) || []
      from.forEach((a) => to.forEach((b) => declaredRouteOrder.add(`${a}>${b}`)))
    }
  })

  const undeclaredFlows = topFlows.filter((flow) => {
    const routeSteps = flow.steps.filter((step) => step.startsWith('/'))
    if (routeSteps.length < 2) return false
    for (let i = 0; i + 1 < routeSteps.length; i += 1) {
      const pair = `${routeSteps[i]}>${routeSteps[i + 1]}`
      if (declaredRouteOrder.has(pair)) return false
    }
    return true
  }).slice(0, 5)

  const routes: ExperienceRouteMetric[] = Array.from(routeStats.entries())
    .map(([route, value]) => ({
      route,
      visits: value.visits,
      dwellMs: round(value.dwell.reduce((sum, item) => sum + item, 0)),
      medianDwellMs: round(median(value.dwell) ?? 0),
      firstActionMs: median(value.firstAction) === null ? null : round(median(value.firstAction)!),
      actionsPerVisit: Number(ratio(value.actions, value.visits).toFixed(2)),
      scrollDepth: median(value.scroll) === null ? null : Number((median(value.scroll)!).toFixed(2)),
      returns: value.returns,
      awayMs: round(value.away.reduce((sum, item) => sum + item, 0)),
      medianAwayMs: median(value.away) === null ? null : round(median(value.away)!),
    }))
    .sort((a, b) => b.dwellMs - a.dwellMs)

  const controls: ExperienceControlMetric[] = Array.from(controlStats.entries())
    .map(([fp, value]) => {
      const frictionBucket = Array.from(frictionByKind.values())
        .reduce((sum, bucket) => sum + (bucket.elements.get(fp)?.count || 0), 0)
      return {
        fp,
        ...(value.testId ? { testId: value.testId } : {}),
        ...(value.name ? { name: value.name } : {}),
        ...(value.role ? { role: value.role } : {}),
        count: value.count,
        medianHoverMs: median(value.hover) === null ? null : round(median(value.hover)!),
        medianGapMs: median(value.gap) === null ? null : round(median(value.gap)!),
        friction: frictionBucket,
      }
    })
    .sort((a, b) => b.count - a.count)

  const capabilities: ExperienceCapabilityMetric[] = (options.capabilities ?? []).map((capability) => {
    const matches = (control: ExperienceControlMetric): boolean => {
      if (capability.testId) return control.testId === capability.testId
      if (capability.name) return control.name === capability.name
      return false
    }
    const exercised = controls.filter(matches).reduce((sum, control) => sum + control.count, 0)
    return {
      id: capability.id,
      ...(capability.label ? { label: capability.label } : {}),
      ...(capability.testId ? { testId: capability.testId } : {}),
      ...(capability.name ? { name: capability.name } : {}),
      exercised,
      // One smoke load is not evidence that a capability is undiscovered.
      state: exercised > 0 ? 'exercised' : actionCount >= 10 ? 'unobserved' : 'insufficient-evidence',
    }
  })

  const friction: ExperienceFrictionMetric[] = Array.from(frictionByKind.entries())
    .map(([kind, value]) => ({
      kind,
      count: value.count,
      routes: Array.from(value.routes.entries())
        .map(([route, count]) => ({ route, count }))
        .sort((a, b) => b.count - a.count)
        .slice(0, 5),
      elements: Array.from(value.elements.entries())
        .map(([fp, item]) => ({ fp, ...item }))
        .sort((a, b) => b.count - a.count)
        .slice(0, 5),
    }))
    .sort((a, b) => b.count - a.count)

  // Leaving and returning is a signal, not a defect. It is derived from
  // visibility events rather than a recorded click, so it is added after the
  // event buckets.
  const returnRoutes = routes
    .filter((route) => route.returns >= 2 && route.medianAwayMs !== null && route.medianAwayMs >= 15000)
    .sort((a, b) => b.awayMs - a.awayMs)
  if (returnRoutes.length > 0) {
    friction.push({
      kind: 'leave_and_return',
      count: returnRoutes.reduce((sum, route) => sum + route.returns, 0),
      routes: returnRoutes.map((route) => ({ route: route.route, count: route.returns })).slice(0, 5),
      elements: [],
    })
    friction.sort((a, b) => b.count - a.count)
  }

  const selections = selectionStats.get('selection')
  if (selections && selections.count > 0) {
    friction.push({
      kind: 'text_selection',
      count: selections.count,
      routes: Array.from(selections.routes.entries()).map(([route, count]) => ({ route, count })).sort((a, b) => b.count - a.count).slice(0, 5),
      elements: Array.from(selections.elements.entries()).map(([fp, item]) => ({ fp, ...item })).sort((a, b) => b.count - a.count).slice(0, 5),
    })
    friction.sort((a, b) => b.count - a.count)
  }

  const errorFrustration = Array.from(alertStats.values()).reduce((sum, entry) => sum + entry.friction + entry.selections, 0)
  if (errorFrustration > 0) {
    const routes = Array.from(alertStats.entries())
      .filter(([, entry]) => entry.friction + entry.selections > 0)
      .map(([route, entry]) => ({ route, count: entry.friction + entry.selections }))
      .sort((a, b) => b.count - a.count)
    friction.push({ kind: 'error_frustration', count: errorFrustration, routes: routes.slice(0, 5), elements: [] })
    friction.sort((a, b) => b.count - a.count)
  }

  const fields: ExperienceFieldMetric[] = Array.from(fieldStats.entries())
    .map(([key, value]) => {
      const [, name] = key.split('|')
      return {
        name: name || key,
        type: value.type,
        focuses: value.focuses,
        medianDurationMs: round(median(value.durations) ?? 0),
        editRate: Number(ratio(value.edited, value.durations.length).toFixed(2)),
        abandonmentRate: Number(ratio(value.abandoned, value.durations.length).toFixed(2)),
      }
    })
    .sort((a, b) => b.focuses - a.focuses)

  const errors = Array.from(errorStats.values())
    .map((value) => ({ message: value.message, count: value.count, routes: Array.from(value.routes), sources: Array.from(value.sources) }))
    .sort((a, b) => b.count - a.count)

  const alerts: ExperienceAlertMetric[] = Array.from(alertStats.entries())
    .map(([route, value]) => ({
      route,
      count: value.count,
      medianVisibleMs: median(value.durations) === null ? null : round(median(value.durations)!),
      friction: value.friction,
      selections: value.selections,
    }))
    .sort((a, b) => b.count - a.count)

  const totals: ExperienceTotals = {
    sessions: sessions.length,
    events: eventCount,
    actions: actionCount,
    activeMs: engagedMs.reduce((sum, item) => sum + item, 0),
    awayMs: awayTotalMs,
    returns: returnsTotal,
    automationSessions: automationSessions.length,
    medianSessionMs: round(median(foregroundSessionMs) ?? 0),
    medianActiveMs: round(median(engagedMs) ?? 0),
    routes: routeStats.size,
  }
  const tasks = summarizeTasks(sessions, options.taskOperations)

  // A selection inside an alert is a flag on that message. Older captures
  // recorded it as `inAlert` before `inMessage` existed.
  const messageSelections = Math.max(selections?.inMessage ?? 0, selections?.inAlert ?? 0)
  const recommendations = buildRecommendations({ routes, controls, fields, friction, journeyDiffs, undeclaredFlows, errors, totals, flows: topFlows, capabilities, alerts, messageSelections, scrollRestores })
  const builds = Array.from(new Set(sessions.map((session) => session.build).filter((build): build is string => Boolean(build)))).sort()
  const agents = Array.from(new Set(sessions.flatMap((session) => session.agents ?? []))).sort()
  const captureAgent: 'uniform' | 'mixed' | 'untracked' = sessions.some((session) => session.agentUntracked || !session.agents || session.agents.length === 0)
    ? 'untracked'
    : agents.length > 1 ? 'mixed' : 'uniform'
  const notes: string[] = []
  if (sessions.length < 3) {
    notes.push('Fewer than three sessions: treat medians as anecdotal, not as a trend.')
  }
  if (options.sinceMs !== undefined) {
    notes.push(`Only sessions started on or after ${new Date(options.sinceMs).toISOString()} are included; older data remains stored.`)
  }
  if (sessions.length === 0 && options.sinceMs !== undefined) {
    notes.push('No sessions started inside this report window. Open and use the scenario, then generate the report again.')
  }
  if (automationSessions.length > 0) {
    notes.push(
      options.includeAutomation
        ? `${automationSessions.length} session(s) were driven by an automation tool and are included because --include-automation was set.`
        : `${automationSessions.length} automation-driven session(s) were excluded from the metrics. Pass --include-automation to analyse them; a dashboard in the report lists them separately.`,
    )
  }
  if (unattributedSessions.length > 0) {
    notes.push(`${unattributedSessions.length} session(s) with unknown automation attribution were excluded from the metrics.`)
  }
  if (sessions.length > 0) {
    notes.push('Non-automated means browser automation was not detected; it does not confirm that a person was present.')
  }
  if (fragments.length > 0) {
    notes.push(`${fragments.length} partial session(s) without a session_start and without actions were ignored; their first batch was never delivered.`)
  }
  if (sessions.length > 0 && actionCount === 0) {
    notes.push('No actions were recorded in any session. Either the pages were opened but not used, or the UI you actually used was not served by this scenario\'s instrumented server (a pre-existing tab, a different origin, or a dev server). Reload the UI and check that a session shows actions.')
  }
  notes.push('Hesitation is inferred from timing, hover, and pointer reversals. It locates friction; it does not explain it.')
  notes.push(`Time is estimated from visible interaction intervals; gaps over ${EXPERIENCE_DEFAULTS.maxIdleGapMs / 60000} minutes are capped, so an unattended tab is not counted as continuous work.`)
  notes.push('Leaving and returning is inferred from tab visibility. A hidden tab locates a visibility change; it does not explain why the page was hidden.')
  notes.push('Text length, not text, is recorded for highlights and alerts. Pointer agitation and selection are heuristics that locate frustration; they do not prove its cause.')
  notes.push('Repeated clicks or text selection overlapping a warning/error message are recorded as signals. They do not establish intent or prove that the message caused the activity.')
  notes.push('Rank by total time cost (frequency x duration). With one non-automated session, statistical significance is not the point.')
  if (spec.journeys.length === 0) {
    notes.push('No declared journeys were found. Pass --spec <scenario>/experience to compare declared and observed flows.')
  }

  const attributionOf = (session: ExperienceSession): 'non-automated' | 'automation' | 'unknown' =>
    session.automation === true ? 'automation' : session.automation === false ? 'non-automated' : 'unknown'

  const analyzedRefs = sessions.map((session) => ({
    id: session.id,
    build: session.build ?? null,
    agent: session.agents?.length === 1 ? session.agents[0]! : null,
    startedAt: new Date(session.startedAt).toISOString(),
    endedAt: new Date(session.endedAt).toISOString(),
    actions: sessionStats.get(session.id)?.actions ?? 0,
    returns: sessionStats.get(session.id)?.returns ?? 0,
    activeMs: sessionStats.get(session.id)?.activeMs ?? 0,
    attribution: attributionOf(session),
  }))
  const excludedRefs = completeSessions.filter((session) => !sessions.includes(session)).map((session) => ({
    id: session.id,
    build: session.build ?? null,
    agent: session.agents?.length === 1 ? session.agents[0]! : null,
    startedAt: new Date(session.startedAt).toISOString(),
    endedAt: new Date(session.endedAt).toISOString(),
    actions: session.events.filter((event) => event.type === 'action').length,
    attribution: attributionOf(session),
  }))

  const report: ExperienceFrictionReport = {
    schemaVersion: 'experience-friction-report/v1',
    scenario: options.scenario,
    generatedAt,
    window: {
      from: sessions.length > 0 ? new Date(sessions[0]!.startedAt).toISOString() : null,
      to: sessions.length > 0 ? new Date(sessions[sessions.length - 1]!.endedAt).toISOString() : null,
      sessions: sessions.length,
    },
    builds,
    agents,
    captureAgent,
    automationIncluded: options.includeAutomation === true,
    sessionRefs: [...analyzedRefs, ...excludedRefs].sort((a, b) => a.startedAt.localeCompare(b.startedAt)),
    totals,
    routes,
    controls,
    flows: topFlows,
    ...(tasks.length > 0 ? { tasks } : {}),
    friction,
    fields,
    journeys: journeyDiffs,
    alerts,
    undeclaredFlows,
    capabilities,
    errors,
    recommendations,
    notes,
  }
  const reportWithDigest: ExperienceFrictionReport = { ...report, reportDigest: computeReportDigest(report) }

  const observedFlows: ExperienceObservedFlow[] = topFlows.map((flow) => ({
    kind: 'experience-observed-flow',
    schemaVersion: 'experience-observed-flow/v1',
    scenario: options.scenario,
    generatedAt,
    flow: {
      id: flow.id,
      steps: flow.steps.map((step) => (step.startsWith('/') ? { route: step } : { route: '', element: step })),
      count: flow.count,
      medianDurationMs: flow.medianDurationMs,
    },
  }))

  return { report: reportWithDigest, observedFlows }
}

const CONTROL_ROLES = new Set(['button', 'link', 'checkbox', 'switch', 'tab', 'menuitem', 'option', 'radio', 'textbox', 'searchbox', 'combobox', 'slider'])
const CONTROL_TAGS = new Set(['button', 'a', 'input', 'select', 'textarea', 'summary'])

/** Whether a recorded element presents itself as interactive. */
function isControlElement(element: { role?: string; tag?: string; name?: string }): boolean {
  return CONTROL_ROLES.has(element.role ?? '') || CONTROL_TAGS.has(element.tag ?? '') || Boolean(element.name)
}

/**
 * A warning/error surface that may overlap activity signals. Mirrors the capture
 * agent's message surfaces so gestures recorded before `message_flag` existed
 * still read as annotations of the message.
 */
/** The application shell is not an affordance. Clicks on empty chrome must not
 * become a "this surface looks actionable" finding. */
function isPageSurface(element: { role?: string; tag?: string; testId?: string }): boolean {
  return element.role === 'application' || element.tag === 'body' || element.tag === 'html' || element.testId === 'git-control-tower'
}

function isMessageSurface(element?: { role?: string; testId?: string }): boolean {
  if (!element) return false
  if (element.role === 'alert' || element.role === 'status') return true
  return /(?:^|[-_.])(?:alert|error|warning|warn|toast|notice|status|blocker|stale|failed)(?:[-_.]|$)/i.test(element.testId ?? '')
}

function buildRecommendations(input: {
  routes: ExperienceRouteMetric[]
  controls: ExperienceControlMetric[]
  fields: ExperienceFieldMetric[]
  friction: ExperienceFrictionMetric[]
  journeyDiffs: ExperienceJourneyDiff[]
  undeclaredFlows: ExperienceFlowMetric[]
  capabilities: ExperienceCapabilityMetric[]
  errors: Array<{ message: string; count: number; routes: string[] }>
  totals: ExperienceTotals
  flows: ExperienceFlowMetric[]
  alerts: ExperienceAlertMetric[]
  messageSelections?: number
  scrollRestores?: Array<{ expected: number; actual: number; scope: string; container: string }>
}): ExperienceRecommendation[] {
  const recommendations: ExperienceRecommendation[] = []
  const friction = (kind: string): ExperienceFrictionMetric | undefined => input.friction.find((item) => item.kind === kind)

  const deadClicks = friction('dead_click')
  // Older capture agents climbed from whitespace to the nearest container and
  // reported a full-viewport dialog or section as a dead "control". Only an
  // element that presents itself as interactive can be inert.
  const deadControls = deadClicks?.elements.filter(isControlElement) ?? []
  const deadCount = deadControls.reduce((sum, element) => sum + element.count, 0)
  if (deadClicks && deadCount >= 2) {
    const first = deadControls[0]
    const label = first ? (first.testId || first.name || (first.role ? `${first.role} control` : first.fp)) : 'several controls'
    const firstCount = first?.count ?? 0
    recommendations.push({
      id: 'dead-clicks',
      severity: 'high',
      title: `Dead clicks on ${label}`,
      evidence: first
        ? `${firstCount} click(s) on ${label} produced no route, DOM, or network change${deadCount > firstCount ? `; ${deadCount} across ${deadControls.length} control(s) in total` : ''}.`
        : `${deadCount} clicks produced no route, DOM, or network change.`,
      suggestion: 'Check the affordance: either the control looks clickable but is inert, or the response is slow enough to read as a miss. Prefer an immediate inline state over a silent wait.',
    })
  }

  // Repetition counts anywhere. Clicking a surface that is not a control is
  // not a broken control, but it is still a missing affordance, so the finding
  // names the surface and asks for one of the two honest fixes.
  // Prefer the clearest evidence: a control, or a surface the current agent
  // explicitly marked non-interactive. Old events without that flag are left
  // as raw signals so a stale resolver cannot resurrect a false finding.
  const rage = friction('rage_click')
  const rageTop = rage?.elements.find((element) => !isPageSurface(element) && (isControlElement(element) || element.interactive === false))
  if (rage && rageTop) {
    const top = rageTop
    const control = isControlElement(top)
    const label = control
      ? (top.testId || top.name || (top.role ? `${top.role} control` : top.fp))
      : `the ${top.tag ?? 'page'} surface${top.testId ? ` "${top.testId}"` : ''}`
    recommendations.push({
      id: 'rage-clicks',
      severity: 'medium',
      title: control ? `Repeated clicking on ${label}` : `Repeated clicking on ${label}, which has no action`,
      evidence: `${rage.elements.reduce((sum, element) => sum + element.count, 0)} burst(s) of three or more clicks within 1.5s on ${label}.`,
      suggestion: control
        ? 'Make the pending state visible and disable repeat submission, or remove the wait entirely.'
        : 'Repeated clicks on a non-interactive surface can mean it reads as actionable. Confirm the intended task before adding an action or removing the affordance.',
    })
  }

  const repeated = friction('repeated_action')
  const repeatedTop = repeated?.elements.find((element) => !isPageSurface(element) && (isControlElement(element) || element.interactive === false))
  if (repeated && repeatedTop) {
    const top = repeatedTop
    const control = isControlElement(top)
    const label = control
      ? (top.testId || top.name || (top.role ? `${top.role} control` : top.fp))
      : `the ${top.tag ?? 'page'} surface${top.testId ? ` "${top.testId}"` : ''}`
    recommendations.push({
      id: 'repeated-actions',
      severity: 'medium',
      title: control ? 'The same control is used four or more times in ten seconds' : `The same non-interactive surface is clicked repeatedly`,
      evidence: `${repeated.elements.reduce((sum, element) => sum + element.count, 0)} repetition burst(s), most on ${label}.`,
      suggestion: control
        ? 'Offer a batch action, a persistent default, or a keyboard shortcut for this loop.'
        : 'Repeated clicks were recorded on a surface with no action. Confirm the intended task, then make the surface respond or stop it from reading as a control.',
    })
  }

  const leaveReturn = friction('leave_and_return')
  if (leaveReturn) {
    const topRoute = leaveReturn.routes[0]?.route
    const metric = input.routes.find((route) => route.route === topRoute)
    const awaySeconds = metric?.medianAwayMs ? Math.round(metric.medianAwayMs / 1000) : null
    recommendations.push({
      id: 'leave-and-return',
      severity: 'high',
      title: `Hide-and-return activity on ${topRoute ?? 'a route'}`,
      evidence: `${leaveReturn.count} hide/return cycle(s)${awaySeconds ? `, median ${awaySeconds}s away` : ''}${metric?.awayMs ? `, ${Math.round(metric.awayMs / 1000)}s away in total` : ''}.`,
      suggestion: 'This locates a wait or visibility change, not its cause. Inspect the task attempt and operation timing before changing progress feedback or offering unrelated work.',
    })
  }

  const slow = input.routes.find((route) => route.medianDwellMs >= 15000 && route.actionsPerVisit < 1 && route.visits >= 2)
  if (slow) {
    recommendations.push({
      id: 'dwell-without-action',
      severity: 'medium',
      title: `Long dwell with few actions at ${slow.route}`,
      evidence: `Median dwell ${Math.round(slow.medianDwellMs / 1000)}s across ${slow.visits} visits with ${slow.actionsPerVisit} actions per visit.`,
      suggestion: 'Long dwell with few recorded actions can reflect reading, waiting, or a blocked task. Inspect a task attempt before changing the next step or surrounding information.',
    })
  }

  const unusedCapabilities = input.capabilities.filter((capability) => capability.state === 'unobserved')
  if (unusedCapabilities.length > 0) {
    recommendations.push({
      id: 'capability-unobserved',
      severity: 'medium',
      title: `Declared but unused: ${unusedCapabilities.map((capability) => capability.label || capability.id).join(', ')}`,
      evidence: `${unusedCapabilities.length} declared capability(ies) recorded no clicks across ${input.totals.actions} actions.`,
      suggestion: 'An available path that is never used is a discovery question, not proof the path is wrong. Check whether it is offered when useful, whether its label says what it does, and whether it adds effort or risk.',
    })
  }

  const errorFrustration = friction('error_frustration')
  if (errorFrustration) {
    const alertCount = input.alerts.reduce((sum, alert) => sum + alert.count, 0)
    const visible = input.alerts.map((alert) => alert.medianVisibleMs).filter((value): value is number => value !== null)
    const medianVisible = median(visible)
    recommendations.push({
      id: 'error-frustration',
      severity: 'medium',
      title: 'Frustration signals overlapped an alert',
      evidence: `${errorFrustration.count} frustration signal(s) while an alert was visible across ${alertCount} alert(s)${medianVisible === null ? '' : `, median ${Math.round(medianVisible / 1000)}s on screen`}.`,
      suggestion: 'This overlap locates a review area, not a cause. Inspect the captured attempt and task outcome when available; confirm whether the alert was actionable and whether its recovery action completed before changing the status path or message.',
    })
  }

  const agitation = friction('pointer_agitation')
  if (agitation) {
    recommendations.push({
      id: 'pointer-agitation',
      severity: 'medium',
      title: 'The pointer circled or shook without clicking',
      evidence: `${agitation.count} slow agitation burst(s) with 1500px+ of travel and repeated direction changes, with no click.`,
      suggestion: 'This pattern can reflect search or uncertain feedback, but the pointer trace alone cannot distinguish those causes. Compare repeated attempts and inspect whether the next step is visibly enabled before changing the affordance.',
    })
  }

  const flaggedMessages = friction('message_flag')
  if (flaggedMessages && flaggedMessages.count >= 1) {
    // List each message associated with the signal; co-occurrence does not
    // establish intent or causality.
    const labels = flaggedMessages.elements
      .slice(0, 5)
      .map((item) => item.testId || (item.role ? `${item.role} message` : item.tag ?? 'message'))
    const label = labels.length > 0 ? labels.join(', ') : 'a warning or error message'
    recommendations.push({
      id: 'message-flags',
      severity: 'high',
      title: labels.length > 1 ? `Activity overlapped ${labels.length} messages` : `Activity overlapped ${labels[0] ?? 'a message'}`,
      evidence: `${flaggedMessages.count} flag(s) on ${label}, by repeated clicks or by highlighting the text. The message text is never stored; only its length and the element identity.`,
      suggestion: 'Treat this as a review lead, not a direct report. Inspect why the message appeared, whether it names the cause and next action, and whether the state is recoverable before changing the message or state.',
    })
  }

  const failedRestores = input.scrollRestores ?? []
  if (failedRestores.length > 0) {
    const worst = failedRestores.reduce((a, b) => (b.expected - b.actual > a.expected - a.actual ? b : a))
    const where = worst.scope || worst.container || 'a list'
    recommendations.push({
      id: 'scroll-restore',
      severity: failedRestores.length >= 2 || worst.expected >= 400 ? 'high' : 'medium',
      title: 'Returning to a list loses your scroll position',
      evidence: `${failedRestores.length} restore(s) landed short; worst was ${where}: ${worst.actual}px instead of ${worst.expected}px.`,
      suggestion: 'Keep one scroll position per list scope and restore it after the list has measured, not on the first frame. Cover back from a drilled group and back from a mobile file view; both reset the virtualized list today.',
    })
  }

  const selection = friction('text_selection')
  const messageSelections = input.messageSelections ?? 0
  if (selection && selection.count - messageSelections >= 1) {
    const count = selection.count - messageSelections
    const examples = selection.elements.filter((item) => !isMessageSurface(item)).map((item) => item.testId || item.name || item.fp)
    recommendations.push({
      id: 'text-selection',
      severity: 'medium',
      title: 'Text selection outside a warning or error message',
      evidence: `${count} selection(s) outside warning/error messages${examples.length > 0 ? `, including ${examples.slice(0, 3).join(', ')}` : ''}.`,
      suggestion: 'Text selection alone does not establish why the text was selected. Check the task context before adding copy or reporting affordances.',
    })
  }

  const unhelpful = input.errors.find((error) => /^(error|failed|failure|undefined|null|unknown)$/i.test(error.message.trim()))
  if (unhelpful) {
    recommendations.push({
      id: 'unhelpful-error',
      severity: 'medium',
      title: `An error was reported as "${unhelpful.message}"`,
      evidence: `${unhelpful.count} occurrence(s) of an error whose message carries no cause or next step.`,
      suggestion: 'Replace the generic message with the failed operation, a stable error code, and the recovery action. A message of "error" gives no useful next step.',
    })
  }

  const abandonedField = input.fields.find((field) => field.focuses >= 4 && field.abandonmentRate >= 0.25)
  if (abandonedField) {
    recommendations.push({
      id: 'field-abandonment',
      severity: 'medium',
      title: `Field "${abandonedField.name}" is focused but not filled`,
      evidence: `${Math.round(abandonedField.abandonmentRate * 100)}% of ${abandonedField.focuses} focuses ended without input.`,
      suggestion: 'Check validation timing, required-field clarity, and whether the expected format is obvious before typing.',
    })
  }

  if (input.undeclaredFlows.length > 0) {
    const flow = input.undeclaredFlows[0]!
    recommendations.push({
      id: 'undeclared-flow',
      severity: 'high',
      title: 'A frequent flow is not declared anywhere',
      evidence: `${flow.count} occurrences of ${flow.steps.join(' -> ')} (median ${Math.round(flow.medianDurationMs / 1000)}s).`,
      suggestion: 'First identify the task behind these sessions. If this is a required task path, make it explicit or shorter; if it is a detour, investigate where the expected path diverges.',
    })
  }

  const unobserved = input.journeyDiffs.find((journey) => journey.sessionsMatched === 0 && input.totals.sessions >= 3)
  if (unobserved) {
    recommendations.push({
      id: 'declared-unobserved',
      severity: 'medium',
      title: `Declared journey "${unobserved.title}" was never observed`,
      evidence: `0 of ${input.totals.sessions} sessions followed ${unobserved.declaredPages.join(' -> ')}.`,
      suggestion: 'No matches do not establish that the journey is undiscoverable or obsolete. Check session eligibility and route definitions, then look for an alternate path or confirm the task is no longer used.',
    })
  }

  const repeatedFlow = input.flows[0]
  if (repeatedFlow && repeatedFlow.count >= 4) {
    recommendations.push({
      id: 'repeated-flow',
      severity: 'medium',
      title: 'A route sequence repeats across sessions',
      evidence: `${repeatedFlow.count} occurrences of ${repeatedFlow.steps.join(' -> ')}.`,
      suggestion: 'Confirm that this sequence represents a repeated task rather than incidental navigation. If the task is verified, consider a command-palette action, bulk control, or remembered default.',
    })
  }

  if (input.errors.length > 0) {
    const error = input.errors[0]!
    recommendations.push({
      id: 'runtime-errors',
      severity: 'medium',
      title: 'Runtime errors occurred during the recorded window',
      evidence: `${error.count}x "${error.message.slice(0, 120)}" on ${error.routes.join(', ')}.`,
      suggestion: 'Fix the error before tuning the interaction; an error path dominates any layout change.',
    })
  }

  const severityRank = { high: 0, medium: 1, low: 2 } as const
  return recommendations.sort((a, b) => severityRank[a.severity] - severityRank[b.severity]).slice(0, 12)
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${round(ms)}ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`
  return `${(ms / 60000).toFixed(1)}m`
}

/** Render the report as a reviewable Markdown document. */
export function renderFrictionMarkdown(report: ExperienceFrictionReport): string {
  const lines: string[] = []
  lines.push(`# Experience friction: ${report.scenario}`)
  lines.push('')
  lines.push(`Generated ${report.generatedAt}. Window ${report.window.from ?? '-'} to ${report.window.to ?? '-'}.`)
  lines.push('')
  lines.push(`Build: ${report.builds.length === 0 ? 'unknown' : report.builds.join(', ')}. Report digest: ${report.reportDigest ?? '-'}.`)
  const capture = report.captureAgent ?? 'uniform'
  const captureAgents = report.agents ?? []
  const agentLabel = capture === 'uniform' ? (captureAgents[0] ?? 'unknown')
    : capture === 'mixed' ? `mixed (${captureAgents.join(', ')})`
    : 'untracked (recorded before capture-agent identity was stamped)'
  lines.push(`Capture agent: ${agentLabel}.`)
  if (capture !== 'uniform') {
    lines.push('')
    lines.push(capture === 'mixed'
      ? '**Capture changed during this window.** Findings may mix behaviour from two different capture agents; re-record the affected flows before treating an attribution as current.'
      : '**Capture agent is untracked.** This evidence predates capture-agent identity, so element attribution may reflect an older resolver. Re-record before trusting a target-specific finding.')
  }
  lines.push('')
  lines.push(`**${report.totals.sessions} sessions**, ${report.totals.actions} actions, ${formatDuration(report.totals.activeMs)} active${report.totals.awayMs > 0 ? `, ${formatDuration(report.totals.awayMs)} away across ${report.totals.returns} return(s)` : ''}, ${report.totals.routes} routes.`)
  lines.push('')

  if (report.tasks && report.tasks.length > 0) {
    lines.push('## Task time')
    lines.push('')
    lines.push('| Operation | Started | Job linked | Finished | Backend measured | UI wall median | Backend median | Outside backend median | Outcomes |')
    lines.push('| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |')
    report.tasks.forEach((task) => {
      const outcomes = task.outcomes.map((outcome) => `${outcome.status}: ${outcome.count}`).join(', ') || 'in progress / unobserved'
      lines.push(`| ${task.operation} | ${task.starts} | ${task.linkedJobs} | ${task.finished} | ${task.backendMeasured}/${task.finished} | ${task.medianDurationMs === null ? '-' : formatDuration(task.medianDurationMs)} | ${task.medianBackendDurationMs === null ? '-' : formatDuration(task.medianBackendDurationMs)} | ${task.medianUiOverheadMs === null ? '-' : formatDuration(task.medianUiOverheadMs)} | ${outcomes} |`)
    })
    lines.push('')
    lines.push('UI wall time runs from the task start to the UI observing a terminal result. Backend and outside-backend medians use only the measured subset of finished tasks. Outside-backend time is calculated per task and can include admission, polling, clock effects, and other client/server work.')
    lines.push('')
  }

  if (report.sessionRefs && report.sessionRefs.length > 0) {
    lines.push('## Sessions')
    lines.push('')
    lines.push('| Session | Started (UTC) | Attribution | Active | Actions | Returns |')
    lines.push('| --- | --- | --- | --- | --- | --- |')
    report.sessionRefs.forEach((session) => {
      lines.push(`| ${session.id.slice(0, 8)} | ${session.startedAt.slice(0, 16).replace('T', ' ')} | ${session.attribution ?? 'unknown'} | ${session.activeMs === undefined ? '-' : formatDuration(session.activeMs)} | ${session.actions ?? '-'} | ${session.returns === undefined ? '-' : session.returns} |`)
    })
    lines.push('')
  }

  lines.push('## What to fix first')
  lines.push('')
  if ((report.captureAgent ?? 'uniform') !== 'uniform') {
    lines.push('> Evidence in this section was not produced by a single, tracked capture agent. Treat target-specific findings (dead clicks, agitation, repeated controls) as leads to re-record, not as confirmed defects.')
    lines.push('')
  }
  if (report.recommendations.length === 0) {
    lines.push('No recommendation cleared its threshold. Record more sessions or lower the thresholds.')
  } else {
    report.recommendations.forEach((recommendation, index) => {
      lines.push(`${index + 1}. **${recommendation.title}** (${recommendation.severity})`)
      lines.push(`   - Evidence: ${recommendation.evidence}`)
      lines.push(`   - Suggestion: ${recommendation.suggestion}`)
    })
  }
  lines.push('')

  if (report.flows.length > 0) {
    lines.push('## Most expensive repeated flows')
    lines.push('')
    lines.push('| Count | Median | Flow |')
    lines.push('| --- | --- | --- |')
    report.flows.forEach((flow) => {
      lines.push(`| ${flow.count} | ${formatDuration(flow.medianDurationMs)} | ${flow.steps.join(' -> ')} |`)
    })
    lines.push('')
  }

  if (report.routes.length > 0) {
    lines.push('## Where time goes')
    lines.push('')
    lines.push('| Route | Visits | Median dwell | First action | Actions/visit |')
    lines.push('| --- | --- | --- | --- | --- |')
    report.routes.slice(0, 10).forEach((route) => {
      lines.push(`| ${route.route} | ${route.visits} | ${formatDuration(route.medianDwellMs)} | ${route.firstActionMs === null ? '-' : formatDuration(route.firstActionMs)} | ${route.actionsPerVisit} |`)
    })
    lines.push('')
  }

  if (report.capabilities.length > 0) {
    lines.push('## Declared capabilities')
    lines.push('')
    lines.push('| Capability | Observed uses | State |')
    lines.push('| --- | --- | --- |')
    report.capabilities.forEach((capability) => {
      lines.push(`| ${capability.label || capability.id} | ${capability.exercised} | ${capability.state} |`)
    })
    lines.push('')
    lines.push('An unobserved capability is a discovery question, not a defect and not proof the capability is wrong.')
    lines.push('')
  }

  if (report.routes.some((route) => route.returns > 0)) {
    lines.push('## Leaving and returning')
    lines.push('')
    lines.push('| Route | Returns | Median away | Total away |')
    lines.push('| --- | --- | --- | --- |')
    report.routes
      .filter((route) => route.returns > 0)
      .slice(0, 10)
      .forEach((route) => {
        lines.push(`| ${route.route} | ${route.returns} | ${route.medianAwayMs === null ? '-' : formatDuration(route.medianAwayMs)} | ${formatDuration(route.awayMs)} |`)
      })
    lines.push('')
    lines.push('A hidden tab records a visibility change. It locates a wait or context switch; it does not say what caused it.')
    lines.push('')
  }

  if (report.alerts.length > 0) {
    lines.push('## Error states')
    lines.push('')
    lines.push('| Route | Alerts | Median visible | Friction during | Selections during |')
    lines.push('| --- | --- | --- | --- | --- |')
    report.alerts.forEach((alert) => {
      lines.push(`| ${alert.route} | ${alert.count} | ${alert.medianVisibleMs === null ? '-' : formatDuration(alert.medianVisibleMs)} | ${alert.friction} | ${alert.selections} |`)
    })
    lines.push('')
    lines.push('Friction during an alert means recorded activity overlapped the alert. It does not establish intent or cause.')
    lines.push('')
  }

  if (report.controls.length > 0) {
    lines.push('## Most used controls')
    lines.push('')
    lines.push('| Uses | Control | Median hover | Median gap after | Friction |')
    lines.push('| --- | --- | --- | --- | --- |')
    report.controls.slice(0, 12).forEach((control) => {
      const label = control.testId || control.name || control.role || control.fp
      lines.push(`| ${control.count} | ${label} | ${control.medianHoverMs === null ? '-' : formatDuration(control.medianHoverMs)} | ${control.medianGapMs === null ? '-' : formatDuration(control.medianGapMs)} | ${control.friction} |`)
    })
    lines.push('')
  }

  const grouped = (prefix: string) => report.controls
    .filter((control) => (control.testId ?? '').startsWith(prefix))
    .reduce((sum, control) => sum + control.count, 0)
  const groupedRows = [
    ['Open a group', grouped('file-group-open-')],
    ['Stage a whole group', grouped('file-group-stage-')],
    ['Expand or collapse a group', grouped('file-group-toggle-')],
    ['Open a folder', grouped('change-folder-open')],
    ['Back out of a group', grouped('change-group-drill-back')],
  ].filter(([, count]) => Number(count) > 0)
  if (groupedRows.length > 0) {
    lines.push('## Grouped changes')
    lines.push('')
    lines.push('| Affordance | Uses |')
    lines.push('| --- | --- |')
    groupedRows.forEach(([label, count]) => {
      lines.push(`| ${String(label)} | ${String(count)} |`)
    })
    lines.push('')
  }

  if (report.friction.length > 0) {
    lines.push('## Friction signals')
    lines.push('')
    report.friction.forEach((item) => {
      const routes = item.routes.map((entry) => `${entry.route} (${entry.count})`).join(', ')
      const elements = item.elements.map((entry) => `${entry.testId || entry.name || (entry.role ? `${entry.role} surface` : entry.fp)} (${entry.count})`).join(', ')
      lines.push(`- **${item.kind}**: ${item.count}${routes ? ` on ${routes}` : ''}${elements ? `; ${elements}` : ''}`)
    })
    lines.push('')
  }

  if (report.fields.length > 0) {
    lines.push('## Fields')
    lines.push('')
    lines.push('| Field | Type | Focuses | Median focus | Edit rate | Abandonment |')
    lines.push('| --- | --- | --- | --- | --- | --- |')
    report.fields.slice(0, 10).forEach((field) => {
      lines.push(`| ${field.name} | ${field.type} | ${field.focuses} | ${formatDuration(field.medianDurationMs)} | ${Math.round(field.editRate * 100)}% | ${Math.round(field.abandonmentRate * 100)}% |`)
    })
    lines.push('')
  }

  if (report.journeys.length > 0) {
    lines.push('## Declared journeys')
    lines.push('')
    lines.push('| Journey | Coverage | Median duration | Friction |')
    lines.push('| --- | --- | --- | --- |')
    report.journeys.forEach((journey) => {
      lines.push(`| ${journey.title} | ${journey.sessionsMatched}/${report.totals.sessions} (${Math.round(journey.coverage * 100)}%) | ${journey.medianDurationMs === null ? '-' : formatDuration(journey.medianDurationMs)} | ${journey.friction} |`)
    })
    lines.push('')
  }

  if (report.errors.length > 0) {
    lines.push('## Runtime errors')
    lines.push('')
    report.errors.forEach((error) => {
      const source = error.sources && error.sources.length > 0 ? ` at ${error.sources.slice(0, 3).join(', ')}` : ''
      lines.push(`- ${error.count}x ${error.message}${error.routes.length > 0 ? ` (${error.routes.join(', ')})` : ''}${source}`)
    })
    lines.push('')
  }

  if (report.notes.length > 0) {
    lines.push('## How to read this')
    lines.push('')
    report.notes.forEach((note) => lines.push(`- ${note}`))
    lines.push('')
  }

  return `${lines.join('\n')}\n`
}
