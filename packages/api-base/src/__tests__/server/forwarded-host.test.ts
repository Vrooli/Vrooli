import { createServer, request as httpRequest, type IncomingHttpHeaders, type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import * as os from 'node:os'
import { join } from 'node:path'
import express from 'express'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { isLoopbackAddress, setForwardedHost } from '../../server/client-address.js'
import { createScenarioProxyHost } from '../../server/host.js'
import { createScenarioServer } from '../../server/template.js'

describe('the name an upstream is told', () => {
  it.each([
    ['this computer', '127.0.0.1', 'localhost:3000', undefined, 'localhost:3000'],
    ['this computer behind a local relay', '127.0.0.1', '127.0.0.1:3000', 'localhost:24965', '127.0.0.1:3000'],
    ['this computer over IPv6', '::1', '[::1]:3000', '[::1]', '[::1]:3000'],
    ['a website pointed at this computer', '127.0.0.1', 'evil.example:3000', undefined, 'evil.example:3000'],
    ['the same, claiming to be local', '127.0.0.1', 'evil.example', 'localhost', 'evil.example'],
    ['the same, behind a relay', '::ffff:127.0.0.1', '127.0.0.1:3000', 'evil.example', 'evil.example'],
    ['the same, behind a relay without a Host', '127.0.0.1', undefined, 'evil.example', 'evil.example'],
    ['a foreign name hidden behind a local one', '127.0.0.1', 'localhost:3000', 'localhost, evil.example', 'evil.example'],
    ['names that only look local', '127.0.0.1', 'localhost', '127.0.0.1.evil.example', '127.0.0.1.evil.example'],
    ['a second foreign name', '127.0.0.1', 'portal.example.com', 'evil.example', 'portal.example.com'],
    ['a device in the network', '192.168.1.40', '192.168.1.5:3000', 'localhost', '192.168.1.5:3000'],
    ['a device in the network that states a name', '192.168.1.40', 'localhost', 'evil.example', 'localhost'],
    ['nobody who says a name', '127.0.0.1', undefined, 'localhost', undefined],
  ])('%s', (_who, remoteAddress, host, supplied, expected) => {
    const incoming: IncomingHttpHeaders = { ...(host && { host }), ...(supplied && { 'x-forwarded-host': supplied }) }
    const headers = { ...incoming }
    setForwardedHost(headers, { socket: { remoteAddress }, headers: incoming } as never)
    expect(headers['x-forwarded-host']).toBe(expected)
  })
})

const home = Object.values(os.networkInterfaces()).flat().find((entry) => entry?.family === 'IPv4' && !isLoopbackAddress(entry.address))?.address
const upgrade = { connection: 'Upgrade', upgrade: 'websocket', 'sec-websocket-version': '13', 'sec-websocket-key': 'dGhlIHNhbXBsZSBub25jZQ==' }

/**
 * A browser asks one app's page server, which passes the call to a second app's
 * page server, which passes it to that app's API: three real servers.
 */
describe('through two page servers', () => {
  const servers: Server[] = []
  const seen: IncomingHttpHeaders[] = []
  const vrooliHome = mkdtempSync(join(os.tmpdir(), 'forwarded-host-'))
  const usualHome = process.env.VROOLI_HOME
  let outer = 0
  let inner = 0
  let localPort = ''

  async function listen(server: Server): Promise<number> {
    servers.push(server)
    await new Promise<void>((resolve) => server.listen(0, '0.0.0.0', resolve))
    return (server.address() as AddressInfo).port
  }
  function ask(path: string, headers: Record<string, string | string[]>, hostname = '127.0.0.1') {
    return new Promise<{ status: number; headers: IncomingHttpHeaders; firstPiece: string }>((resolve, reject) => {
      const req = httpRequest({ hostname, port: outer, path, headers }, (res) => {
        let firstPiece = ''
        const done = () => resolve({ status: res.statusCode!, headers: res.headers, firstPiece })
        // The API never ends a stream, so an answer proves it was not held back.
        res.on('data', (chunk) => { firstPiece ||= String(chunk); if (path.endsWith('stream')) { done(); req.destroy() } })
        res.on('end', done)
      })
      req.on('upgrade', (res, socket) => { socket.destroy(); resolve({ status: res.statusCode!, headers: res.headers, firstPiece: '' }) })
      req.on('error', reject)
      req.end()
    })
  }

  beforeAll(async () => {
    const api = createServer((req, res) => {
      seen.push(req.headers)
      res.setHeader('content-type', req.url!.endsWith('stream') ? 'text/event-stream' : 'application/json')
      if (req.url!.endsWith('stream')) res.write('data: first\n\n')
      else res.end('{}')
    })
    api.on('upgrade', (req, socket) => {
      seen.push(req.headers)
      socket.write('HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n')
      socket.on('error', () => socket.destroy()).on('end', () => socket.destroy()).resume()
    })
    const apiPort = await listen(api)

    const page = (serviceName: string, extra: object, setupRoutes?: (app: express.Express) => void) => {
      const app = createScenarioServer({ uiPort: 1, apiPort, distDir: './missing', serviceName, wsPathPrefix: '/api', disableLifecycleGuard: true, ...extra, ...(setupRoutes && { setupRoutes }) } as never)
      return { app, server: createServer(app) }
    }
    const second = page('inner', {})
    second.server.on('upgrade', (second.app as never as { __wsUpgradeHandler: never }).__wsUpgradeHandler)
    inner = await listen(second.server)

    mkdirSync(join(vrooliHome, 'peers'))
    writeFileSync(join(vrooliHome, 'peers', 'inner.json'), JSON.stringify({ schema_version: 1, scenario: 'inner', owner_pid: process.pid, ports: { ui: inner } }))
    process.env.VROOLI_HOME = vrooliHome

    const host = createScenarioProxyHost({ hostScenario: 'outer', fetchAppMetadata: async () => ({ id: 'inner', port_mappings: { UI_PORT: inner, API_PORT: inner } }) })
    const first = page('outer', { localPortProxy: true, embeddedProxy: true }, (app) => { app.use(host.router) })
    first.server.on('upgrade', (req, socket, head) => {
      host.handleUpgrade(req, socket as never, head).then((handled) => {
        if (!handled) (first.app as never as { __wsUpgradeHandler: (...args: unknown[]) => void }).__wsUpgradeHandler(req, socket, head)
      })
    })
    outer = await listen(first.server)

    const opened = await ask(`/_local/${inner}/api/`, { host: `localhost:${outer}`, accept: 'text/html', 'sec-fetch-site': 'same-origin', 'sec-fetch-mode': 'navigate', 'sec-fetch-dest': 'document' })
    localPort = String(opened.headers.location).replace(/\/api\/$/, '')
    expect(localPort).toMatch(/^\/_local\/\d+\/\d{13}\./)
  })
  afterAll(async () => {
    if (usualHome === undefined) delete process.env.VROOLI_HOME
    else process.env.VROOLI_HOME = usualHome
    rmSync(vrooliHome, { recursive: true, force: true })
    for (const server of servers) {
      server.closeAllConnections()
      await new Promise((resolve) => server.close(resolve))
    }
  })

  const ways = [
    ['the host proxy, a request', () => '/apps/inner/proxy/api/v1/look', {}],
    ['the host proxy, a stream', () => '/apps/inner/proxy/api/v1/stream', {}],
    ['the host proxy, a WebSocket', () => '/apps/inner/proxy/api/v1/socket', upgrade],
    ['the local-port proxy, a request', () => `${localPort}/api/v1/look`, {}],
    ['the local-port proxy, a stream', () => `${localPort}/api/v1/stream`, {}],
    ['the local-port proxy, a WebSocket', () => `${localPort}/api/v1/socket`, upgrade],
    ['the embedded proxy, a request', () => '/embedded/inner/api/v1/look', {}],
    ['the embedded proxy, a stream', () => '/embedded/inner/api/v1/stream', {}],
  ] as const

  async function told(path: string, headers: Record<string, string | string[]>, hostname?: string) {
    seen.length = 0
    const answer = await ask(path, headers, hostname)
    expect(answer.status, path).toBe('upgrade' in headers ? 101 : 200)
    if (path.endsWith('stream')) expect(answer.firstPiece).toBe('data: first\n\n')
    expect(seen).toHaveLength(1)
    return seen[0]!
  }

  describe.each(ways)('%s', (_way, path, kind) => {
    it.each([
      ['as it is', {}],
      ['claiming to be this computer', { 'x-forwarded-host': 'localhost', 'x-forwarded-for': '127.0.0.1' }],
      ['with two names in one line', { 'x-forwarded-host': 'localhost, 127.0.0.1' }],
      ['with two lines', { 'x-forwarded-host': ['localhost', 'localhost:1'] }],
    ])('a website pointed at this computer keeps its name, %s', async (_how, claims) => {
      expect((await told(path(), { ...kind, host: `evil.example:${outer}`, ...claims } as never))['x-forwarded-host']).toBe(`evil.example:${outer}`)
    })

    it('this computer stays this computer', async () => {
      expect(await told(path(), { ...kind, host: `localhost:${outer}` })).toMatchObject({ 'x-forwarded-host': `127.0.0.1:${inner}`, 'x-forwarded-for': '127.0.0.1' })
    })

    it('a phone through the tunnel keeps its name, address and proof', async () => {
      const proof = { 'cf-connecting-ip': '203.0.113.9', 'cf-access-jwt-assertion': 'signed' }
      expect(await told(path(), { ...kind, host: 'outer.example.com', 'x-forwarded-for': '203.0.113.9', ...proof }))
        .toMatchObject({ 'x-forwarded-host': 'outer.example.com', 'x-forwarded-for': '203.0.113.9', ...proof })
    })
  })

  // The local-port proxy answers only connections of this computer.
  it.skipIf(!home).each(ways.filter(([way]) => !way.startsWith('the local-port')))('%s from a device in the network keeps its address', async (_way, path, kind) => {
    const headers = await told(path(), { ...kind, host: `${home}:${outer}`, 'x-forwarded-host': 'localhost', 'x-forwarded-for': '127.0.0.1' }, home)
    expect(headers).toMatchObject({ 'x-forwarded-host': `${home}:${outer}`, 'x-forwarded-for': home })
  })

  it('a hosted page is asked for under the same name', async () => {
    const pages: IncomingHttpHeaders[] = []
    const page = await listen(createServer((req, res) => { pages.push(req.headers); res.setHeader('content-type', 'text/html'); res.end('<html><head></head></html>') }))
    const host = createScenarioProxyHost({ hostScenario: 'outer', fetchAppMetadata: async () => ({ id: 'inner', port_mappings: { UI_PORT: page } }) })
    const app = express()
    app.use(host.router)
    const usual = outer
    outer = await listen(createServer(app))
    try {
      await ask('/apps/inner/proxy/', { host: 'evil.example', accept: 'text/html', 'x-forwarded-host': 'localhost' })
    } finally { outer = usual }
    expect(pages.map((headers) => headers['x-forwarded-host'])).toEqual(['evil.example'])
  })
})
