#!/usr/bin/env node
/**
 * `vrooli-experience` — inspect, prune, and analyze local experience sessions.
 *
 * The CLI reads the same append-only JSONL files the scenario server writes.
 * It has no dependency on a running scenario or on the repository layout.
 */

import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import { createHash } from 'node:crypto'
import { fileURLToPath } from 'node:url'
import { analyzeExperience, buildSessions, loadDeclaredSpec, renderFrictionMarkdown, summarizeTasks } from './report.js'
import {
  createObservedEvidence,
  createPacketObservedBlock,
  deriveAdvisoryFindings,
  deriveCorrectionCandidates,
  validateReport,
} from './contracts.js'
import { experienceDataDir, experienceScenarioName, readExperiencePolicy } from './gate.js'
import { pruneSessions, readSessions, sessionStatus } from './store.js'
import { selectionIdPattern, traceSelection } from './trace.js'
import type { ExperienceObservedFlow } from './types.js'

interface Args {
  command: string
  sessions?: string
  scenario?: string
  selection?: string
  operation?: string
  spec?: string
  out?: string
  build?: string
  minCount?: number
  maxFlows?: number
  days?: number
  windowDays?: number
  max?: number
  json: boolean
  quiet: boolean
  includeAutomation: boolean
  pruneAutomation: boolean
  pruneEmpty: boolean
}

function usage(): string {
  return [
    'Usage: vrooli-experience <command> [options]',
    '',
    'This is a dedicated binary, not a `vrooli` subcommand.',
    '',
    'Commands:',
    '  report     Analyze recorded sessions into a friction report (default)',
    '  status     Show session count, size, and retention settings',
    '  trace      Read browser timing for one selection and operation as JSON',
    '  prune      Delete expired or excess session files',
    '  path       Print the default session directory',
    '  doctor     Check the installed api-base, instrumentation and session attribution',
    '',
    'Options:',
    '  --sessions <dir>   Session directory (or its parent)',
    '  --scenario <name>  Scenario name; selects the default directory',
    '  --selection <id>  Trace: exact selection UUID',
    '  --operation <id>  Trace: exact operation name',
    '  --spec <dir>       Scenario root or experience/ directory for journey diff',
    '  --out <dir>        Report output directory',
    '  --build <id>       Expected build identity (mismatch marks evidence stale)',
    '  --min-count <n>    Minimum repetitions for a flow (default 3)',
    '  --max-flows <n>    Maximum flows in the report (default 12)',
    '  --window-days <n>  Report sessions started within the last n days; keeps older data stored',
    '  --days <n>         Retention age for prune (default 30)',
    '  --max <n>          Maximum session files for prune (default 500)',
    '  --automation       Prune: remove sessions a browser automation driver owned',
    '  --empty            Prune: remove sessions that recorded no actions',
    '  --include-automation  Include sessions a browser automation driver owned',
    '  --json             Print the report JSON to stdout instead of a summary',
    '  --quiet            Only print output paths',
    '  -h, --help         Show this help',
    '',
    'Examples:',
    '  vrooli-experience report --scenario git-control-tower',
    '  vrooli-experience report --sessions ~/.vrooli/experience/sessions/git-control-tower \\',
    '    --spec scenarios/git-control-tower/experience --out /tmp/report',
  ].join('\n')
}

function parseArgs(argv: string[]): Args {
  const args: Args = { command: 'report', json: false, quiet: false, includeAutomation: false, pruneAutomation: false, pruneEmpty: false }
  const valueOptions = new Set(['--sessions', '--scenario', '--selection', '--operation', '--spec', '--out', '--build', '--min-count', '--max-flows', '--days', '--max', '--window-days'])
  let index = 0
  if (argv[0] && !argv[0].startsWith('-')) {
    args.command = argv[0]
    index = 1
  }
  for (; index < argv.length; index += 1) {
    const token = argv[index]!
    if (token === '-h' || token === '--help') {
      args.command = 'help'
      continue
    }
    if (token === '--json') {
      args.json = true
      continue
    }
    if (token === '--quiet') {
      args.quiet = true
      continue
    }
    if (token === '--include-automation') {
      args.includeAutomation = true
      continue
    }
    if (token === '--automation') {
      args.pruneAutomation = true
      continue
    }
    if (token === '--empty') {
      args.pruneEmpty = true
      continue
    }
    if (valueOptions.has(token)) {
      const value = argv[index + 1]
      if (value === undefined) throw new Error(`${token} requires a value`)
      index += 1
      switch (token) {
        case '--sessions': args.sessions = value; break
        case '--scenario': args.scenario = value; break
        case '--selection': args.selection = value; break
        case '--operation': args.operation = value; break
        case '--spec': args.spec = value; break
        case '--out': args.out = value; break
        case '--build': args.build = value; break
        case '--min-count': args.minCount = Number.parseInt(value, 10); break
        case '--max-flows': args.maxFlows = Number.parseInt(value, 10); break
        case '--days': args.days = Number.parseInt(value, 10); break
        case '--max': args.max = Number.parseInt(value, 10); break
        case '--window-days': {
          const days = Number.parseFloat(value)
          if (!Number.isFinite(days) || days <= 0) throw new Error('--window-days must be a positive number')
          args.windowDays = days
          break
        }
        default: break
      }
      continue
    }
    throw new Error(`Unknown argument: ${token}`)
  }
  return args
}

