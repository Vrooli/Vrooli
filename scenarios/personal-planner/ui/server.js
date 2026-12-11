import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'

const connectRpcPath = /^\/vrooli\.personal_planner\.v1\./
const loopbackPeers = new Set(['127.0.0.1', '::1', '::ffff:127.0.0.1'])

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT
if (!uiPort) {
  throw new Error(
    'UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start personal-planner` rather than running server.js directly.',
  )
}

const apiPort = process.env.API_PORT
if (!apiPort) {
  throw new Error(
    'API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start personal-planner` rather than running server.js directly.',
  )
}

startScenarioServer({
  uiPort,
  apiPort,
  distDir: './dist',
  serviceName: 'personal-planner',
  setupBeforeProxy(app) {
    if (process.env.VROOLI_AUTH_MODE !== 'personal_local') return
    app.use((req, _res, next) => {
      const peer = req.socket.remoteAddress
      const localHop = loopbackPeers.has(peer)
      const routedHost = req.headers['x-forwarded-host']
      // Portal's Connect relay passes through this UI server. Its exact
      // same-machine hop has already replaced the incoming forwarding hint.
      if (localHop && req.headers.host === `127.0.0.1:${uiPort}` && routedHost) {
        req.headers.host = Array.isArray(routedHost) ? routedHost.join(',') : routedHost
      }
      if (!localHop || !req.headers['x-forwarded-for']) {
        req.headers['x-forwarded-for'] = peer ?? 'unknown'
      }
      next()
    })
  },
  setupRoutes(app) {
    app.use((req, res, next) => {
      if (!connectRpcPath.test(req.path)) {
        next()
        return
      }

      proxyToApi(req, res, req.originalUrl || req.url, {
        apiPort,
      }).catch(next)
    })
  },
})
