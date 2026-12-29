import { createServer, request as httpRequest, type IncomingHttpHeaders, type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import * as os from 'node:os'
import express from 'express'
import { afterEach, describe, expect, it } from 'vitest'
import { clientAddress, isLoopbackAddress, setClientAddress } from '../../server/client-address.js'
import { createScenarioServer } from '../../server/template.js'
import { createScenarioProxyHost } from '../../server/host.js'
import { proxyToApi, proxyWebSocketUpgrade } from '../../server/proxy.js'

const from = (remoteAddress: string | undefined, headers: IncomingHttpHeaders = {}) => ({ socket: { remoteAddress }, headers }) as never

describe('the address an upstream is told', () => {
  it.each([
    ['this computer', '127.0.0.1', undefined, '127.0.0.1'],
    ['this computer over a mapped address', '::ffff:127.0.0.1', undefined, '127.0.0.1'],
    ['this computer over IPv6', '::1', undefined, '::1'],
    ['a relay here that names an outside caller', '127.0.0.1', '203.0.113.9', '203.0.113.9'],
    ['a device in the network', '192.168.1.40', undefined, '192.168.1.40'],
    ['a device in the network that claims to be this computer', '::ffff:192.168.1.40', '127.0.0.1', '192.168.1.40'],
    ['a connection that is already gone', undefined, '127.0.0.1', 'unknown'],
  ])('%s', (_who, peer, supplied, expected) => {
    expect(clientAddress(from(peer, supplied ? { 'x-forwarded-for': supplied } : {}))).toBe(expected)
  })

  it('drops what a device wrote about itself and leaves the tunnel headers alone', () => {
    const headers: Record<string, string> = { 'x-real-ip': '127.0.0.1', forwarded: 'for=127.0.0.1', 'cf-connecting-ip': '203.0.113.9' }
    setClientAddress(headers, from('192.168.1.40', headers))
    expect(headers).toEqual({ 'x-forwarded-for': '192.168.1.40', 'cf-connecting-ip': '203.0.113.9' })
  })
})

const networkAddress = Object.values(os.networkInterfaces()).flat().find((entry) => entry?.family === 'IPv4' && !isLoopbackAddress(entry.address))?.address

describe('through real servers', () => {
  const servers: Server[] = []
  afterEach(async () => {
    for (const server of servers.splice(0)) {
      server.closeAllConnections()
      await new Promise((resolve) => server.close(resolve))
    }
  })
  async function listen(server: Server, host = '0.0.0.0'): Promise<number> {
    servers.push(server)
    await new Promise<void>((resolve) => server.listen(0, host, resolve))
    return (server.address() as AddressInfo).port
  }
  /** An API that records what it was told, for requests and upgrades. */
  async function api() {
    const seen: IncomingHttpHeaders[] = []
    const server = createServer((req, res) => { seen.push(req.headers); res.end('{}') })
    server.on('upgrade', (req, socket) => { seen.push(req.headers); socket.end('HTTP/1.1 401 Unauthorized\r\nConnection: close\r\n\r\n') })
    return { port: await listen(server, '127.0.0.1'), seen }
  }
  function send(hostname: string, port: number, path: string, headers: Record<string, string> = {}): Promise<void> {
    return new Promise((resolve, reject) => {
      const req = httpRequest({ hostname, port, path, headers: { host: `localhost:${port}`, ...headers } }, (res) => { res.resume(); res.on('end', resolve) })
      req.on('error', reject)
      req.end()
    })
  }
  const upgrade = { connection: 'Upgrade', upgrade: 'websocket', 'sec-websocket-version': '13', 'sec-websocket-key': 'dGhlIHNhbXBsZSBub25jZQ==' }

  async function scenario(apiPort: number): Promise<number> {
    const app = createScenarioServer({ uiPort: 1, apiPort, distDir: './missing', serviceName: 'sample', wsPathPrefix: '/api', disableLifecycleGuard: true })
    const server = createServer(app)
    server.on('upgrade', (app as never as { __wsUpgradeHandler: never }).__wsUpgradeHandler)
    return listen(server)
  }

  it.each([['a request', {}], ['a WebSocket', upgrade]])('%s from this computer stays local', async (_kind, headers) => {
    const { port, seen } = await api()
    await send('127.0.0.1', await scenario(port), '/api/v1/looking', headers)
    expect(seen[0]!['x-forwarded-for']).toBe('127.0.0.1')
  })

  it.each([['a request', {}], ['a WebSocket', upgrade]])('%s through the tunnel keeps the visitor', async (_kind, headers) => {
    const { port, seen } = await api()
    await send('127.0.0.1', await scenario(port), '/api/v1/looking', {
      ...headers, 'x-forwarded-for': '203.0.113.9', 'cf-connecting-ip': '203.0.113.9', 'cf-access-jwt-assertion': 'signed',
    })
    expect(seen[0]).toMatchObject({ 'x-forwarded-for': '203.0.113.9', 'cf-connecting-ip': '203.0.113.9', 'cf-access-jwt-assertion': 'signed' })
  })

  it.skipIf(!networkAddress).each([['a request', {}], ['a WebSocket', upgrade]])('%s from the network cannot pass as this computer', async (_kind, headers) => {
    const { port, seen } = await api()
    await send(networkAddress!, await scenario(port), '/api/v1/looking', { ...headers, 'x-forwarded-for': '127.0.0.1', 'x-real-ip': '127.0.0.1' })
    expect(seen[0]!['x-forwarded-for']).toBe(networkAddress)
    expect(seen[0]!['x-real-ip']).toBeUndefined()
  })

  it.skipIf(!networkAddress)('a caller from the network is still named after a second page server', async () => {
    const { port: apiPort, seen } = await api()
    const inner = await scenario(apiPort)
    const pages: IncomingHttpHeaders[] = []
    const page = await listen(createServer((req, res) => { pages.push(req.headers); res.setHeader('content-type', 'text/html'); res.end('<html><head></head></html>') }), '127.0.0.1')
    const host = createScenarioProxyHost({ hostScenario: 'host', fetchAppMetadata: async () => ({ id: 'inner', port_mappings: { UI_PORT: page, API_PORT: inner } }) })
    const app = express()
    app.use(host.router)
    const outer = createServer(app)
    outer.on('upgrade', (req, socket, head) => { void host.handleUpgrade(req, socket as never, head) })
    const outerPort = await listen(outer)

    await send(networkAddress!, outerPort, '/apps/inner/proxy/api/v1/looking', { 'x-forwarded-for': '127.0.0.1' })
    await send(networkAddress!, outerPort, '/apps/inner/proxy/api/v1/socket', upgrade)
    await send(networkAddress!, outerPort, '/apps/inner/proxy/', { accept: 'text/html' })
    expect(seen.map((headers) => headers['x-forwarded-for'])).toEqual([networkAddress, networkAddress])
    expect(pages[0]!['x-forwarded-for']).toBe(networkAddress)
  })

  it('lets a scenario state the peer itself', async () => {
    const { port: apiPort, seen } = await api()
    const app = express()
    app.use((req, res) => { void proxyToApi(req, res, '/', { apiPort, headers: { 'x-forwarded-for': 'unknown' } }) })
    const server = createServer(app)
    server.on('upgrade', (req, socket, head) => proxyWebSocketUpgrade(req, socket, head, { apiPort, headers: { 'x-forwarded-for': 'unknown' } }))
    const port = await listen(server)
    await send('127.0.0.1', port, '/')
    await send('127.0.0.1', port, '/', upgrade)
    expect(seen.map((headers) => headers['x-forwarded-for'])).toEqual(['unknown', 'unknown'])
  })
})
