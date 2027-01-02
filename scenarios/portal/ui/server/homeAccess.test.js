import { spawn } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdtempSync, rmSync } from 'node:fs'
import { createServer, request as requestHttp } from 'node:http'
import { request as requestHttps } from 'node:https'
import net from 'node:net'
import { networkInterfaces, tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createHomeAccess } from './homeAccess.js'

const TV = '192.168.1.20'
const caller = (address, headers = {}) => ({ socket: { remoteAddress: address }, headers })
const answering = (...addresses) => vi.fn(async () => ({ ok: true, json: async () => ({ devices: addresses.map(address => ({ id: 'd', address })) }) }))
const access = (fetcher, more = {}) => createHomeAccess({ apiPort: 1, fetcher, ownAddresses: () => ['192.168.1.2', 'fd00::2'], ...more })

describe('who Portal answers', () => {
  it.each([
    ['this computer', '127.0.0.1', true], ['this computer', '::1', true], ['this computer', '::ffff:127.0.0.1', true],
    ['this computer at its address in the network', '192.168.1.2', true], ['this computer at its address in the network', 'fd00::2', true],
    ['the TV', TV, true], ['the TV', `::ffff:${TV}`, true],
    ['another device', '192.168.1.21', false], ['an address that starts like the TV\'s', '192.168.1.200', false],
    ['another device', 'fd00::5', false], ['a caller that is gone', undefined, false],
  ])('%s, %s: %s', async (_who, address, admitted) => {
    expect(await access(answering(TV))(caller(address))).toBe(admitted)
  })

  it('believes nothing a device writes about itself', async () => {
    const lies = { 'x-forwarded-for': TV, 'x-real-ip': '127.0.0.1', forwarded: `for=${TV}`, 'cf-connecting-ip': '127.0.0.1', host: 'localhost' }
    expect(await access(answering(TV))(caller('192.168.1.21', lies))).toBe(false)
  })

  it('lets the tunnel in, which names an outside caller', async () => {
    expect(await access(answering())(caller('127.0.0.1', { 'x-forwarded-for': '203.0.113.9', 'cf-connecting-ip': '203.0.113.9' }))).toBe(true)
  })

  it.each([
    ['nobody is chosen', answering()],
    ['the choice cannot be read', async () => ({ ok: false })],
    ['the API does not answer', async () => { throw new Error('down') }],
    ['the answer is no list', async () => ({ ok: true, json: async () => ({}) })],
  ])('refuses the TV when %s, and still lets this computer in', async (_name, fetcher) => {
    const admits = access(fetcher)
    expect(await admits(caller(TV))).toBe(false)
    expect(await admits(caller('127.0.0.1'))).toBe(true)
    expect(await admits(caller('192.168.1.2'))).toBe(true)
  })

  it('follows a changed choice within seconds, and never lives on an old answer', async () => {
    let time = 0
    let chosen = [TV]
    const admits = access(async () => {
      if (!chosen) throw new Error('down')
      return answering(...chosen)()
    }, { now: () => time })
    expect(await admits(caller(TV))).toBe(true)
    // The router gave the TV another address, and the person chose that one.
    chosen = ['192.168.1.33']
    time = 5000
    expect(await admits(caller(TV))).toBe(false)
    expect(await admits(caller('192.168.1.33'))).toBe(true)
    chosen = null
    time = 10000
    expect(await admits(caller('192.168.1.33'))).toBe(false)
    chosen = ['192.168.1.33']
    expect(await admits(caller('192.168.1.33'))).toBe(true)
  })
})

const atHome = Object.values(networkInterfaces()).flat().find(entry => entry?.family === 'IPv4' && !entry.internal)?.address

// Makes a server forget its own addresses when told to. From then on a
// connection from this computer's address in the network is a device like any other.
const FORGETS = `data:text/javascript,${encodeURIComponent(`
import os from 'node:os'
import { syncBuiltinESMExports } from 'node:module'
process.on('SIGUSR2', () => { os.networkInterfaces = () => ({}); syncBuiltinESMExports(); console.log('forgot') })
`)}`

