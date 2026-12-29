// @vitest-environment node
import { createServer, request, type IncomingHttpHeaders, type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import { gzipSync } from 'node:zlib'
import express from 'express'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { createScenarioProxyHost } from '../../server/host.js'
import { resetProxyAgentsForTesting } from '../../server/agent.js'
import { createProxyMiddleware } from '../../server/proxy.js'

async function listen(server: Server) {
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve))
  return (server.address() as AddressInfo).port
}

describe('HTTP forwarding after Express parsers', () => {
  let port: number
  let calls = 0
  const api = createServer((req, res) => {
    calls++
    const chunks: Buffer[] = []
    req.on('data', chunk => chunks.push(chunk))
    req.on('end', () => {
      res.setHeader('Content-Type', 'application/json')
      res.end(JSON.stringify({ headers: req.headers, bytes: Buffer.concat(chunks).toString('base64') }))
    })
  })
  const app = express()
  const front = createServer(app)
  let host: ReturnType<typeof createScenarioProxyHost>

  beforeAll(async () => {
    const apiPort = await listen(api)
    app.use(express.json({ type: ['application/json', 'application/*+json'], strict: false }))
    app.use(express.raw({ type: 'application/octet-stream' }))
    app.use(express.text())
    app.use(express.urlencoded({ extended: false }))
    app.use('/api', createProxyMiddleware({ apiPort, timeout: 600 }))
    host = createScenarioProxyHost({
      hostScenario: 'outer',
      timeoutMs: 600,
      fetchAppMetadata: async () => ({ id: 'child', port_mappings: { UI_PORT: apiPort } }),
    })
    app.use(host.router)
    port = await listen(front)
  })

  afterAll(async () => {
    host?.destroy()
    resetProxyAgentsForTesting()
    for (const server of [front, api]) {
      server.closeAllConnections()
      await new Promise<void>(resolve => server.close(() => resolve()))
    }
  })

  function post(path: string, body: Buffer, headers: Record<string, string>) {
    return new Promise<{ status: number; body: { bytes: string; headers: IncomingHttpHeaders; code?: string } }>((resolve, reject) => {
      const req = request({ host: '127.0.0.1', port, method: 'POST', path, headers, agent: false }, async (res) => {
        try {
          let text = ''
          for await (const chunk of res) text += chunk
          resolve({ status: res.statusCode!, body: JSON.parse(text) })
        } catch (error) { reject(error) }
      })
      req.on('error', reject)
      req.setTimeout(2000, () => req.destroy(new Error('Proxy did not complete the request')))
      req.end(body)
    })
  }

  const binary = Buffer.from([255, 0, 13, 10, 128, 42])
  const multipart = Buffer.concat([Buffer.from('--part\r\nContent-Disposition: form-data; name="file"\r\n\r\n'), binary, Buffer.from('\r\n--part--\r\n')])
  const json = Buffer.from('{ "name" : "東京 café 🚀" }\n')
  const compact = Buffer.from('{"name":"東京 café 🚀"}')

  it.each([
    ['multipart/form-data; boundary=part', multipart, multipart],
    ['application/connect+proto', binary, binary],
    ['application/octet-stream', binary, binary],
    ['application/json', json, compact],
    ['application/problem+json', json, compact],
    ['application/json', Buffer.from(' "東京" '), Buffer.from('"東京"')],
    ['text/plain; charset=iso-8859-1', Buffer.from('café', 'latin1'), Buffer.from('café')],
    ['application/json', Buffer.alloc(0), Buffer.alloc(0)],
  ] as const)('sends the bytes and length of %s through a host router', async (type, input, expected) => {
    const { status, body } = await post('/apps/child/proxy/api/save', input, {
      'content-type': type, 'content-length': String(input.byteLength),
    })
    expect(status).toBe(200)
    expect(Buffer.from(body.bytes, 'base64')).toEqual(expected)
    expect(body.headers['content-length']).toBe(String(expected.byteLength))
    expect(body.headers['transfer-encoding']).toBeUndefined()
    if (type.startsWith('multipart/')) expect(body.headers['content-type']).toBe(type)
    if (type.startsWith('text/')) expect(body.headers['content-type']).toBe('text/plain; charset=utf-8')
  })

  it('reframes decompressed chunked JSON without losing Connect metadata', async () => {
    const { status, body } = await post('/api/save', gzipSync(json), {
      'content-type': 'application/json', 'content-encoding': 'gzip', 'transfer-encoding': 'chunked',
      'connect-protocol-version': '1', 'x-request-id': 'save-123',
    })
    expect(status).toBe(200)
    expect(Buffer.from(body.bytes, 'base64')).toEqual(compact)
    expect(body.headers).toMatchObject({
      'content-length': String(compact.byteLength), 'connect-protocol-version': '1', 'x-request-id': 'save-123',
    })
    expect(body.headers['content-encoding']).toBeUndefined()
    expect(body.headers['transfer-encoding']).toBeUndefined()
  })

  it('rejects an unavailable representation before contacting the owner', async () => {
    const before = calls
    const { status, body } = await post('/api/save', Buffer.from('name=Hello'), { 'content-type': 'application/x-www-form-urlencoded' })
    expect(status).toBe(400)
    expect(body.code).toBe('invalid_request')
    expect(calls).toBe(before)
  })
})
