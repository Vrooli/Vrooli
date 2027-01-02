import { proxyToApi, startScenarioServer } from '@vrooli/api-base/server'
import helmet from 'helmet'

const connectRpcPath = /^\/vrooli\.plan_manager\.v1\./

const requiredEnv = (name) => {
  const value = process.env[name]
  if (!value) {
    throw new Error(`${name} must be set`)
  }
  return value
}

const uiPort = requiredEnv('UI_PORT')
const apiPort = requiredEnv('API_PORT')

// Security headers for the static UI. connect-src is same-origin because
// Connect-RPC is proxied through this server. Helmet states no frame rule: the
// page server admits this scenario's own pages and Portal, and a rule from
// Helmet would replace that one.
const cspDirectives = {
  defaultSrc: ["'self'"],
  baseUri: ["'self'"],
  objectSrc: ["'none'"],
  imgSrc: ["'self'", 'data:'],
  styleSrc: ["'self'", "'unsafe-inline'"],
  scriptSrc: ["'self'"],
  connectSrc: ["'self'"],
  fontSrc: ["'self'"],
  formAction: ["'self'"],
  frameAncestors: null,
}

const securityMiddleware = helmet({
  frameguard: false,
  contentSecurityPolicy: {
    useDefaults: true,
    directives: cspDirectives,
  },
  referrerPolicy: { policy: 'strict-origin-when-cross-origin' },
  permissionsPolicy: {
    features: {
      camera: [],
      microphone: [],
      geolocation: [],
    },
  },
})

startScenarioServer({
  uiPort,
  apiPort,
  distDir: './dist',
  serviceName: 'plan-manager',
  setupRoutes(app) {
    app.use(securityMiddleware)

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
