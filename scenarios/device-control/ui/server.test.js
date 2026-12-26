import { afterEach, expect, it, vi } from 'vitest'
import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'

vi.mock('@vrooli/api-base/server', () => ({
  startScenarioServer: vi.fn(),
  proxyToApi: vi.fn(),
}))

afterEach(() => { vi.unstubAllEnvs() })

it('serves Live controls and the local example without an injected interaction collector', async () => {
  vi.stubEnv('UI_PORT', '23456')
  vi.stubEnv('API_PORT', '19456')
  await import('./server.js')
  expect(startScenarioServer).toHaveBeenCalledWith(expect.objectContaining({
    serviceName: 'device-control',
    experienceTelemetry: false,
  }))
})

it('preserves the desktop consent window and never trusts an offered proxy address', async () => {
  vi.stubEnv('UI_PORT', '23456')
  vi.stubEnv('API_PORT', '19456')
  await import('./server.js')
  const app = { all: vi.fn(), post: vi.fn() }
  startScenarioServer.mock.calls[0][0].setupBeforeProxy(app)
  const [paths, forward] = app.all.mock.calls[0]
  const path = '/api/v1/surfaces/host-desktop/share'
  expect(paths).toEqual(expect.arrayContaining([
    '/api/v1/surfaces',
      '/api/v1/surfaces/chrome',
    '/api/v1/surfaces/desktop/setup',
    '/api/v1/surfaces/host-desktop',
    '/api/v1/surfaces/host-desktop/claim',
    '/api/v1/surfaces/host-desktop/take-control',
    '/api/v1/surfaces/host-desktop/frame-stream',
    path,
  ]))
  proxyToApi.mockResolvedValue(undefined)
  for (const [remoteAddress, headers, peer] of [
    ['::ffff:127.0.0.1', {}, '::ffff:127.0.0.1'],
    ['192.0.2.1', {}, '192.0.2.1'],
    ['192.0.2.1', { 'x-forwarded-for': '127.0.0.1' }, 'unknown'],
    ['127.0.0.1', { 'x-forwarded-host': 'localhost' }, 'unknown'],
    ['127.0.0.1', { 'x-forwarded-proto': 'https' }, 'unknown'],
  ]) {
    const req = { originalUrl: path, headers, socket: { remoteAddress } }
    const res = {}
    forward(req, res, vi.fn())
    expect(proxyToApi).toHaveBeenLastCalledWith(req, res, path, {
      apiPort: '19456', timeout: 50_000, headers: { 'x-forwarded-for': peer },
    })
  }
})

it('extends only the two run requests and delegates cancellation to the standard proxy', async () => {
  vi.stubEnv('UI_PORT', '23456')
  vi.stubEnv('API_PORT', '19456')
  await import('./server.js')
  const app = { all: vi.fn(), post: vi.fn() }
  startScenarioServer.mock.calls[0][0].setupBeforeProxy(app)
  const runs = new Map(app.post.mock.calls)
  expect(runs.size).toBe(2)
  proxyToApi.mockResolvedValue(undefined)
  for (const [path, timeout] of [
    ['/api/v1/workbench/releases/:id/run', 150_000],
    ['/api/v1/workbench/programs/:id/run', 360_000],
  ]) {
    const req = { originalUrl: path.replace(':id', 'fixture') }
    const res = {}
    runs.get(path)(req, res, vi.fn())
    expect(proxyToApi).toHaveBeenLastCalledWith(req, res, req.originalUrl, { apiPort: '19456', timeout })
  }
})

it('proxies the public benchmark playground through the UI origin', async () => {
  vi.stubEnv('UI_PORT', '23456')
  vi.stubEnv('API_PORT', '19456')
  await import('./server.js')
  const app = { use: vi.fn() }
  startScenarioServer.mock.calls[0][0].setupRoutes(app)
  const handler = app.use.mock.calls[0][0]
  proxyToApi.mockResolvedValue(undefined)
  for (const path of ['/benchmarks/playground', '/benchmarks/playground/2048']) {
    const req = { path, originalUrl: path, url: path }
    const next = vi.fn()
    handler(req, {}, next)
    expect(proxyToApi).toHaveBeenLastCalledWith(req, {}, path, { apiPort: '19456' })
    expect(next).not.toHaveBeenCalled()
  }
  const next = vi.fn()
  handler({ path: '/api/v1/health', originalUrl: '/api/v1/health', url: '/api/v1/health' }, {}, next)
  expect(next).toHaveBeenCalledOnce()
})
