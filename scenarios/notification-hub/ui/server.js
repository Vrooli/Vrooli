import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'
import { allowCredentialTransport } from './credential-transport.js'

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT
if (!uiPort) {
  throw new Error(
    'UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start notification-hub` rather than running server.js directly.',
  )
}

const apiPort = process.env.API_PORT
if (!apiPort) {
  throw new Error(
    'API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start notification-hub` rather than running server.js directly.',
  )
}

const connectRpcPath = /^\/vrooli\.notification_hub\.v1\./

startScenarioServer({
  uiPort,
  apiPort,
  distDir: './dist',
  serviceName: 'notification-hub',
  // Web Console shows a question's packet beside the conversation it belongs to.
  framedBy: ['web-console'],
  setupBeforeProxy(app) {
    app.use((req, res, next) => {
      if (!allowCredentialTransport(req.path, req.socket)) {
        res.status(403).send('secure connection required')
        return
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
