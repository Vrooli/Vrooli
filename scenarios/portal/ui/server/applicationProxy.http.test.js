import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtempSync, rmSync } from 'node:fs'
import { createServer, request } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'
import { createScenarioServer } from '@vrooli/api-base/server'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'

const local = '127.0.0.1'
const hosted = '/apps/vrooli-onboarding/proxy'
const library = '/vrooli.vrooli_onboarding.v1.library.LibraryService'
const act = '/vrooli.portal.v1.surfaces.ApplicationLifecycleService/Act'
const slowReply = (res, ms) => {
  const timer = setTimeout(() => res.end('{}'), ms)
  res.on('close', () => clearTimeout(timer))
}

async function listen(server) {
  server.listen(0, local)
  await once(server, 'listening')
  return server.address().port
}

// Real Portal entry point and scenario UI, with loopback stand-ins for both
// APIs. The fixtures accept bytes only and never perform an application action.
describe('Portal hosted application HTTP traffic', () => {
  let portal
  let port
  let home
  let childUI
  let calls = 0
  const childAPI = createServer((req, res) => {
    calls++
    const chunks = []
    req.on('data', chunk => chunks.push(chunk))
    req.on('end', () => {
      res.setHeader('content-type', 'application/json')
      if (req.url === library + '/AwaitChange') return slowReply(res, 10200)
      res.end(JSON.stringify({ url: req.url, headers: req.headers, bytes: Buffer.concat(chunks).toString('base64') }))
    })
  })
  const catalog = createServer((req, res) => {
    res.setHeader('content-type', 'application/json')
    if (req.url === act) return slowReply(res, 15200)
    if (req.url !== '/api/v1/applications/vrooli-onboarding/proxy-target') return res.writeHead(404).end()
    res.end(JSON.stringify({
      id: 'vrooli-onboarding',
      port_mappings: { UI_PORT: childUI.address().port, API_PORT: childAPI.address().port },
    }))
  })

  beforeAll(async () => {
    home = mkdtempSync(join(tmpdir(), 'portal-http-'))
    const apiPort = await listen(childAPI)
    childUI = createServer(createScenarioServer({
      uiPort: 1, apiPort, serviceName: 'vrooli-onboarding', distDir: home, experienceTelemetry: false,
    }))
    await listen(childUI)
    const catalogPort = await listen(catalog)
    const probe = createServer()
    port = await listen(probe)
    await new Promise(resolve => probe.close(resolve))
    portal = spawn(process.execPath, ['server.js'], {
      env: { HOME: home, NODE_ENV: 'test', UI_BIND_ADDRESS: local, UI_PORT: String(port), API_PORT: String(catalogPort) },
      stdio: ['ignore', 'pipe', 'inherit'],
    })
    await new Promise((resolve, reject) => {
      portal.once('error', reject)
      portal.once('exit', code => reject(new Error(`Portal exited during startup (${code})`)))
      portal.stdout.on('data', data => { if (String(data).includes('Portal UI listening')) resolve() })
    })
  }, 15000)

  afterAll(async () => {
    if (portal?.exitCode === null && !portal.signalCode) {
      const exited = once(portal, 'exit')
      portal.kill('SIGTERM')
      await exited
    }
    for (const server of [catalog, childUI, childAPI]) {
      if (!server?.listening) continue
      server.closeAllConnections()
      await new Promise(resolve => server.close(resolve))
    }
    if (home) rmSync(home, { recursive: true, force: true })
  })

  function post(path, data, headers = {}, timeout = 2500) {
    return new Promise((resolve, reject) => {
      const req = request({
        hostname: local, port, path, method: 'POST', agent: false,
        headers: { 'content-type': 'application/json', 'connect-protocol-version': '1', ...headers },
      }, res => {
        const chunks = []
        res.on('error', reject)
        res.on('data', chunk => chunks.push(chunk))
        res.on('end', () => resolve({ status: res.statusCode, text: Buffer.concat(chunks).toString() }))
      })
      req.on('error', reject)
      req.setTimeout(timeout, () => req.destroy(new Error(`No response for ${path}`)))
      if (typeof data === 'function') data(req)
      else req.end(data)
    })
  }

  const binary = Buffer.from([0, 255, 128, 13, 10, 0, 128, 255])
  const form = Buffer.concat([
    Buffer.from('--upload\r\nContent-Disposition: form-data; name="file"; filename="data.bin"\r\n\r\n'),
    binary, Buffer.from('\r\n--upload--\r\n'),
  ])
  const json = Buffer.from('{\n  "name": "東京 café 🚀"\n}\n')

  it.each([
    ['/api/upload?revision=2', 'multipart/form-data; boundary=upload', form],
    [library + '/Read', 'application/proto', binary],
    [library + '/Read', 'application/json', json],
    [library + '/Read', 'application/json', gzipSync(json), 'gzip'],
  ])('delivers %s as %s byte for byte', async (path, type, data, encoding) => {
    const result = await post(hosted + path, data, {
      'content-type': type, 'content-length': String(data.length),
      ...(encoding && { 'content-encoding': encoding }),
    })
    expect(result.status).toBe(200)
    const received = JSON.parse(result.text)
    expect(received.url).toBe(path)
    expect(Buffer.from(received.bytes, 'base64')).toEqual(data)
    expect(received.headers['content-type']).toBe(type)
    expect(received.headers['content-encoding']).toBe(encoding)
    expect(received.headers['content-length']).toBe(String(data.length))
    expect(received.headers['x-forwarded-for']).toBe(local)
  })

  it('streams before upload completion and preserves the tunnel caller over both hops', async () => {
    let first
    const path = library + '/Watch'
    const result = await post(hosted + path, upload => {
      childAPI.once('request', req => req.once('data', chunk => {
        first = chunk
        upload.end(binary)
      }))
      upload.write(binary)
    }, {
      host: 'portal.example.org', origin: 'https://portal.example.org', 'sec-fetch-site': 'same-origin',
      'content-type': 'application/connect+proto', 'x-request-id': 'portal-watch-01',
      'x-forwarded-for': '203.0.113.9', 'cf-connecting-ip': '203.0.113.9',
      'cf-access-jwt-assertion': 'fixture-only',
    })
    expect(result.status).toBe(200)
    expect(first).toEqual(binary)
    const received = JSON.parse(result.text)
    expect(Buffer.from(received.bytes, 'base64')).toEqual(Buffer.concat([binary, binary]))
    expect(received.headers).toMatchObject({
      'content-type': 'application/connect+proto', 'transfer-encoding': 'chunked', 'connect-protocol-version': '1',
      'x-forwarded-host': 'portal.example.org', 'x-forwarded-for': '203.0.113.9', 'x-request-id': 'portal-watch-01',
      'cf-connecting-ip': '203.0.113.9', 'cf-access-jwt-assertion': 'fixture-only',
    })
    expect(received.headers['content-length']).toBeUndefined()
    expect(received.headers.origin).toBeUndefined()
    expect(received.headers['sec-fetch-site']).toBeUndefined()
  })

  it('applies the browser policy before relaying an upload', async () => {
    const before = calls
    const result = await post(hosted + '/api/upload', form, {
      origin: 'https://other.example.org', 'sec-fetch-site': 'cross-site', 'content-type': 'multipart/form-data; boundary=upload',
    })
    expect(result.status).toBe(403)
    expect(calls).toBe(before)
  })

  it('allows a ten-second library wait and a lifecycle operation longer than the ordinary timeout', async () => {
    const [libraryResult, lifecycleResult] = await Promise.all([
      post(hosted + library + '/AwaitChange', '{"waitSeconds":10}', {}, 20000),
      post(act, '{}', {}, 20000),
    ])
    expect([libraryResult.status, lifecycleResult.status]).toEqual([200, 200])
  }, 25000)
})
