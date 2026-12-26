#!/usr/bin/env node
import { createScenarioServer } from '@vrooli/api-base/server'

const { UI_PORT, API_PORT } = process.env
const app = createScenarioServer({
  uiPort: UI_PORT,
  apiPort: API_PORT,
  distDir: './dist',
  serviceName: 'deployment-manager',
  version: '1.0.0',
})

app.listen(UI_PORT, () => {
  console.log(`Nashira listening on http://localhost:${UI_PORT}`)
})
