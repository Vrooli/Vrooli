import { createServer, get, type IncomingHttpHeaders, type OutgoingHttpHeaders, type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import express, { type Express } from 'express'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { createFramePolicy, type FramePolicyOptions } from '../../server/frame-policy.js'
import { withoutAddressFrameRule } from '../../server/frame-rule.js'
import { createScenarioServer } from '../../server/template.js'
import { createScenarioProxyHost } from '../../server/host.js'

const servers: Server[] = []
let dir: string
beforeEach(() => { dir = fs.mkdtempSync(path.join(os.tmpdir(), 'frame-policy-')) })
afterEach(async () => {
  for (const server of servers.splice(0)) {
    server.closeAllConnections()
    await new Promise((resolve) => server.close(resolve))
  }
  fs.rmSync(dir, { recursive: true, force: true })
})
async function serve(app: Express | Server): Promise<number> {
  const server = typeof app === 'function' ? createServer(app) : app
  servers.push(server)
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  return (server.address() as AddressInfo).port
}
function read(port: number, pathname = '/', headers: OutgoingHttpHeaders = {}): Promise<{ status: number; headers: IncomingHttpHeaders }> {
  return new Promise((resolve, reject) => {
    get({ hostname: '127.0.0.1', port, path: pathname, headers }, (res) => { res.resume(); res.on('end', () => resolve({ status: res.statusCode!, headers: res.headers })) }).on('error', reject)
  })
}
const ports: Record<string, string> = { portal: '24965', 'device-control': '30100' }
const resolvePort = (name: string) => ports[name] ?? null

function pageWith(options: FramePolicyOptions, route: (app: Express) => void = (app) => { app.get('/', (_req, res) => { res.type('html').send('<p>page</p>') }) }) {
  const app = express()
  app.use(createFramePolicy({ resolvePort, ...options }))
  route(app)
  return serve(app)
}
const rule = async (port: number, host: string) => (await read(port, '/', { host })).headers['content-security-policy']

describe('who may show a page in a frame', () => {
  it('admits the page itself and Portal at the address this browser uses', async () => {
    const port = await pageWith({})
    expect(await rule(port, 'localhost:4000')).toBe("frame-ancestors 'self' http://localhost:24965 https://localhost:24965 http://127.0.0.1:24965 https://127.0.0.1:24965")
    expect(await rule(port, '192.168.1.5:4000')).toBe("frame-ancestors 'self' http://192.168.1.5:24965 https://192.168.1.5:24965")
    expect(await rule(port, 'sample.example.com')).toBe("frame-ancestors 'self' https://portal.example.com")
    expect((await read(port)).headers['x-frame-options']).toBe('SAMEORIGIN')
  })

  it('admits only itself while Portal is not running', async () => {
    expect(await rule(await pageWith({ resolvePort: () => null }), 'localhost')).toBe("frame-ancestors 'self'")
  })

  it('admits declared scenarios and origins', async () => {
    const port = await pageWith({ framedBy: ['device-control', 'https://partner.example'] })
    expect(await rule(port, 'sample.example.com')).toBe("frame-ancestors 'self' https://partner.example https://portal.example.com https://device-control.example.com")
  })

  it.each(['*', 'https://*.example.com', 'http:', 'https://a.example/path'])('refuses %s as a declaration', (entry) => {
    expect(() => createFramePolicy({ serviceName: 'sample', framedBy: [entry] })).toThrow('framedBy')
  })

  it('never copies a crafted Host into the policy', async () => {
    expect(await rule(await pageWith({}), "x.a;script-src'*'.example.com")).toBe("frame-ancestors 'self'")
  })
})

describe('pages with rules of their own', () => {
  it.each([
    ["default-src 'self'; frame-ancestors 'none'", {}],
    [undefined, { 'X-Frame-Options': 'DENY' }],
  ])('leaves a stated frame rule as it is (%s)', async (policy, extra) => {
    const port = await pageWith({}, (app) => app.get('/', (_req, res) => {
      res.writeHead(200, { 'Content-Type': 'text/html', ...(policy ? { 'Content-Security-Policy': policy } : {}), ...extra })
      res.end('x')
    }))
    const { headers } = await read(port)
    expect(headers['content-security-policy']).toBe(policy)
    expect(headers['x-frame-options']).toBe((extra as Record<string, string>)['X-Frame-Options'])
  })

  it('adds the rule beside a policy that says nothing about frames', async () => {
    const port = await pageWith({ resolvePort: () => null }, (app) => app.get('/', (_req, res) => {
      res.setHeader('Content-Security-Policy', "script-src 'self'")
      res.type('html').send('x')
    }))
    expect((await read(port)).headers['content-security-policy']).toBe("script-src 'self', frame-ancestors 'self'")
  })

  it('leaves data and files alone', async () => {
    const port = await pageWith({}, (app) => app.get('/', (_req, res) => { res.json({}) }))
    expect((await read(port)).headers['content-security-policy']).toBeUndefined()
  })

  it('drops only the part of an upstream rule that names addresses', () => {
    expect(withoutAddressFrameRule({ 'x-frame-options': 'SAMEORIGIN', 'content-security-policy': "script-src 'self'; frame-ancestors 'self' http:, frame-ancestors 'self'" }))
      .toEqual({ 'content-security-policy': "script-src 'self'" })
    const refusal = { 'x-frame-options': 'DENY', 'content-security-policy': "frame-ancestors 'none'" }
    expect(withoutAddressFrameRule(refusal)).toEqual(refusal)
  })
})

describe('scenario servers', () => {
  const scenario = (extra: object = {}) => {
    fs.writeFileSync(path.join(dir, 'index.html'), '<html><head></head><body></body></html>')
    return createScenarioServer({ uiPort: 1, apiPort: 2, distDir: dir, serviceName: 'sample', disableLifecycleGuard: true, ...extra })
  }

  it('protects the first page, every route, and a page the browser already holds', async () => {
    const port = await serve(scenario())
    const first = await read(port, '/', { accept: 'text/html' })
    expect(first.headers['content-security-policy']).toMatch(/^frame-ancestors 'self'/)
    expect((await read(port, '/some/route')).headers['content-security-policy']).toMatch(/^frame-ancestors 'self'/)
    const again = await read(port, '/', { accept: 'text/html', 'if-none-match': String(first.headers.etag) })
    expect(again.status).toBe(304)
    expect(again.headers['content-security-policy']).toMatch(/^frame-ancestors 'self'/)
  })

  it('answers for its own address when it hosts another scenario', async () => {
    const inner = await serve(scenario({ framedBy: ['https://inner-only.example'] }))
    const host = createScenarioProxyHost({ hostScenario: 'host', fetchAppMetadata: async () => ({ id: 'inner', port_mappings: { UI_PORT: inner } }) })
    const outer = await serve(scenario({ framedBy: ['https://outer.example'], setupRoutes: (app: Express) => app.use(host.router) }))
    const { headers } = await read(outer, '/apps/inner/proxy/', { accept: 'text/html' })
    expect(headers['content-security-policy']).toContain('https://outer.example')
    expect(headers['content-security-policy']).not.toContain('inner-only')
  })
})
