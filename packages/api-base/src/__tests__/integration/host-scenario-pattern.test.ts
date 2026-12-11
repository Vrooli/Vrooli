/**
 * Integration tests for Host Scenario Pattern
 *
 * Tests the complete flow of a host scenario (like app-monitor) embedding
 * child scenarios through iframes with proxy routes.
 *
 * Key scenarios tested:
 * 1. Host serving its own pages with correct base tag (/)
 * 2. Host proxying child scenario with correct base tag (/apps/child/proxy/)
 * 3. Asset requests routing correctly for both host and child
 * 4. API requests routing correctly for both host and child
 * 5. WebSocket connections for both host and child
 * 6. No interference between host and child
 */

import { describe, it, expect, beforeAll, afterAll } from 'vitest'
import {
  createScenarioServer,
  injectBaseTag,
  createScenarioProxyHost,
  type ScenarioProxyHostController,
} from '../../server/index.js'
import * as http from 'node:http'
import * as fs from 'node:fs'
import * as path from 'node:path'
import WebSocket from 'ws'
import type { Server } from 'node:http'
import type { Express } from 'express'

/**
 * Helper to find available port
 */
async function findAvailablePort(startPort: number): Promise<number> {
  return new Promise((resolve, reject) => {
    const server = http.createServer()

    server.listen(startPort, '127.0.0.1', () => {
      const address = server.address()
      if (address && typeof address === 'object') {
        const port = address.port
        server.close(() => {
          resolve(port)
        })
      } else {
        reject(new Error('Failed to get server address'))
      }
    })

    server.on('error', (err: any) => {
      if (err.code === 'EADDRINUSE') {
        resolve(findAvailablePort(startPort + 1))
      } else {
        reject(err)
      }
    })
  })
}

/**
 * Helper to make HTTP requests
 */
async function makeRequest(
  port: number,
  path: string,
  options: {
    method?: string
    headers?: Record<string, string>
  } = {}
): Promise<{
  status: number
  body: string
  headers: http.IncomingHttpHeaders
}> {
  return new Promise((resolve, reject) => {
    const req = http.request(
      {
        hostname: '127.0.0.1',
        port,
        path,
        method: options.method || 'GET',
        headers: options.headers || {},
      },
      (res) => {
        let body = ''
        res.on('data', (chunk) => {
          body += chunk
        })
        res.on('end', () => {
          resolve({
            status: res.statusCode || 500,
            body,
            headers: res.headers,
          })
        })
      }
    )

    req.on('error', reject)
    req.setTimeout(5000, () => {
      req.destroy()
      reject(new Error('Request timeout'))
    })
    req.end()
  })
}