function resolveScenario(args: Args): string {
  return experienceScenarioName(args.scenario || path.basename(process.cwd()))
}

function resolveSessionsDir(args: Args, scenario: string): string {
  if (args.sessions) return path.resolve(args.sessions)
  return experienceDataDir(scenario)
}

function resolveSpecDir(args: Args, scenario: string): string | undefined {
  if (args.spec) return path.resolve(args.spec)
  const local = path.resolve(process.cwd(), 'scenarios', scenario, 'experience')
  return fs.existsSync(path.join(local, 'index.json')) ? local : undefined
}

function writeFile(file: string, content: string): void {
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, content, 'utf-8')
}

function fileHash(file: string): string | null {
  try {
    return createHash('sha256').update(fs.readFileSync(file)).digest('hex')
  } catch {
    return null
  }
}

/**
 * Detect the two failures that silently produce no usable evidence: a UI that
 * always serves an old copy of `api-base`, and a UI surface that is never
 * instrumented. Both are advisory; the exit code stays 0.
 */
function runDoctor(args: Args, scenario: string): number {
  const localAgent = fileURLToPath(new URL('./agent.js', import.meta.url))
  const localHash = fileHash(localAgent)
  const uiDir = path.resolve(process.cwd(), 'scenarios', scenario, 'ui')
  const installedAgent = path.join(uiDir, 'node_modules', '@vrooli', 'api-base', 'dist', 'experience', 'agent.js')
  const installedHash = fileHash(installedAgent)
  const serverFile = path.join(uiDir, 'server.js')

  let server = 'not found'
  try {
    const source = fs.readFileSync(serverFile, 'utf-8')
    if (source.includes('installExperienceTelemetry')) server = 'calls installExperienceTelemetry'
    else if (source.includes('startScenarioServer') || source.includes('createScenarioServer')) server = 'uses the shared scenario server'
    else server = 'NOT instrumented'
  } catch {
    // Leave the default.
  }

  const policyFile = path.resolve(process.cwd(), 'scenarios', scenario, '.vrooli', 'experience.json')
  const userPolicyFile = path.join(os.homedir(), '.vrooli', 'experience.json')
  const scenarioPolicy = fs.existsSync(policyFile) ? readExperiencePolicy(policyFile) : null
  const userPolicy = fs.existsSync(userPolicyFile) ? readExperiencePolicy(userPolicyFile) : null
  const policy = scenarioPolicy || userPolicy ? { ...(userPolicy ?? {}), ...(scenarioPolicy ?? {}) } : null

  const sessionsDir = resolveSessionsDir(args, scenario)
  const { batches } = readSessions(sessionsDir)
  const sessions = buildSessions(batches)
  const nonAutomatedSessions = sessions.filter((session) => session.automation === false)
  const automation = sessions.filter((session) => session.automation === true).length
  const unknown = sessions.filter((session) => session.automation === undefined).length
  const fragments = sessions.filter((session) =>
    !session.events.some((event) => event.type === 'session_start')
    && !session.events.some((event) => event.type === 'action')).length

  process.stdout.write(`scenario: ${scenario}\n`)
  process.stdout.write(`local agent: ${localHash ? localHash.slice(0, 16) : 'missing'}\n`)
  process.stdout.write(`installed api-base: ${installedHash ? installedHash.slice(0, 16) : 'not installed in ui/node_modules'}\n`)
  if (localHash && installedHash && localHash !== installedHash) {
    process.stdout.write('WARN: the UI serves a different api-base build. Run `pnpm install --ignore-workspace --force` in the UI directory, then restart the scenario.\n')
  }
  process.stdout.write(`server: ${server}\n`)
  process.stdout.write(`policy: ${policy ? JSON.stringify({ localHosts: policy.localHosts ?? [], routeParams: Object.keys(policy.routeParams ?? {}), taskOperations: policy.taskOperations ?? [], capabilities: policy.capabilities?.map((item) => item.id) ?? [] }) : 'none'}\n`)
  process.stdout.write(`sessions: ${nonAutomatedSessions.length} non-automated, ${automation} automation, ${unknown} unknown, ${fragments} fragment(s)\n`)
  const operations = policy?.taskOperations ?? []
  const coverage = new Map(summarizeTasks(nonAutomatedSessions, operations).map((metric) => [metric.operation, metric]))
  for (const operation of operations) {
    const metric = coverage.get(operation)
    process.stdout.write(`non-automated tasks ${operation}: ${metric?.starts ?? 0} started, ${metric?.finished ?? 0} finished, ${metric?.backendMeasured ?? 0} backend measured\n`)
  }
  if (unknown > 0) {
    process.stdout.write('NOTE: unknown sessions predate attribution or came from a driver that hides itself; prune with --empty if they recorded no actions.\n')
  }
  return 0
}

