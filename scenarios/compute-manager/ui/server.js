import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'

// A browser calls only this app. The API answers its own services, and passes
// tasks on to System Monitor and pairing on to Vrooli Bridge.
const connectRpcPath = /^\/vrooli\.(?:compute_manager\.v1\.|system_monitor\.v1\.tasks\.TaskService\/|vrooli_bridge\.v1\.pairing\.PairingService\/)/

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT
if (!uiPort) {
  throw new Error(
    'UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start compute-manager` rather than running server.js directly.',
  )
}

const apiPort = process.env.API_PORT
if (!apiPort) {
  throw new Error(
    'API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start compute-manager` rather than running server.js directly.',
  )
}

startScenarioServer({
  uiPort,
  apiPort,
  distDir: './dist',
  serviceName: 'compute-manager',
  // The page where a person types a provider's key.
  embeddedProxy: { allowedScenarios: ['vrooli-onboarding'] },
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