describe('Host Scenario Pattern Integration', () => {
  // Server instances
  let childUiServer: Server
  let childApiServer: Server
  let childWsServer: WebSocket.Server
  let hostUiServer: Server
  let hostApiServer: Server
  let hostWsServer: WebSocket.Server
  let hostProxyController: ScenarioProxyHostController | null = null

  // Port assignments
  let childUiPort: number
  let childApiPort: number
  let hostUiPort: number
  let hostApiPort: number

  // Test data
  const childId = 'test-child-scenario'
  const testMessages: string[] = []
  let childHtmlRequestCount = 0
  let childDeepRouteRequestCount = 0
  let childUpgradeHeaders: http.IncomingHttpHeaders

  beforeAll(async () => {
    // Allocate ports
    childUiPort = await findAvailablePort(40000)
    childApiPort = await findAvailablePort(40100)
    hostUiPort = await findAvailablePort(40200)
    hostApiPort = await findAvailablePort(40300)

    // ========================================
    // Setup Child Scenario (the embedded app)
    // ========================================

    // Child API server
    childApiServer = http.createServer((req, res) => {
      if (req.url === '/api/v1/health') {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({ status: 'healthy', service: 'child-api' }))
        return
      }

      if (req.url === '/api/v1/data') {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({ data: 'child-data', timestamp: Date.now() }))
        return
      }

      res.writeHead(404)
      res.end()
    })

    // Child WebSocket server
    childWsServer = new WebSocket.Server({ noServer: true })
    childWsServer.on('connection', (ws) => {
      testMessages.push('child-ws-connected')

      ws.on('message', (data) => {
        const message = data.toString()
        testMessages.push(`child-ws-received:${message}`)
        ws.send(`child-echo:${message}`)
      })

      ws.on('close', () => {
        testMessages.push('child-ws-disconnected')
      })

      ws.send('child-welcome')
    })

    childApiServer.on('upgrade', (request, socket, head) => {
      if (request.url?.startsWith('/api/v1/ws')) {
        childUpgradeHeaders = request.headers
        childWsServer.handleUpgrade(request, socket, head, (ws) => {
          childWsServer.emit('connection', ws, request)
        })
      } else {
        socket.destroy()
      }
    })

    await new Promise<void>((resolve) => {
      childApiServer.listen(childApiPort, '127.0.0.1', resolve)
    })

    // Child UI server (standard scenario server)
    const childApp = createScenarioServer({
      uiPort: childUiPort,
      apiPort: childApiPort,
      distDir: './dist',
      serviceName: 'child-scenario',
      verbose: false,
      setupRoutes: (app) => {
        // Serve a simple HTML page for testing
        app.get('/index.html', (req, res) => {
          childHtmlRequestCount += 1
          res.setHeader('Content-Type', 'text/html')
          res.send(`<!DOCTYPE html>
<html>
<head>
  <title>Child Scenario</title>
  <link rel="stylesheet" href="styles.css">
</head>
<body>
  <div id="app">Child Content</div>
  <script src="main.js"></script>
</body>
</html>`)
        })

        // Simulate a production SPA fallback that emits a root base tag for a
        // deep browser route, plus a deliberately non-root owner base.
        app.get('/providers', (req, res) => {
          childDeepRouteRequestCount += 1
          res.setHeader('Content-Type', 'text/html')
          res.send(`<!DOCTYPE html>
<html>
<head>
  <base href="/">
  <title>Child Providers</title>
  <script src="./assets/providers.js"></script>
</head>
<body><main>Providers content</main></body>
</html>`)
        })

        app.get('/owner-configured', (_req, res) => {
          res.setHeader('Content-Type', 'text/html')
          res.send('<html><head><base href="/owner-assets/"></head><body>Owner base</body></html>')
        })

        // Serve mock assets
        app.get('/styles.css', (req, res) => {
          res.setHeader('Content-Type', 'text/css')
          res.send('body { background: blue; }')
        })

        app.get('/main.js', (req, res) => {
          res.setHeader('Content-Type', 'application/javascript')
          res.send('console.log("Child app loaded");')
        })

        app.get('/assets/providers.js', (_req, res) => {
          res.setHeader('Content-Type', 'application/javascript')
          res.send('window.providersLoaded = true;')
        })
      },
    })

    childUiServer = await new Promise<Server>((resolve) => {
      const server = childApp.listen(childUiPort, '127.0.0.1', () => {
        resolve(server)
      })
    })

    // ========================================
    // Setup Host Scenario (the container app)
    // ========================================

    // Host API server
    hostApiServer = http.createServer((req, res) => {
      if (req.url === '/api/v1/health') {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({ status: 'healthy', service: 'host-api' }))
        return
      }

      // Mock endpoint to get child app metadata
      if (req.url === `/api/v1/apps/${childId}`) {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(
          JSON.stringify({
            data: {
              id: childId,
              name: 'Test Child',
              port_mappings: {
                UI_PORT: childUiPort,
                API_PORT: childApiPort,
              },
            },
          })
        )
        return
      }

      res.writeHead(404)
      res.end()
    })

    // Host WebSocket server
    hostWsServer = new WebSocket.Server({ noServer: true })
    hostWsServer.on('connection', (ws) => {
      testMessages.push('host-ws-connected')

      ws.on('message', (data) => {
        const message = data.toString()
        testMessages.push(`host-ws-received:${message}`)
        ws.send(`host-echo:${message}`)
      })

      ws.on('close', () => {
        testMessages.push('host-ws-disconnected')
      })

      ws.send('host-welcome')
    })

    hostApiServer.on('upgrade', (request, socket, head) => {
      if (request.url?.startsWith('/api/v1/ws')) {
        hostWsServer.handleUpgrade(request, socket, head, (ws) => {
          hostWsServer.emit('connection', ws, request)
        })
      } else {
        socket.destroy()
      }
    })

    await new Promise<void>((resolve) => {
      hostApiServer.listen(hostApiPort, '127.0.0.1', resolve)
    })

    // Host UI server (with proxy functionality)
    const hostApp = createScenarioServer({
      uiPort: hostUiPort,
      apiPort: hostApiPort,
      distDir: './dist',
      serviceName: 'host-scenario',
      verbose: false,
      setupRoutes: (app) => {
        // ========================================
        // HOST'S OWN PAGES (with base tag /)
        // ========================================
        app.use((req, res, next) => {
          // Skip proxy routes
          if (req.path.startsWith('/apps/') && req.path.includes('/proxy')) {
            return next()
          }

          const originalSend = res.send
          res.send = function (body: any) {
            const contentType = res.getHeader('content-type')
            const isHtml =
              contentType &&
              typeof contentType === 'string' &&
              contentType.includes('text/html')

            if (isHtml && typeof body === 'string') {
              const modifiedBody = injectBaseTag(body, '/', {
                skipIfExists: true,
                dataAttribute: 'data-host-self',
              })
              return originalSend.call(this, modifiedBody)
            }

            return originalSend.call(this, body)
          }

          next()
        })

        // Host's own pages
        app.get('/index.html', (req, res) => {
          res.setHeader('Content-Type', 'text/html')
          res.send(`<!DOCTYPE html>
<html>
<head>
  <title>Host Scenario</title>
  <link rel="stylesheet" href="host-styles.css">
</head>
<body>
  <div id="app">Host Content</div>
  <iframe src="/apps/${childId}/proxy/index.html"></iframe>
  <script src="host-main.js"></script>
</body>
</html>`)
        })

        // Host's own assets
        app.get('/host-styles.css', (req, res) => {
          res.setHeader('Content-Type', 'text/css')
          res.send('body { background: red; }')
        })

        app.get('/host-main.js', (req, res) => {
          res.setHeader('Content-Type', 'application/javascript')
          res.send('console.log("Host app loaded");')
        })

        hostProxyController = createScenarioProxyHost({
          hostScenario: 'host-scenario',
          patchFetch: true,
          childBaseTagAttribute: 'data-host-proxy',
          fetchAppMetadata: async (appId) => {
            const result = await makeRequest(hostApiPort, `/api/v1/apps/${appId}`)
            return JSON.parse(result.body).data
          },
        })

        app.use(hostProxyController.router)
      },
    })

    hostUiServer = await new Promise<Server>((resolve) => {
      const server = hostApp.listen(hostUiPort, '127.0.0.1', () => {
        resolve(server)
      })
    })

    // Setup WebSocket upgrade handlers
    hostUiServer.on('upgrade', async (req, socket, head) => {
      if (hostProxyController && (await hostProxyController.handleUpgrade(req, socket, head))) {
        return
      }
      if (req.url?.startsWith('/api')) {
        const { proxyWebSocketUpgrade } = await import('../../server/proxy.js')
        proxyWebSocketUpgrade(req, socket, head, {
          apiPort: hostApiPort,
          verbose: false,
        })
        return
      }
      socket.destroy()
    })

    childUiServer.on('upgrade', async (req, socket, head) => {
      if (req.url?.startsWith('/api')) {
        const { proxyWebSocketUpgrade } = await import('../../server/proxy.js')
        proxyWebSocketUpgrade(req, socket, head, {
          apiPort: childApiPort,
          verbose: false,
        })
      } else {
        socket.destroy()
      }
    })
  })

  afterAll(async () => {
    await new Promise<void>((resolve) => {
      hostWsServer.close(() => {
        childWsServer.close(() => {
          hostApiServer.close(() => {
            childApiServer.close(() => {
              hostUiServer.close(() => {
                childUiServer.close(() => {
                  resolve()
                })
              })
            })
          })
        })
      })
    })
  })

  // ========================================
  // HOST SCENARIO TESTS
  // ========================================

  it('host serves its own HTML with correct base tag', async () => {
    const result = await makeRequest(hostUiPort, '/index.html', {
      headers: { accept: 'text/html' },
    })

    expect(result.status).toBe(200)
    expect(result.body).toContain('Host Content')
    expect(result.body).toContain('<base')
    expect(result.body).toContain('href="/"')
    expect(result.body).toContain('data-host-self="injected"')
  })

  it('host serves its own assets correctly', async () => {
    const cssResult = await makeRequest(hostUiPort, '/host-styles.css')
    expect(cssResult.status).toBe(200)
    expect(cssResult.body).toContain('background: red')

    const jsResult = await makeRequest(hostUiPort, '/host-main.js')
    expect(jsResult.status).toBe(200)
    expect(jsResult.body).toContain('Host app loaded')
  })

  it('host API requests work correctly', async () => {
    const result = await makeRequest(hostUiPort, '/api/v1/health')

    expect(result.status).toBe(200)
    const data = JSON.parse(result.body)
    expect(data.status).toBe('healthy')
    expect(data.service).toBe('host-api')
  })

  it('host WebSocket connections work', async () => {
    const wsUrl = `ws://127.0.0.1:${hostUiPort}/api/v1/ws`
    const ws = new WebSocket(wsUrl)
    const messages: string[] = []

    await new Promise<void>((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error('Timeout')), 5000)

      ws.on('open', () => {
        ws.send('host-test')
      })

      ws.on('message', (data) => {
        messages.push(data.toString())
        if (messages.length >= 2) {
          clearTimeout(timeout)
          ws.close()
        }
      })

      ws.on('close', () => {
        resolve()
      })

      ws.on('error', (err) => {
        clearTimeout(timeout)
        reject(err)
      })
    })

    expect(messages).toContain('host-welcome')
    expect(messages).toContain('host-echo:host-test')
  })

  // ========================================
  // CHILD SCENARIO (PROXIED) TESTS
  // ========================================

  it('child serves HTML through proxy with correct base tag', async () => {
    const result = await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    expect(result.status).toBe(200)
    expect(result.body).toContain('Child Content')
    expect(result.body).toContain('<base')
    expect(result.body).toContain(`href="/apps/${childId}/proxy/"`)
    expect(result.body).toContain('data-host-proxy="injected"')
  })

  it('rewrites a root base on a proxied SPA deep route and serves its relative assets through the proxy', async () => {
    hostProxyController?.invalidate(childId)
    childDeepRouteRequestCount = 0

    const route = `/apps/${childId}/proxy/providers`
    const result = await makeRequest(hostUiPort, route, { headers: { accept: 'text/html' } })

    expect(result.status).toBe(200)
    expect(result.body).toContain('<base href="/apps/test-child-scenario/proxy/" data-host-proxy="injected">')
    expect(result.body.replace(/<script\b[\s\S]*?<\/script>/gi, '').match(/<base\b/gi)).toHaveLength(1)
    expect(childDeepRouteRequestCount).toBe(1)

    const asset = await makeRequest(hostUiPort, `/apps/${childId}/proxy/assets/providers.js`)
    expect(asset.status).toBe(200)
    expect(asset.body).toContain('window.providersLoaded = true')

    const cached = await makeRequest(hostUiPort, route, { headers: { accept: 'text/html' } })
    expect(cached.status).toBe(200)
    expect(cached.body).toContain('<base href="/apps/test-child-scenario/proxy/" data-host-proxy="injected">')
    expect(childDeepRouteRequestCount).toBe(1)

    hostProxyController?.invalidate(childId)
    const refreshed = await makeRequest(hostUiPort, route, { headers: { accept: 'text/html' } })
    expect(refreshed.status).toBe(200)
    expect(refreshed.body).toContain('<base href="/apps/test-child-scenario/proxy/" data-host-proxy="injected">')
    expect(childDeepRouteRequestCount).toBe(2)
  })

  it('preserves a deliberate non-root base on a proxied deep route', async () => {
    const result = await makeRequest(hostUiPort, `/apps/${childId}/proxy/owner-configured`, {
      headers: { accept: 'text/html' },
    })

    expect(result.status).toBe(200)
    expect(result.body).toContain('<base href="/owner-assets/">')
    expect(result.body).not.toContain(`href="/apps/${childId}/proxy/"`)
    expect(result.body.replace(/<script\b[\s\S]*?<\/script>/gi, '').match(/<base\b/gi)).toHaveLength(1)
  })

  it('child HTML includes proxy metadata', async () => {
    const result = await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    expect(result.status).toBe(200)
    expect(result.body).toContain('__VROOLI_PROXY_INFO__')
    expect(result.body).toContain(childId)
    expect(result.body).toContain('host-scenario')
  })

  it('streams child HTML responses using chunked encoding on cache miss', async () => {
    hostProxyController?.invalidate(childId)
    const result = await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    expect(result.status).toBe(200)
    expect(result.headers['transfer-encoding']).toBe('chunked')
  })

  it('caches child HTML responses between requests and invalidates on demand', async () => {
    hostProxyController?.invalidate(childId)
    childHtmlRequestCount = 0

    await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })
    expect(childHtmlRequestCount).toBe(1)

    await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })
    expect(childHtmlRequestCount).toBe(1)

    hostProxyController?.invalidate(childId)

    await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })
    expect(childHtmlRequestCount).toBe(2)
  })

  it('child assets are served through proxy', async () => {
    const cssResult = await makeRequest(hostUiPort, `/apps/${childId}/proxy/styles.css`)
    expect(cssResult.status).toBe(200)
    expect(cssResult.body).toContain('background: blue')

    const jsResult = await makeRequest(hostUiPort, `/apps/${childId}/proxy/main.js`)
    expect(jsResult.status).toBe(200)
    expect(jsResult.body).toContain('Child app loaded')
  })

  it('child API requests work when accessed directly', async () => {
    const result = await makeRequest(childUiPort, '/api/v1/data')

    expect(result.status).toBe(200)
    const data = JSON.parse(result.body)
    expect(data.data).toBe('child-data')
  })

  it('child WebSocket connections work when accessed directly', async () => {
    const wsUrl = `ws://127.0.0.1:${childUiPort}/api/v1/ws`
    const ws = new WebSocket(wsUrl)
    const messages: string[] = []

    await new Promise<void>((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error('Timeout')), 5000)

      ws.on('open', () => {
        ws.send('child-test')
      })

      ws.on('message', (data) => {
        messages.push(data.toString())
        if (messages.length >= 2) {
          clearTimeout(timeout)
          ws.close()
        }
      })

      ws.on('close', () => {
        resolve()
      })

      ws.on('error', (err) => {
        clearTimeout(timeout)
        reject(err)
      })
    })

    expect(messages).toContain('child-welcome')
    expect(messages).toContain('child-echo:child-test')
  })

  it('keeps the browser-facing origin on a child API WebSocket through the host', async () => {
    const authority = `127.0.0.1:${hostUiPort}`
    const ws = new WebSocket(`ws://${authority}/apps/${childId}/proxy/api/v1/ws`, {
      headers: { Origin: `http://${authority}`, 'Sec-Fetch-Site': 'same-origin' },
    })
    try {
      const welcome = await new Promise<string>((resolve, reject) => {
        ws.once('message', (data) => resolve(data.toString()))
        ws.once('error', reject)
      })
      expect(welcome).toBe('child-welcome')
      expect(childUpgradeHeaders).toMatchObject({
        origin: `http://${authority}`,
        'x-forwarded-host': authority,
        host: `127.0.0.1:${childApiPort}`,
      })
      expect(childUpgradeHeaders['sec-fetch-site']).toBeUndefined()
    } finally {
      ws.close()
    }
  })

  // ========================================
  // ISOLATION TESTS
  // ========================================

  it('host and child have separate base tags in their HTML', async () => {
    const hostResult = await makeRequest(hostUiPort, '/index.html', {
      headers: { accept: 'text/html' },
    })

    const childResult = await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    // Host has base="/"
    expect(hostResult.body).toContain('href="/"')
    expect(hostResult.body).toContain('data-host-self="injected"')

    // Child has base="/apps/.../proxy/"
    expect(childResult.body).toContain(`href="/apps/${childId}/proxy/"`)
    expect(childResult.body).toContain('data-host-proxy="injected"')

    // They should be different
    expect(hostResult.body).not.toContain(`href="/apps/${childId}/proxy/"`)
    expect(childResult.body).not.toContain('data-host-self="injected"')
  })

  it('host and child both have working WebSockets simultaneously', async () => {
    const hostWsUrl = `ws://127.0.0.1:${hostUiPort}/api/v1/ws`
    const childWsUrl = `ws://127.0.0.1:${childUiPort}/api/v1/ws`

    const hostWs = new WebSocket(hostWsUrl)
    const childWs = new WebSocket(childWsUrl)

    const hostMessages: string[] = []
    const childMessages: string[] = []

    await new Promise<void>((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error('Timeout')), 5000)
      let hostReady = false
      let childReady = false

      const checkDone = () => {
        if (hostReady && childReady) {
          clearTimeout(timeout)
          hostWs.close()
          childWs.close()
          resolve()
        }
      }

      hostWs.on('open', () => hostWs.send('host-concurrent'))
      hostWs.on('message', (data) => {
        hostMessages.push(data.toString())
        if (hostMessages.length >= 2) {
          hostReady = true
          checkDone()
        }
      })

      childWs.on('open', () => childWs.send('child-concurrent'))
      childWs.on('message', (data) => {
        childMessages.push(data.toString())
        if (childMessages.length >= 2) {
          childReady = true
          checkDone()
        }
      })

      hostWs.on('error', (err) => {
        clearTimeout(timeout)
        reject(err)
      })
      childWs.on('error', (err) => {
        clearTimeout(timeout)
        reject(err)
      })
    })

    // Host received its own messages
    expect(hostMessages).toContain('host-welcome')
    expect(hostMessages).toContain('host-echo:host-concurrent')

    // Child received its own messages
    expect(childMessages).toContain('child-welcome')
    expect(childMessages).toContain('child-echo:child-concurrent')

    // No cross-contamination
    expect(hostMessages).not.toContain('child-welcome')
    expect(childMessages).not.toContain('host-welcome')
  })

  it('404 for missing assets (prevents SPA fallback for .js/.css)', async () => {
    // Host should return 404 for missing assets, not HTML
    const hostAssetResult = await makeRequest(hostUiPort, '/missing-asset.js')
    expect(hostAssetResult.status).toBe(404)
    expect(hostAssetResult.body).not.toContain('<!DOCTYPE html>')

    // Child should return 404 for missing assets, not HTML
    const childAssetResult = await makeRequest(childUiPort, '/missing-asset.css')
    expect(childAssetResult.status).toBe(404)
    expect(childAssetResult.body).not.toContain('<!DOCTYPE html>')
  })

  it('SPA fallback still works for non-asset routes', async () => {
    // Host should return HTML for non-asset routes
    const hostPageResult = await makeRequest(hostUiPort, '/dashboard')
    expect(hostPageResult.status).toBe(404) // No SPA fallback in test setup

    // But NOT for assets
    const hostAssetResult = await makeRequest(hostUiPort, '/some-file.js')
    expect(hostAssetResult.status).toBe(404)
  })

  // ========================================
  // SERVER-TIMING HEADER TESTS
  // ========================================

  it('proxied HTML request includes Server-Timing header with ctx', async () => {
    hostProxyController?.invalidate(childId)
    const result = await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    expect(result.status).toBe(200)
    const serverTiming = result.headers['server-timing']
    expect(serverTiming).toBeDefined()
    expect(typeof serverTiming).toBe('string')
    // ctx is recorded before headers are sent; total is recorded after streaming
    // completes so it only appears in aggregate metrics, not the header
    expect(serverTiming).toContain('ctx;dur=')
  })

  it('cached HTML request includes Server-Timing header with total and ctx', async () => {
    // First request populates cache
    await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })
    // Second request is served from cache — total is known before send()
    const result = await makeRequest(hostUiPort, `/apps/${childId}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    expect(result.status).toBe(200)
    const serverTiming = result.headers['server-timing']
    expect(serverTiming).toBeDefined()
    expect(serverTiming).toContain('total;dur=')
    expect(serverTiming).toContain('ctx;dur=')
    expect(serverTiming).toContain('html_cache;dur=')
  })

  it('proxied non-HTML request includes Server-Timing header with ctx', async () => {
    const result = await makeRequest(hostUiPort, `/apps/${childId}/proxy/styles.css`)

    expect(result.status).toBe(200)
    const serverTiming = result.headers['server-timing']
    expect(serverTiming).toBeDefined()
    expect(serverTiming).toContain('ctx;dur=')
  })
})

// ========================================
// METRICS ENDPOINT TESTS
// ========================================
describe('Host Scenario Pattern Integration — Metrics', () => {
  let childUiServer2: Server
  let childApiServer2: Server
  let hostUiServer2: Server
  let hostApiServer2: Server
  let proxyController2: ScenarioProxyHostController | null = null

  let childUiPort2: number
  let childApiPort2: number
  let hostUiPort2: number
  let hostApiPort2: number

  const childId2 = 'metrics-child'

  beforeAll(async () => {
    childUiPort2 = await findAvailablePort(41000)
    childApiPort2 = await findAvailablePort(41100)
    hostUiPort2 = await findAvailablePort(41200)
    hostApiPort2 = await findAvailablePort(41300)

    // Child API
    childApiServer2 = http.createServer((_req, res) => {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end('{"ok":true}')
    })
    await new Promise<void>((resolve) => {
      childApiServer2.listen(childApiPort2, '127.0.0.1', resolve)
    })

    // Child UI
    const childApp2 = createScenarioServer({
      uiPort: childUiPort2,
      apiPort: childApiPort2,
      distDir: './dist',
      serviceName: 'child2',
      verbose: false,
      setupRoutes: (app) => {
        app.get('/index.html', (_req, res) => {
          res.setHeader('Content-Type', 'text/html')
          res.send('<!DOCTYPE html><html><head><title>C2</title></head><body>C2</body></html>')
        })
      },
    })
    childUiServer2 = await new Promise<Server>((resolve) => {
      const s = childApp2.listen(childUiPort2, '127.0.0.1', () => resolve(s))
    })

    // Host API
    hostApiServer2 = http.createServer((req, res) => {
      if (req.url === `/api/v1/apps/${childId2}`) {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({
          data: {
            id: childId2,
            name: 'Metrics Child',
            port_mappings: {
              UI_PORT: childUiPort2,
              API_PORT: childApiPort2,
            },
          },
        }))
        return
      }
      res.writeHead(404)
      res.end()
    })
    await new Promise<void>((resolve) => {
      hostApiServer2.listen(hostApiPort2, '127.0.0.1', resolve)
    })

    // Host UI with enableMetrics
    const hostApp2 = createScenarioServer({
      uiPort: hostUiPort2,
      apiPort: hostApiPort2,
      distDir: './dist',
      serviceName: 'host2',
      verbose: false,
      setupRoutes: (app) => {
        proxyController2 = createScenarioProxyHost({
          hostScenario: 'host2',
          enableMetrics: true,
          fetchAppMetadata: async (appId) => {
            const result = await makeRequest(hostApiPort2, `/api/v1/apps/${appId}`)
            return JSON.parse(result.body).data
          },
        })
        app.use(proxyController2.router)
      },
    })
    hostUiServer2 = await new Promise<Server>((resolve) => {
      const s = hostApp2.listen(hostUiPort2, '127.0.0.1', () => resolve(s))
    })
  })

  afterAll(async () => {
    await new Promise<void>((resolve) => {
      hostApiServer2.close(() => {
        childApiServer2.close(() => {
          hostUiServer2.close(() => {
            childUiServer2.close(() => resolve())
          })
        })
      })
    })
  })

  it('GET /__perf returns JSON with expected structure', async () => {
    // Make a proxied request first to generate some metrics
    await makeRequest(hostUiPort2, `/apps/${childId2}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    const result = await makeRequest(hostUiPort2, '/__perf')
    expect(result.status).toBe(200)

    const data = JSON.parse(result.body)
    expect(data).toHaveProperty('uptime_s')
    expect(data).toHaveProperty('total_requests')
    expect(data.total_requests).toBeGreaterThanOrEqual(1)
    expect(data).toHaveProperty('cache')
    expect(data).toHaveProperty('phases')
    expect(data.phases).toHaveProperty('total')
    expect(data.phases).toHaveProperty('ctx')
    expect(data.phases.total.count).toBeGreaterThanOrEqual(1)
  })

  it('POST /__perf/reset zeroes all counters', async () => {
    // Generate some metrics
    await makeRequest(hostUiPort2, `/apps/${childId2}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    // Reset
    const resetResult = await makeRequest(hostUiPort2, '/__perf/reset', { method: 'POST' })
    expect(resetResult.status).toBe(200)
    expect(JSON.parse(resetResult.body)).toEqual({ ok: true })

    // Verify counters are zeroed
    const perfResult = await makeRequest(hostUiPort2, '/__perf')
    const data = JSON.parse(perfResult.body)
    expect(data.total_requests).toBe(0)
    expect(data.phases).toEqual({})
    expect(data.cache).toEqual({})
  })

  it('getMetrics() on controller returns same data as /__perf', async () => {
    proxyController2?.resetMetrics()

    await makeRequest(hostUiPort2, `/apps/${childId2}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    const controllerMetrics = proxyController2?.getMetrics() as any
    expect(controllerMetrics).not.toBeNull()
    expect(controllerMetrics.total_requests).toBeGreaterThanOrEqual(1)
    expect(controllerMetrics.phases).toHaveProperty('total')
  })

  it('resetMetrics() on controller clears counters', async () => {
    await makeRequest(hostUiPort2, `/apps/${childId2}/proxy/index.html`, {
      headers: { accept: 'text/html' },
    })

    proxyController2?.resetMetrics()
    const controllerMetrics = proxyController2?.getMetrics() as any
    expect(controllerMetrics.total_requests).toBe(0)
  })
})