function runReport(args: Args, scenario: string): number {
  const sessionsDir = resolveSessionsDir(args, scenario)
  const specDir = resolveSpecDir(args, scenario)
  const status = sessionStatus(sessionsDir)
  if (status.sessions === 0) {
    process.stderr.write(`No sessions found in ${sessionsDir}\n`)
    process.stderr.write('Open a scenario locally and interact with it, then run this again.\n')
    return 0
  }

  const { batches, malformed, files } = readSessions(sessionsDir)
  if (batches.length === 0) {
    process.stderr.write(`Found ${files} file(s) but no parseable batches in ${sessionsDir}\n`)
    return 0
  }

  // Capability declarations live in the same per-scenario policy the server
  // reads. Prefer the scenario's own file so a report run from the repo root
  // sees the same declarations the UI saw.
  const scenarioPolicy = path.resolve(process.cwd(), 'scenarios', scenario, '.vrooli', 'experience.json')
  const policy = fs.existsSync(scenarioPolicy) ? readExperiencePolicy(scenarioPolicy) : readExperiencePolicy()
  const capabilities = policy?.capabilities
  const { report, observedFlows } = analyzeExperience(batches, {
    scenario,
    ...(specDir ? { specDir } : {}),
    ...(capabilities ? { capabilities } : {}),
    ...(policy?.routeParams ? { routeParams: policy.routeParams } : {}),
    ...(policy?.taskOperations ? { taskOperations: policy.taskOperations } : {}),
    ...(args.windowDays !== undefined ? { sinceMs: Date.now() - args.windowDays * 24 * 60 * 60 * 1000 } : {}),
    ...(args.includeAutomation ? { includeAutomation: true } : {}),
    ...(args.minCount !== undefined ? { minFlowCount: args.minCount } : {}),
    ...(args.maxFlows !== undefined ? { maxFlows: args.maxFlows } : {}),
  })

  if (args.json) {
    process.stdout.write(`${JSON.stringify(report, null, 2)}\n`)
  }

  const observedBehavior = createObservedEvidence(report, { ...(args.build ? { expectedBuild: args.build } : {}) })
  const advisoryFindings = deriveAdvisoryFindings(report)
  const correctionCandidates = deriveCorrectionCandidates(report)
  const packetObserved = createPacketObservedBlock(report)
  const validation = validateReport(report)
  if (!validation.ok || !validation.digestValid) {
    process.stderr.write(
      `Warning: generated report failed its own validation (${validation.ok ? 'digest mismatch' : validation.errors.join('; ')})\n`,
    )
  }

  const outDir = path.resolve(args.out || path.join(os.homedir(), '.vrooli', 'experience', 'reports', scenario))
  const jsonPath = path.join(outDir, 'friction-report.json')
  const markdownPath = path.join(outDir, 'friction-report.md')
  const flowsPath = path.join(outDir, 'observed-flows.json')
  const advisoryPath = path.join(outDir, 'advisory-findings.json')
  const candidatesPath = path.join(outDir, 'correction-candidates.json')
  const behaviorPath = path.join(outDir, 'observed-behavior.json')
  const packetPath = path.join(outDir, 'packet-observed.json')
  writeFile(jsonPath, `${JSON.stringify(report, null, 2)}\n`)
  writeFile(markdownPath, renderFrictionMarkdown(report))
  writeFile(flowsPath, `${JSON.stringify({ flows: observedFlows as ExperienceObservedFlow[] }, null, 2)}\n`)
  writeFile(advisoryPath, `${JSON.stringify({ schemaVersion: 'experience-advisory-findings/v1', findings: advisoryFindings }, null, 2)}\n`)
  writeFile(candidatesPath, `${JSON.stringify({ schemaVersion: 'experience-correction-candidates/v1', candidates: correctionCandidates }, null, 2)}\n`)
  writeFile(behaviorPath, `${JSON.stringify(observedBehavior, null, 2)}\n`)
  writeFile(packetPath, `${JSON.stringify(packetObserved, null, 2)}\n`)

  if (!args.quiet) {
    const declared = loadDeclaredSpec(specDir).journeys.length
    process.stdout.write(`${report.totals.sessions} sessions, ${report.totals.actions} actions, ${report.recommendations.length} recommendation(s)\n`)
    process.stdout.write(`Evidence: ${observedBehavior.state}; ${advisoryFindings.length} advisory finding(s), ${correctionCandidates.length} correction candidate(s)\n`)
    if (malformed > 0) process.stdout.write(`${malformed} malformed line(s) skipped\n`)
    if (declared > 0) process.stdout.write(`${declared} declared journey(s) compared\n`)
  }
  process.stdout.write(`${jsonPath}\n${markdownPath}\n${flowsPath}\n${advisoryPath}\n${candidatesPath}\n${behaviorPath}\n${packetPath}\n`)
  return 0
}

