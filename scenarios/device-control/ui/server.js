import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'
import { distDirForVariant } from './dist-path.js'

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT
if (!uiPort) {
  throw new Error(
    'UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start device-control` rather than running server.js directly.',
  )
}

const apiPort = process.env.API_PORT
if (!apiPort) {
  throw new Error(
    'API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start device-control` rather than running server.js directly.',
  )
}

const connectRpcPath = /^\/(?:vrooli\.device_control|browser_automation_studio)\.v1\./
const benchmarkPlaygroundPath = /^\/benchmarks\/playground(?:\/|$)/

startScenarioServer({
  uiPort,
  apiPort,
  distDir: distDirForVariant(process.env.VROOLI_VARIANT),
  serviceName: 'device-control',
  // Live controls and the page-local example must not generate interaction
  // reports. Signed-in run receipts are handled by their actual owner.
  experienceTelemetry: false,
  setupBeforeProxy(app) {
    // A reviewed run keeps its original caller attached so a disconnect
    // cancels work. Leave room to record the final receipt after releaseBudget
    // (2 minutes) or the native flow limit (5 minutes + cleanup, FlowHTTPWriteTimeout).
    const runWithin = (timeout) => (req, res, next) => {
      proxyToApi(req, res, req.originalUrl, { apiPort, timeout }).catch(next)
    }
    app.post('/api/v1/workbench/releases/:id/run', runWithin(150_000))
    app.post('/api/v1/workbench/programs/:id/run', runWithin(360_000))

    // The standard 15s timeout is shorter than the desktop consent prompt.
    // Only a direct connection to this UI can vouch for a single peer.
    app.all([
      '/api/v1/surfaces',
      '/api/v1/surfaces/chrome',
      '/api/v1/surfaces/desktop/setup',
      '/api/v1/surfaces/host-desktop',
      // Claims replace the cached detail. They need the same local scope
      // or a pending invitation disappears until the next inventory read.
      '/api/v1/surfaces/host-desktop/claim',
      '/api/v1/surfaces/host-desktop/take-control',
      '/api/v1/surfaces/host-desktop/share',
      '/api/v1/surfaces/host-desktop/frame-stream',
    ], (req, res, next) => {
      const relayed = ['x-forwarded-for', 'x-forwarded-host', 'x-forwarded-proto', 'forwarded', 'x-real-ip']
        .some(name => name in req.headers)
      const peer = relayed ? 'unknown' : req.socket.remoteAddress || 'unknown'
      proxyToApi(req, res, req.originalUrl, {
        apiPort,
        timeout: 50_000,
        headers: { 'x-forwarded-for': peer },
      }).catch(next)
    })
  },
  setupRoutes(app) {
    app.use((req, res, next) => {
      if (!connectRpcPath.test(req.path) && !benchmarkPlaygroundPath.test(req.path)) {
        next()
        return
      }

      proxyToApi(req, res, req.originalUrl || req.url, {
        apiPort,
      }).catch(next)
    })
  },
})