// The real page server with its certificate, as it runs, before a pretend API
// and a pretend app.
describe.skipIf(!atHome)('the page server', () => {
  const heard = []
  let chosen = []
  let api
  let app
  let folder
  let portal
  let port
  let time = 0

  const listen = handler => new Promise(resolve => {
    const server = createServer((req, res) => { heard.push(req); handler(req, res) })
    server.on('upgrade', (req, socket) => {
      heard.push(req)
      const accept = createHash('sha1').update(`${req.headers['sec-websocket-key']}258EAFA5-E914-47DA-95CA-C5AB0DC85B11`).digest('base64')
      socket.write(`HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`)
      socket.on('error', () => {})
      socket.on('data', data => socket.write(data))
    })
    server.listen(0, '127.0.0.1', () => resolve(server))
  })

  const ask = (host, path, { method = 'GET', headers = {}, body, echo } = {}) => new Promise((resolve, reject) => {
    const secure = host !== '127.0.0.1'
    const req = (secure ? requestHttps : requestHttp)({ host, port, path, method, headers, rejectUnauthorized: false, agent: false }, res => {
      let text = ''
      res.on('data', chunk => { text += chunk })
      res.on('end', () => resolve({ status: res.statusCode, text }))
    })
    req.on('upgrade', (res, socket) => {
      socket.once('data', data => { socket.destroy(); resolve({ status: res.statusCode, text: String(data) }) })
      socket.write(echo)
    })
    req.on('error', reject)
    req.end(body)
  })
  // What the TV app sends (android-tv PortalClient.rpcAt).
  const rpc = (host, method, message, headers = {}) => ask(host, `/vrooli.portal.v1.surfaces.${method}`, {
    method: 'POST', body: JSON.stringify(message), headers: { 'Content-Type': 'application/json', 'Connect-Protocol-Version': '1', ...headers },
  })
  const socketTo = (host, path, headers = {}) => ask(host, path, {
    echo: 'hello', headers: { connection: 'Upgrade', upgrade: 'websocket', 'sec-websocket-version': '13', 'sec-websocket-key': 'dGhlIHNhbXBsZSBub25jZQ==', ...headers },
  })
  const says = text => new Promise((resolve, reject) => {
    portal.stdout.on('data', data => { if (String(data).includes(text)) resolve() })
    portal.once('exit', code => reject(new Error(`the page server ended: ${code}`)))
  })
  const choose = async (...addresses) => {
    chosen = addresses
    await new Promise(resolve => setTimeout(resolve, Math.max(0, time + 5100 - Date.now())))
    time = Date.now()
  }

  beforeAll(async () => {
    app = await listen((req, res) => {
      const page = req.url.startsWith('/?')
      res.setHeader('content-type', page ? 'text/html' : 'application/json')
      res.end(page ? '<html><head></head><body>notes</body></html>' : '{"saved":true}')
    })
    api = await listen((req, res) => {
      const answers = {
        '/api/v1/home-devices': { devices: chosen.map(address => ({ id: 'tv', address })) },
        '/api/v1/applications/notes/proxy-target': { id: 'notes', scenario_name: 'notes', port_mappings: { UI_PORT: app.address().port } },
        '/vrooli.portal.v1.surfaces.ApplicationCatalogService/ListApplications': { applications: [{ scenario: 'notes' }] },
        '/vrooli.portal.v1.surfaces.ApplicationCatalogService/ResolveApplication': { url: '/apps/notes/proxy/' },
      }
      res.statusCode = answers[req.url] ? 200 : 404
      res.setHeader('content-type', 'application/json')
      res.end(JSON.stringify(answers[req.url] ?? {}))
    })
    const probe = net.createServer()
    await new Promise(resolve => probe.listen(0, '127.0.0.1', resolve))
    port = probe.address().port
    await new Promise(resolve => probe.close(resolve))
    folder = mkdtempSync(join(tmpdir(), 'portal-tls-'))
    portal = spawn(process.execPath, ['--import', FORGETS, 'server.js'], {
      env: {
        PATH: process.env.PATH, HOME: folder, VROOLI_LIFECYCLE_MANAGED: 'true', UI_PORT: String(port), API_PORT: String(api.address().port),
        PORTAL_TLS_CERT_FILE: join(folder, 'portal.crt'), PORTAL_TLS_KEY_FILE: join(folder, 'portal.key'),
      },
      stdio: ['ignore', 'pipe', 'inherit'],
    })
    await says('listening')
  }, 30000)
  afterAll(async () => {
    portal?.removeAllListeners('exit')
    portal?.kill('SIGKILL')
    api?.close()
    app?.close()
    if (folder) rmSync(folder, { recursive: true, force: true })
  })
  beforeEach(() => { heard.length = 0 })

  it('lets this computer in, also at its address in the network, and forgets that for the tests below', async () => {
    for (const host of ['127.0.0.1', atHome]) {
      expect((await rpc(host, 'ApplicationCatalogService/ListApplications', {})).status).toBe(200)
      expect((await ask(host, '/apps/notes/proxy/?display=tv', { headers: { accept: 'text/html' } })).text).toContain('notes')
    }
    const forgot = says('forgot')
    portal.kill('SIGUSR2')
    await forgot
  })

  it('refuses a device nobody chose before anything is passed on', async () => {
    await choose()
    const lies = { 'x-forwarded-for': '127.0.0.1', 'x-real-ip': '127.0.0.1', forwarded: 'for=127.0.0.1', 'cf-connecting-ip': '127.0.0.1', host: `localhost:${port}` }
    for (const headers of [{}, lies]) {
      for (const path of ['/', '/index.html', '/health', '/config', '/frame', '/api/v1/home-devices', '/apps/notes/proxy/', '/apps/notes/ports/UI_PORT/proxy/', '/%2e%2e/']) {
        expect(await ask(atHome, path, { headers })).toEqual({ status: 403, text: expect.stringContaining('not one of those chosen') })
      }
      expect((await rpc(atHome, 'ApplicationCatalogService/ListApplications', {}, headers)).status).toBe(403)
      expect((await ask(atHome, '/apps/notes/proxy/api/v1/notes', { method: 'DELETE', headers })).status).toBe(403)
      expect((await socketTo(atHome, '/apps/notes/proxy/ws', headers)).status).toBe(403)
      expect((await socketTo(atHome, '/api/v1/portal/voice/transcribe-stream-v2', headers)).status).toBe(403)
    }
    // The page server asked for the choice, and that is all anybody behind it heard.
    expect(heard.filter(req => req.url !== '/api/v1/home-devices')).toHaveLength(0)
  }, 20000)

  it('gives the chosen TV everything it had: list, page, change and socket', async () => {
    await choose(atHome)
    const lies = { 'x-forwarded-for': '127.0.0.1', 'x-real-ip': '127.0.0.1', forwarded: 'for=127.0.0.1' }
    expect(JSON.parse((await rpc(atHome, 'ApplicationCatalogService/ListApplications', {})).text).applications).toHaveLength(1)
    const { url } = JSON.parse((await rpc(atHome, 'ApplicationCatalogService/ResolveApplication', { scenario: 'notes', useGateway: true })).text)
    heard.length = 0
    expect((await ask(atHome, `${url}?display=tv`, { headers: { accept: 'text/html', ...lies } })).text).toContain('notes')
    expect(await ask(atHome, `${url}api/v1/notes`, { method: 'DELETE', headers: lies })).toEqual({ status: 200, text: '{"saved":true}' })
    expect(await socketTo(atHome, `${url}ws`, lies)).toEqual({ status: 101, text: 'hello' })
    // The app is told that this is not this computer, whatever the device says.
    const inApp = heard.filter(req => !req.url.startsWith('/api/v1/applications') && req.url !== '/api/v1/home-devices')
    expect(inApp).toHaveLength(3)
    for (const req of inApp) {
      expect(req.headers['x-forwarded-for']).toBe(atHome)
      expect(req.headers).not.toHaveProperty('x-real-ip')
      expect(req.headers).not.toHaveProperty('forwarded')
    }
  }, 20000)

  it('leaves the tunnel as it is, which comes from here and names an outside caller', async () => {
    await choose()
    const tunnel = { 'x-forwarded-for': '203.0.113.9', 'cf-connecting-ip': '203.0.113.9', 'x-forwarded-proto': 'https' }
    expect((await ask('127.0.0.1', '/apps/notes/proxy/?', { headers: { accept: 'text/html', ...tunnel } })).status).toBe(200)
    expect((await ask('127.0.0.1', '/apps/notes/proxy/api/v1/notes', { method: 'DELETE', headers: tunnel })).status).toBe(200)
    expect(await socketTo('127.0.0.1', '/apps/notes/proxy/ws', tunnel)).toEqual({ status: 101, text: 'hello' })
    expect(heard.at(-1).headers['x-forwarded-for']).toBe('203.0.113.9')
  }, 20000)
})
