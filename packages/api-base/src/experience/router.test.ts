import { afterEach, expect, it } from 'vitest'
import express from 'express'
import { createServer, type Server } from 'node:http'
import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import { createExperienceTelemetryRouter } from './router.js'
import { buildSessions } from './report.js'
import { readSessions, sessionStatus } from './store.js'
import type { ResolvedExperienceTelemetry } from './types.js'

const servers: Server[] = []
const directories: string[] = []

afterEach(async () => {
  await Promise.all(servers.splice(0).map((server) => new Promise<void>((resolve) => server.close(() => resolve()))))
  directories.splice(0).forEach((directory) => fs.rmSync(directory, { recursive: true, force: true }))
})

it('stores explicitly non-automated sessions and discards unknown and automation sessions at intake', async () => {
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'experience-attribution-'))
  directories.push(dataDir)
  const telemetry: ResolvedExperienceTelemetry = {
    enabled: true,
    source: 'test',
    scenario: 'test-scenario',
    dataDir,
    assetPath: '/agent.js',
    ingestPath: '/events',
    statusPath: '/status',
    sample: 1,
    captureLabels: true,
    performance: true,
    maxBodyBytes: 64 * 1024,
    maxEventsPerBatch: 20,
    maxEventsPerSession: 5000,
    maxAgeDays: 30,
    maxSessions: 500,
    allowRemoteHosts: false,
    localHosts: [],
    routeParams: {},
    verbose: false,
  }
  const app = express().use(createExperienceTelemetryRouter(telemetry))
  const server = createServer(app)
  servers.push(server)
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  const address = server.address()
  if (!address || typeof address === 'string') throw new Error('test server did not bind a TCP port')
  const endpoint = `http://127.0.0.1:${address.port}/events`
  const event = { type: 'session_start', ts: 1, automation: false }
  const send = (sessionId: string, automation?: boolean, eventAutomation = false) => fetch(endpoint, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({
      v: 1, sessionId, ...(automation === undefined ? {} : { automation }),
      events: [{ ...event, automation: eventAutomation }],
    }),
  })

  const before = sessionStatus(dataDir)
  expect((await send('human-session', false)).status).toBe(204)
  const stored = readSessions(dataDir).batches
  expect(stored).toHaveLength(1)
  expect(stored[0]?.automation).toBe(false)
  const sessions = buildSessions(stored)
  const attributedSessions = sessions.filter((session) => typeof session.automation === 'boolean')
  expect(attributedSessions).toHaveLength(sessions.length)
  expect(sessions.map((session) => session.automation)).toEqual([false])
  const afterHuman = sessionStatus(dataDir)
  expect(afterHuman.sessions).toBe(1)
  expect(afterHuman.bytes).toBeGreaterThan(before.bytes)

  expect((await send('automation-session', true, true)).status).toBe(204)
  expect((await send('unknown-session')).status).toBe(204)
  expect((await send('inconsistent-session', false, true)).status).toBe(204)
  const afterDrops = sessionStatus(dataDir)
  expect(afterDrops.sessions).toBe(1)
  expect(afterDrops.bytes).toBe(afterHuman.bytes)
  expect(readSessions(dataDir).batches.map((batch) => batch.automation)).toEqual([false])
})