function main(argv: string[]): number {
  let args: Args
  try {
    args = parseArgs(argv)
  } catch (error) {
    process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n\n${usage()}\n`)
    return 2
  }

  if (args.command === 'help') {
    process.stdout.write(`${usage()}\n`)
    return 0
  }

  const scenario = resolveScenario(args)
  const sessionsDir = resolveSessionsDir(args, scenario)

  switch (args.command) {
    case 'report':
      return runReport(args, scenario)
    case 'trace': {
      if (!args.scenario || !args.selection || !selectionIdPattern.test(args.selection) ||
          !args.operation || !/^[a-z][a-z0-9-]{0,79}$/.test(args.operation)) {
        process.stderr.write('Trace requires --scenario, a selection UUID, and an operation name.\n')
        return 2
      }
      const { batches, malformed } = readSessions(sessionsDir)
      const sessions = buildSessions(batches.filter((batch) => batch.scenario === scenario))
        .filter((session) => args.includeAutomation || session.automation !== true)
      const attempts = traceSelection(sessions, args.selection, args.operation)
      process.stdout.write(`${JSON.stringify({
        scenario, selectionId: args.selection, operation: args.operation, attempts, malformed,
      }, null, 2)}\n`)
      return 0
    }
    case 'status': {
      const status = sessionStatus(sessionsDir)
      process.stdout.write(`${JSON.stringify({
        scenario,
        sessionDir: status.sessionDir,
        sessions: status.sessions,
        bytes: status.bytes,
        oldest: status.oldest ? new Date(status.oldest).toISOString() : null,
        newest: status.newest ? new Date(status.newest).toISOString() : null,
      }, null, 2)}\n`)
      return 0
    }
    case 'prune': {
      const result = pruneSessions(sessionsDir, {
        maxAgeDays: args.days ?? 30,
        maxSessions: args.max ?? 500,
        automation: args.pruneAutomation,
        empty: args.pruneEmpty,
      })
      process.stdout.write(`removed ${result.removed} session(s), kept ${result.kept}\n`)
      return 0
    }
    case 'path':
      process.stdout.write(`${sessionsDir}\n`)
      return 0
    case 'doctor':
      return runDoctor(args, scenario)
    default:
      process.stderr.write(`Unknown command: ${args.command}\n\n${usage()}\n`)
      return 2
  }
}

process.stdout.on('error', (error: NodeJS.ErrnoException) => {
  if (error.code === 'EPIPE') process.exit(0)
})
process.stderr.on('error', (error: NodeJS.ErrnoException) => {
  if (error.code === 'EPIPE') process.exit(0)
})

process.exitCode = main(process.argv.slice(2))
