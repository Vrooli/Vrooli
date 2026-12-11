import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'

const revisionBuildPath = /^\/api\/editions\/[a-f0-9]{64}\/notes\/[a-f0-9]{32}\/build$/
const revisionBuildProxyTimeout = 120_000

const connectRpcPath = /^\/vrooli\.book_studio\.v1\./

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT
if (!uiPort) {
  throw new Error(
    'UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start book-studio` rather than running server.js directly.',
  )
}

const apiPort = process.env.API_PORT
if (!apiPort) {
  throw new Error(
    'API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start book-studio` rather than running server.js directly.',
  )
}

startScenarioServer({
  uiPort,
  apiPort,
  distDir: './dist',
  serviceName: 'book-studio',
  setupBeforeProxy(app) {
    app.use((req, res, next) => {
      if (req.method !== 'POST' || !revisionBuildPath.test(req.path)) {
        next()
        return
      }

      proxyToApi(req, res, req.originalUrl || req.url, {
        apiPort,
        timeout: revisionBuildProxyTimeout,
      }).catch(next)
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
