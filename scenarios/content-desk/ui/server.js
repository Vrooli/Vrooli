import { createEmbeddedProxyRouter, proxyToApi, startScenarioServer } from '@vrooli/api-base/server'

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT
if (!uiPort) {
  throw new Error(
    'UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start content-desk` rather than running server.js directly.',
  )
}

const apiPort = process.env.API_PORT
if (!apiPort) {
  throw new Error(
    'API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start content-desk` rather than running server.js directly.',
  )
}

const connectRpcPath = /^\/vrooli\.content_desk\.v1\./

startScenarioServer({
  uiPort,
  apiPort,
  distDir: './dist',
  serviceName: 'content-desk',
  setupRoutes(app) {
    // Keep producer bytes at their source. Only exact browser reads mount
    // here. Media selection and every mutation go through an owner RPC.
    const peers = createEmbeddedProxyRouter({ allowedScenarios: ['asset-studio', 'prose-studio'] })
    app.use('/embedded', (req, res, next) => {
      if (req.method !== 'GET' && req.method !== 'HEAD') return next()
      const media = /^\/asset-studio\/api\/v1\/assets\/[A-Za-z0-9_-]+\/content$/.test(req.path)
      const discovery = req.path === '/prose-studio/external-url' || req.path === '/asset-studio/external-url'
      if (!media && !discovery) return next()
      return peers(req, res, next)
    })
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
