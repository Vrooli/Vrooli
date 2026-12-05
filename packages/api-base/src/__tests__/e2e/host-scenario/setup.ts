/**
 * Shared test setup for Host Scenario E2E tests
 *
 * Provides common utilities and server setup for all host scenario browser tests.
 * This reduces duplication and makes tests easier to maintain.
 */

import { once } from 'node:events'
import type { Server } from 'node:http'
import * as http from 'node:http'
import { chromium, type Browser, type Page } from 'playwright'
import {
  createScenarioServer,
  injectBaseTag,
  createScenarioProxyHost,
  proxyWebSocketUpgrade,
  type ScenarioProxyHostController,
  type HostEndpointDefinition,
} from '../../../server/index.js'
import { WebSocketServer } from 'ws'
import { isAssetRequest } from '../../../shared/utils.js'
import type { ServerTemplateOptions } from '../../../shared/types.js'

function hasPathTraversal(value: string | undefined | null): boolean {
  if (!value) {
    return false
  }
  let decoded = value
  try {
    decoded = decodeURIComponent(value)
  } catch {
    decoded = value
  }
  const normalized = decoded
    .replace(/\\/g, '/')
    .replace(new RegExp('/+', 'g'), '/')
  return normalized.split('/').some((segment) => segment === '..')
}

// Let the kernel reserve a port on the server that will serve requests.
async function listen(server: Server): Promise<number> {
  const listening = once(server, 'listening')
  server.listen(0, '127.0.0.1')
  await listening
  const address = server.address()
  if (!address || typeof address === 'string') {
    throw new Error('Expected a listening TCP server')
  }
  return address.port
}

interface ScenarioFixture {
  uiServer: Server
  apiServer: Server
  wsServer: WebSocketServer
  uiPort: number
  apiPort: number
}

async function bindScenarioServers(
  apiServer: Server,
  wsServer: WebSocketServer,
): Promise<ScenarioFixture> {
  const uiServer = http.createServer()
  try {
    const apiPort = await listen(apiServer)
    const uiPort = await listen(uiServer)
    return { uiServer, apiServer, wsServer, uiPort, apiPort }
  } catch (error) {
    await closeScenarioFixture({ uiServer, apiServer, wsServer })
    throw error
  }
}

async function mountScenarioApp(fixture: ScenarioFixture, options: ServerTemplateOptions): Promise<void> {
  try {
    fixture.uiServer.on('request', createScenarioServer(options))
  } catch (error) {
    await closeScenarioFixture(fixture)
    throw error
  }
}

export async function closeScenarioFixture(
  { uiServer, apiServer, wsServer }: Pick<ScenarioFixture, 'uiServer' | 'apiServer' | 'wsServer'>,
): Promise<void> {
  for (const client of wsServer.clients) {
    client.terminate()
  }
  await Promise.all([
    new Promise<void>((resolve) => wsServer.close(() => resolve())),
    new Promise<void>((resolve) => uiServer.close(() => resolve())),
    new Promise<void>((resolve) => apiServer.close(() => resolve())),
  ])
}

/**
 * Test context shared across all tests
 */
export interface TestContext {
  browser: Browser
  page: Page
  child: ScenarioFixture
  host: ScenarioFixture
  childUiPort: number
  childApiPort: number
  hostUiPort: number
  hostApiPort: number
  childId: string
}

interface HostScenarioOptions {
  hostEndpoints?: HostEndpointDefinition[]
}

/**
 * Setup child scenario (the embedded app)
 */
