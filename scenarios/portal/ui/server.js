import { createScenarioServer, proxyToApi, proxyWebSocketUpgrade } from '@vrooli/api-base/server'
import { createApplicationProxy } from './server/applicationProxy.js'
import { createHomeAccess, guardRequests, guardUpgrades } from './server/homeAccess.js'
import { createHomeListener } from './server/homeListener.js'
import { frameSecurityHeaders } from './server/frameSecurityHeaders.js'
import { ensureLocalTlsFromEnv } from './server/localTls.js'

const uiPort = process.env.UI_PORT
if (!uiPort) throw new Error('UI_PORT is not set. Start Portal through the Vrooli scenario lifecycle.')
const apiPort = process.env.API_PORT
if (!apiPort) throw new Error('API_PORT is not set. Start Portal through the Vrooli scenario lifecycle.')

const localTls = ensureLocalTlsFromEnv(process.env)
if (localTls) {
  console.log(`Portal LAN TLS ready (${localTls.identities.ips.join(', ')}${localTls.rotatedLeaf ? ', leaf rotated' : ''}${localTls.rotatedCa ? ', CA created' : ''})`)
}

const applicationProxy = createApplicationProxy({ apiPort })
const app = createScenarioServer({
  uiPort,
  apiPort,
  distDir: './dist',
  serviceName: 'portal',
  setupBeforeProxy(expressApp) {
    // The hosted app owns the body, including compression and multipart
    // boundaries. Forward it before Portal's JSON parser can consume it.
    expressApp.use(applicationProxy.router)
    // A lifecycle operation can outlast the standard Connect timeout. Mount
    // this exception first and leave ordinary procedures to the shared router.
    expressApp.post('/vrooli.portal.v1.surfaces.ApplicationLifecycleService/Act', (req, res, next) => {
      proxyToApi(req, res, req.originalUrl, { apiPort, timeout: 190000 }).catch(next)
    })
  },
  setupRoutes(expressApp) {
    expressApp.use('/frame', frameSecurityHeaders)
  },
})
// Everything a caller can reach is behind this: pages, calls, hosted apps, sockets.
const admits = createHomeAccess({ apiPort })
// Portal is meant for chosen devices at home (hostSafeguards in service.json).
// The lifecycle can keep it on this computer, where that isn't supported.
const address = process.env.UI_BIND_ADDRESS || '0.0.0.0'
const server = createHomeListener(guardRequests(admits, app)).listen(Number(uiPort), address, () => {
  console.log(`Portal UI listening on ${address} port ${uiPort}`)
})
server.on('upgrade', guardUpgrades(admits, (req, socket, head) => {
  if (req.url?.startsWith('/api/v1/portal/voice/')) {
    proxyWebSocketUpgrade(req, socket, head, { apiPort: Number(apiPort) })
    return
  }
  applicationProxy.handleUpgrade(req, socket, head).then(handled => {
    if (!handled) socket.destroy()
  }).catch(() => socket.destroy())
}))
const shutdown = () => {
  applicationProxy.destroy()
  server.close(() => process.exit(0))
}
process.once('SIGTERM', shutdown)
process.once('SIGINT', shutdown)
