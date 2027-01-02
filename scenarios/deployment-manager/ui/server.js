#!/usr/bin/env node
import { createScenarioServer, createEmbeddedProxyRouter } from '@vrooli/api-base/server'

const { UI_PORT, API_PORT } = process.env
const app = createScenarioServer({
  uiPort: UI_PORT,
  apiPort: API_PORT,
  distDir: './dist',
  serviceName: 'deployment-manager',
  // Expose discovery only. Each destination handles its own authentication.
  setupRoutes(app) {
    const owners = createEmbeddedProxyRouter({
      allowedScenarios: ['compute-manager', 'scenario-to-cloud', 'scenario-to-desktop', 'tunnel-manager'],
    })
    app.use('/embedded', (request, response, next) => {
      if (request.method === 'GET' && /^\/[a-z-]+\/external-url$/.test(request.path)) {
        return owners(request, response, next)
      }
      return next()
    })
  },
  version: '1.0.0',
})

app.listen(UI_PORT, () => {
  console.log(`Nashira listening on http://localhost:${UI_PORT}`)
})
