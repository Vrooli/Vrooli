import { readFileSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT
if (!uiPort) {
  throw new Error(
    'UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start web-console` rather than running server.js directly.',
  )
}

const apiPort = process.env.API_PORT
if (!apiPort) {
  throw new Error(
    'API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start web-console` rather than running server.js directly.',
  )
}

// Check the socket before API Base replaces the peer with the local proxy.
// A tunnel request must never inherit the personal workspace proof.
function workspaceHeaders(req) {
  const key = 'x-web-console-local-workspace'
  delete req.headers[key]
  const peer = req.socket.remoteAddress
  // Express strips a mounted Connect procedure from req.url. Prove the same
  // local owner when a conversation starts and when it later shares a tab.
  const path = (req.originalUrl || req.url).split('?', 1)[0]
  const conversation = req.method === 'POST' &&
    /^\/vrooli\.web_console\.v1\.sessions\.SessionsService\/(?:Create|List)$/.test(path)
  if (!['127.0.0.1', '::1', '::ffff:127.0.0.1'].includes(peer) ||
      !['localhost:' + uiPort, '127.0.0.1:' + uiPort].includes(req.headers.host) ||
      (req.headers['sec-fetch-site'] !== 'same-origin' && req.headers.origin !== 'http://' + req.headers.host) ||
      (!conversation && !/^\/(?:api\/)?v1\/(?:browser\/|desktop(?:-bridge)?\/|device\/targets|workspace\/sessions\/[^/]+\/target)/.test(path))) return {}
  try {
    const root = process.env.XDG_CONFIG_HOME || join(homedir(), '.config')
    return { [key]: readFileSync(join(root, 'vrooli', 'web-console', 'proxy-' + uiPort + '.key'), 'utf8') }
  } catch {
    return {}
  }
}

startScenarioServer({
  proxyHeaders: workspaceHeaders,
  uiPort,
  apiPort,
  distDir: './dist',
  serviceName: 'web-console',
  // Device Control shows a computer's screen through this app's /desktops page.
  framedBy: ['device-control'],
  setupBeforeProxy(app) {
    app.post(/^\/api\/v1\/device\/targets\/emulators\/[^/]+\/start$/, (req, res, next) => {
      // Keep the UI hop open for the API's 145-second cold-boot budget.
      proxyToApi(req, res, req.originalUrl, { apiPort, headers: workspaceHeaders(req), timeout: 150_000 }).catch(next)
    })
  },
  // Session file previews render in opaque-origin sandbox frames. Their
  // module scripts, styles and media are capability URLs (the preview id is
  // the authorization), so any origin may read them without credentials.
  publicPaths: [/^\/api\/v1\/sessions\/[^/]+\/file-previews\/[^/]+\/runtime\//],
  wsPathPrefix: '/api/v1',
  wsPathTransform: (path) => path,
  // Terminal localhost links use this same-origin path so secure tunnel
  // browsers can reach host services without forwarding arbitrary ports.
  // API Base pins each request to 127.0.0.1 and refuses these control ports.
  localPortProxy: { pathPrefix: '/_local', excludedPorts: [uiPort, apiPort] },
})