export async function setupChildScenario(childId: string): Promise<ScenarioFixture> {
  // Child API server
  const apiServer = http.createServer((req, res) => {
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

    if (req.url?.startsWith('/api/v1/issues')) {
      const issuesUrl = new URL(`http://127.0.0.1${req.url}`)
      const parsedLimit = Number(issuesUrl.searchParams.get('limit') ?? '20')
      const limit = Number.isFinite(parsedLimit) ? parsedLimit : 20
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({ limit, count: limit, service: 'child-api' }))
      return
    }

    // Child should NOT have /summary or /resources endpoints
    // If these are called, it means routing is broken (host requests going to child)
    if (req.url === '/api/v1/summary' || req.url === '/api/v1/resources') {
      res.writeHead(404, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({ error: 'Endpoint not found in child API', service: 'child-api' }))
      return
    }

    res.writeHead(404)
    res.end()
  })

  const childWsServer = new WebSocketServer({ noServer: true })
  childWsServer.on('connection', (ws) => {
    ws.send(JSON.stringify({ type: 'welcome', source: 'child-api' }))
    ws.on('message', (data) => {
      ws.send(
        JSON.stringify({
          type: 'echo',
          source: 'child-api',
          payload: { raw: data.toString() },
        })
      )
    })
  })

  apiServer.on('upgrade', (req, socket, head) => {
    if (req.url?.startsWith('/api/v1/ws')) {
      childWsServer.handleUpgrade(req, socket, head, (ws) => {
        childWsServer.emit('connection', ws, req)
      })
    } else {
      socket.destroy()
    }
  })

  const fixture = await bindScenarioServers(apiServer, childWsServer)
  const { uiServer, uiPort: childUiPort, apiPort: childApiPort } = fixture

  // Child UI server
  await mountScenarioApp(fixture, {
    uiPort: childUiPort,
    apiPort: childApiPort,
    distDir: './dist',
    serviceName: 'child-scenario',
    verbose: false,
    setupRoutes: (app) => {
      app.get('/index.html', (req, res) => {
        res.setHeader('Content-Type', 'text/html')
        res.send(`<!DOCTYPE html>
<html>
<head>
  <title>Child Scenario</title>
  <meta charset="UTF-8">
  <link rel="stylesheet" href="styles.css">
</head>
<body>
  <div id="child-app" data-testid="child-content">
    <h1>Child Scenario</h1>
    <p>This is embedded content</p>
  </div>
  <script src="main.js"></script>
  <script>
    // This will help us test if scripts execute in child
    window.childLoaded = true;
    console.log('Child scenario loaded');

    // Test that base tag exists and is correct
    const base = document.querySelector('base');
    if (base) {
      window.childBasePath = base.getAttribute('href');
      console.log('Child base path:', window.childBasePath);
    } else {
      console.error('Child: No base tag found!');
    }

    // Test proxy metadata
    if (window.__VROOLI_PROXY_INFO__) {
      window.childProxyInfo = window.__VROOLI_PROXY_INFO__;
      console.log('Child has proxy metadata:', window.childProxyInfo);
    } else {
      console.error('Child: No proxy metadata found!');
    }
  </script>
</body>
</html>`)
      })

      // Serve CSS
      app.get('/styles.css', (req, res) => {
        res.setHeader('Content-Type', 'text/css')
        res.send('body { background: blue; }')
      })

      // Serve JS
      app.get('/main.js', (req, res) => {
        res.setHeader('Content-Type', 'application/javascript')
        res.send('console.log("Child main.js loaded");')
      })
    },
  })

  uiServer.on('upgrade', (req, socket, head) => {
    if (req.url?.startsWith('/api')) {
      proxyWebSocketUpgrade(req as any, socket, head, {
        apiPort: childApiPort,
        apiHost: '127.0.0.1',
        verbose: false,
      })
    } else {
      socket.destroy()
    }
  })

  return fixture
}

/**
 * Setup host scenario (the container app)
 */
