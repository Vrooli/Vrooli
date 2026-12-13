import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'

const connectRpcPath = /^\/vrooli\.personal_planner\.v1\./
const loopbackPeers = new Set(['127.0.0.1', '::1', '::ffff:127.0.0.1'])

function sameOriginRoutedHost(req) {
  const forwardedHost = req.headers['x-forwarded-host']
  const origin = req.headers.origin
  const fetchSite = req.headers['sec-fetch-site']
  if (typeof forwardedHost !== 'string' || !forwardedHost || forwardedHost.includes(',') ||
      typeof origin !== 'string' || (fetchSite && fetchSite !== 'same-origin' && fetchSite !== 'none')) {
    return ''
  }
  try {
    const originURL = new URL(origin)
    const forwardedURL = new URL(`${originURL.protocol}//${forwardedHost}`)
    if ((originURL.protocol !== 'http:' && originURL.protocol !== 'https:') ||
        originURL.username || originURL.password || originURL.pathname !== '/' ||
        originURL.search || originURL.hash || forwardedURL.username || forwardedURL.password ||
        forwardedURL.pathname !== '/' || forwardedURL.search || forwardedURL.hash ||
        forwardedURL.origin !== originURL.origin) {
      return ''
    }
    return forwardedURL.host
  } catch {
    return ''
  }
}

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
    app.use((req, _res, next) => {
      const peer = req.socket.remoteAddress
      const localHop = loopbackPeers.has(peer)
      // A secure tunnel may reach this same-machine UI proxy through a local
      // address different from 127.0.0.1:UI_PORT. Preserve its browser host
      // only when the forwarded authority matches the browser's same-origin
      // Origin; api-base then relays that verified routing context to the API.
      if (localHop) {
        const routedHost = sameOriginRoutedHost(req)
        if (routedHost) req.headers.host = routedHost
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
