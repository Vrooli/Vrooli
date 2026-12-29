// @vitest-environment node
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { EventEmitter, once } from 'node:events'
import { createServer, request, type IncomingMessage, type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import express from 'express'
import { mockRequest, mockResponse } from '../helpers/mock-request.js'
import { resetProxyAgentsForTesting } from '../../server/agent.js'
import { createProxyMiddleware, proxyToApi, proxyWebSocketUpgrade } from '../../server/proxy.js'

afterEach(() => { vi.restoreAllMocks() })

describe('invalid proxy configuration', () => {
  it.each(['invalid', undefined, '99999', '0'])('refuses the HTTP port %s with a correlated failure', async (port) => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    const { res, getResult } = mockResponse()
    await proxyToApi(mockRequest({ method: 'GET' }), res, '/test', { apiPort: port! })
    const result = getResult()
    expect(result.status).toBe(502)
    expect(result.json).toMatchObject({ code: 'upstream_failed', category: 'dependency', retry: false })
    expect(result.json.details).toContain('Invalid API_PORT')
    expect(JSON.parse(log.mock.calls[0]![0])).toMatchObject({
      request_id: result.headers['x-request-id'], error_code: 'upstream_failed', response_status: 502,
    })
  })

  it.each(['invalid', undefined])('answers 502 and logs the cause for WebSocket port %s', (port) => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    const req = { url: '/ws', method: 'GET', headers: {}, httpVersion: '1.1' } as IncomingMessage
    const socket = Object.assign(new EventEmitter(), {
      end: vi.fn(), destroy: vi.fn(), resume: vi.fn(), setTimeout: vi.fn(),
    })
    proxyWebSocketUpgrade(req, socket, Buffer.alloc(0), { apiPort: port! })
    expect(socket.end).toHaveBeenCalledWith(expect.stringMatching(/^HTTP\/1\.1 502 [^]*Invalid API_PORT/))
    expect(JSON.parse(log.mock.calls[0]![0])).toMatchObject({
      event: 'api_failure', operation: 'proxy.websocket_upgrade', error_code: 'upstream_failed',
      cause: `Invalid API_PORT configuration: ${port}`,
    })
    socket.emit('close')
  })
})

const local = '127.0.0.1'
async function listen(server: Server) {
  server.listen(0, local)
  await once(server, 'listening')
  return (server.address() as AddressInfo).port
}

describe('proxyToApi and createProxyMiddleware over HTTP', () => {
  const app = express()
  const front = createServer(app)
  let apiPort: number
  let port: number
  let seen: IncomingMessage
  const api = createServer((req, res) => {
    seen = req
    res.setHeader('content-type', 'application/octet-stream')
    res.setHeader('x-request-id', 'upstream-id')
    req.pipe(res)
  })

  beforeAll(async () => {
    apiPort = await listen(api)
    app.use('/api', createProxyMiddleware({ apiPort, headers: { 'X-Client': 'fixture' } }))
    app.use('/broken', createProxyMiddleware({
      apiPort,
      headers() { throw new Error('header builder failed') },
    }))
    app.use('/relay', (req, res, next) => {
      proxyToApi(req, res, req.url, {
        apiPort: String(apiPort), apiHost: local, crossOriginRelay: true, verbose: true,
        headers: request => ({
          'X-Method': request.method, Host: 'override.example', 'X-Forwarded-Host': 'localhost',
          'X-Request-ID': 'override', 'Content-Length': '1000', 'Transfer-Encoding': 'chunked',
          Origin: 'https://override.example',
        }),
      }).catch(next)
    })
    port = await listen(front)
  })

  afterAll(async () => {
    resetProxyAgentsForTesting()
    for (const server of [front, api]) {
      server.closeAllConnections()
      await new Promise<void>(resolve => server.close(() => resolve()))
    }
  })

  async function send(method: string, path: string, headers: Record<string, string> = {}, body?: Buffer) {
    const req = request({ host: local, port, method, path, headers, agent: false })
    req.setTimeout(2500, () => req.destroy(new Error('HTTP proxy did not finish')))
    const answer = once(req, 'response')
    req.end(body)
    const [response] = await answer as [IncomingMessage]
    const chunks: Buffer[] = []
    for await (const chunk of response) chunks.push(chunk)
    return { status: response.statusCode, headers: response.headers, body: Buffer.concat(chunks) }
  }

  it.each(['HEAD', 'GET', 'OPTIONS', 'POST', 'PUT', 'PATCH', 'DELETE'])('preserves %s, its encoded path and bytes', async method => {
    const data = ['GET', 'HEAD', 'OPTIONS'].includes(method) ? Buffer.alloc(0) : Buffer.from('<item>☃</item>')
    const path = '/api/v1/a%20b?q=x%2Fy&view=latest'
    const result = await send(method, path, { 'content-type': 'application/xml', 'content-length': String(data.length) }, data)
    expect(result.status).toBe(200)
    expect(seen.method).toBe(method)
    expect(seen.url).toBe(path)
    expect(seen.headers).toMatchObject({
      host: `${local}:${apiPort}`, 'content-type': 'application/xml', 'x-client': 'fixture', accept: 'application/json',
    })
    expect(result.body).toEqual(data)
  })

  it('keeps the browser context on the own API and filters hop-by-hop headers', async () => {
    const browser = { origin: 'https://pages.example', 'sec-fetch-site': 'same-origin' }
    await send('GET', '/api/look', {
      ...browser, 'x-custom': 'kept', 'proxy-authorization': 'fixture', 'proxy-connection': 'close', te: 'trailers',
    })
    expect(seen.headers).toMatchObject({ ...browser, 'x-custom': 'kept' })
    for (const key of ['proxy-authorization', 'proxy-connection', 'te']) expect(seen.headers[key]).toBeUndefined()
  })

  it('keeps the routed authority, byte length and request ID across mixed-case relay overrides', async () => {
    const log = vi.spyOn(console, 'log').mockImplementation(() => {})
    const body = Buffer.from([0, 255, 128])
    const result = await send('POST', '/relay/upload', {
      host: 'pages.example', origin: 'https://pages.example', 'sec-fetch-site': 'same-origin',
      'x-request-id': 'upload-001', 'content-length': String(body.length),
    }, body)
    expect(result.body).toEqual(body)
    expect(result.headers['x-request-id']).toBe('upload-001')
    expect(seen.headers).toMatchObject({
      host: `${local}:${apiPort}`, 'x-forwarded-host': 'pages.example', 'content-length': '3',
      'x-request-id': 'upload-001', 'x-method': 'POST',
    })
    for (const key of ['origin', 'sec-fetch-site', 'transfer-encoding']) expect(seen.headers[key]).toBeUndefined()
    expect(log).toHaveBeenCalledWith(expect.stringContaining('[proxy] POST /upload'))
  })

  it('answers a header builder failure without sending the request or exposing the exception', async () => {
    const before = seen
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    const result = await send('GET', '/broken')
    expect(result.status).toBe(500)
    expect(JSON.parse(result.body.toString())).toMatchObject({ code: 'internal_error', retry: false })
    expect(result.body.toString()).not.toContain('header builder failed')
    expect(seen).toBe(before)
    expect(log).toHaveBeenCalledTimes(1)
  })
})