export async function setupHostScenario(
  childId: string,
  childUiPort: number,
  childApiPort: number,
  hostOptions?: HostScenarioOptions
): Promise<ScenarioFixture> {
  let hostProxyController: ScenarioProxyHostController | null = null
  const hostWsServer = new WebSocketServer({ noServer: true })
  hostWsServer.on('connection', (ws) => {
    ws.send('host-welcome')
    ws.on('message', (data) => {
      ws.send(`host-echo:${data.toString()}`)
    })
  })
  // Host API server
  const apiServer = http.createServer((req, res) => {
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
            name: childId,
            port_mappings: {
              UI_PORT: childUiPort,
              API_PORT: childApiPort,
            },
          },
        })
      )
      return
    }

    // Mock /summary endpoint (host-specific)
    if (req.url === '/api/v1/summary') {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({ summary: 'host-summary', apps: [], service: 'host-api' }))
      return
    }

    // Mock /resources endpoint (host-specific)
    if (req.url === '/api/v1/resources') {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({ resources: ['postgres', 'redis'], service: 'host-api' }))
      return
    }

    res.writeHead(404)
    res.end()
  })

  apiServer.on('upgrade', (req, socket, head) => {
    if (req.url?.startsWith('/api/v1/ws')) {
      hostWsServer.handleUpgrade(req, socket, head, (ws) => {
        hostWsServer.emit('connection', ws, req)
      })
    } else {
      socket.destroy()
    }
  })

  const fixture = await bindScenarioServers(apiServer, hostWsServer)
  const { uiServer, uiPort: hostUiPort, apiPort: hostApiPort } = fixture

  // Host UI server
  await mountScenarioApp(fixture, {
    uiPort: hostUiPort,
    apiPort: hostApiPort,
    distDir: './dist',
    serviceName: 'host-scenario',
    verbose: false,
    setupRoutes: (app) => {
      app.use((req, res, next) => {
        const target = req.originalUrl || req.url || req.path
        if (hasPathTraversal(target)) {
          res.status(400).json({ error: 'Invalid path' })
          return
        }
        next()
      })

      // Host's own base tag injection
      // Add additional proxy routes like app-monitor has
      const additionalProxyRoutes = [
        '/scenarios',
        '/metadata',
        '/logs',
        '/health-aggregate',
        '/orchestrator',
        '/docker',
        '/timeline',
        '/resources',
      ]

      additionalProxyRoutes.forEach((route) => {
        app.use(route, (req, res, next) => {
          const candidatePath = req.originalUrl || req.url || req.path
          if (hasPathTraversal(candidatePath)) {
            res.status(400).json({ error: 'Invalid path' })
            return
          }
          // Proxy to host API (just like createProxyMiddleware would)
          const targetUrl = `http://127.0.0.1:${hostApiPort}${req.url}`
          http.get(targetUrl, (apiRes) => {
            res.writeHead(apiRes.statusCode || 500, apiRes.headers)
            apiRes.pipe(res)
          }).on('error', (err) => {
            res.status(502).json({ error: 'Proxy failed', details: err.message })
          })
        })
      })

      app.use((req, res, next) => {
        if (req.path.startsWith('/apps/') && req.path.includes('/proxy')) {
          return next()
        }

        const candidatePath = req.originalUrl || req.url || req.path
        if (hasPathTraversal(candidatePath)) {
          res.status(400).json({ error: 'Invalid path' })
          return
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
  <meta charset="UTF-8">
  <link rel="stylesheet" href="host-styles.css">
</head>
<body>
  <div id="host-app" data-testid="host-content">
    <h1>Host Scenario</h1>
    <p>This is the host application</p>
  </div>

  <iframe
    id="child-iframe"
    src="/apps/${childId}/proxy/index.html"
    width="800"
    height="600"
    data-testid="child-iframe"
  ></iframe>

  <script src="host-main.js"></script>
  <script>
    window.hostLoaded = true;
    console.log('Host scenario loaded');

    // Test that base tag is correct
    const base = document.querySelector('base');
    if (base) {
      window.hostBasePath = base.getAttribute('href');
      console.log('Host base path:', window.hostBasePath);
    } else {
      console.error('Host: No base tag found!');
    }

    // Wait for iframe to load
    const iframe = document.getElementById('child-iframe');
    iframe.addEventListener('load', () => {
      console.log('Child iframe loaded');
      window.iframeLoaded = true;
    });
  </script>
</body>
</html>`)
      })

      // Host assets
      app.get('/host-styles.css', (req, res) => {
        res.setHeader('Content-Type', 'text/css')
        res.send('body { background: red; }')
      })

      app.get('/host-main.js', (req, res) => {
        res.setHeader('Content-Type', 'application/javascript')
        res.send('console.log("Host main.js loaded");')
      })

      // SPA Fallback for nested host routes (like /apps/:id/preview, /dashboard, etc.)
      // This must come BEFORE the proxy route so it doesn't catch everything
      // This simulates the SPA fallback that would normally serve dist/index.html
      const hostHtmlContent = `<!DOCTYPE html>
<html>
<head>
  <title>Host Scenario</title>
  <meta charset="UTF-8">
  <link rel="stylesheet" href="host-styles.css">
</head>
<body>
  <div id="host-app" data-testid="host-content">
    <h1>Host Scenario</h1>
    <p>This is the host application</p>
  </div>

  <iframe
    id="child-iframe"
    src="/apps/${childId}/proxy/index.html"
    width="800"
    height="600"
    data-testid="child-iframe"
  ></iframe>

  <script src="host-main.js"></script>
  <script>
    window.hostLoaded = true;
    console.log('Host scenario loaded');

    // Test that base tag is correct
    const base = document.querySelector('base');
    if (base) {
      window.hostBasePath = base.getAttribute('href');
      console.log('Host base path:', window.hostBasePath);
    } else {
      console.error('Host: No base tag found!');
    }

    // Wait for iframe to load
    const iframe = document.getElementById('child-iframe');
    iframe.addEventListener('load', () => {
      console.log('Child iframe loaded');
      window.iframeLoaded = true;
    });
  </script>
</body>
</html>`

      // SPA Fallback for nested host routes (before proxy route)
      // This handles routes like /apps/:id/preview, /dashboard, etc.
      // Must come AFTER specific routes but BEFORE proxy route
      app.get('*', (req, res, next) => {
        // Skip proxy routes (let proxy handler deal with them)
        if (req.path.includes('/proxy')) {
          return next()
        }

        // Skip asset routes (let createScenarioServer's SPA fallback handle 404s)
        if (isAssetRequest(req.path)) {
          return next()
        }

        const candidatePath = req.originalUrl || req.url || req.path
        if (hasPathTraversal(candidatePath)) {
          res.status(400).send('Invalid path')
          return
        }

        // Serve host HTML for everything else (SPA fallback)
        // This simulates what would happen in production with dist/index.html
        res.setHeader('Content-Type', 'text/html')
        res.send(hostHtmlContent)
      })

      const controller = createScenarioProxyHost({
        hostScenario: 'host-scenario',
        patchFetch: true,
        childBaseTagAttribute: 'data-host-proxy',
        // The suite includes a child-timeout test. Caching proxied HTML would
        // return the last document with 200 after the child stops, hiding the
        // failure path the test exists to prove.
        cacheProxyHtml: false,
        hostEndpoints: hostOptions?.hostEndpoints,
        fetchAppMetadata: async (appId) => {
          const result = await makeRequest(hostApiPort, `/api/v1/apps/${appId}`)
          try {
            const parsed = JSON.parse(result.body || '{}')
            return parsed.data || parsed
          } catch {
            return null
          }
        },
      })

      hostProxyController = controller
      app.use(controller.router)
    },
  })

  uiServer.on('upgrade', async (req, socket, head) => {
    if (hostProxyController && (await hostProxyController.handleUpgrade(req, socket, head))) {
      return
    }
    if (req.url?.startsWith('/api')) {
      proxyWebSocketUpgrade(req as any, socket, head, {
        apiPort: hostApiPort,
        apiHost: '127.0.0.1',
        verbose: false,
      })
      return
    }
    socket.destroy()
  })

  return fixture
}

/**
 * Setup complete test environment with browser and servers.
 */
export async function setupTestEnvironment(options?: HostScenarioOptions): Promise<TestContext> {
  const browser = await chromium.launch({ headless: true })
  const childId = 'test-child'
  let child: ScenarioFixture | undefined
  let host: ScenarioFixture | undefined

  try {
    const page = await browser.newPage()
    child = await setupChildScenario(childId)
    host = await setupHostScenario(childId, child.uiPort, child.apiPort, options)
    return {
      browser,
      page,
      child,
      host,
      childUiPort: child.uiPort,
      childApiPort: child.apiPort,
      hostUiPort: host.uiPort,
      hostApiPort: host.apiPort,
      childId,
    }
  } catch (error) {
    await browser.close()
    await Promise.all([
      host && closeScenarioFixture(host),
      child && closeScenarioFixture(child),
    ])
    throw error
  }
}

export async function cleanupTestEnvironment(ctx?: TestContext): Promise<void> {
  if (!ctx) return

  await ctx.browser.close()
  await Promise.all([
    closeScenarioFixture(ctx.host),
    closeScenarioFixture(ctx.child),
  ])
}

/**
 * Make HTTP request for testing
 */
export async function makeRequest(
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
