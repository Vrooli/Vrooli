import { startScenarioServer } from '@vrooli/api-base/server'

// Both ports come from the scenario lifecycle. createScenarioServer already
// rejects either one when it is missing or unparseable, so these guards change
// no behaviour: the process still refuses to start. What they change is the
// message — the library reports "Invalid UI_PORT configuration", which names
// the symptom, and these name the cause and the fix.
const uiPort = process.env.UI_PORT
if (!uiPort) {
  throw new Error(
    'UI_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start image-tools` rather than running server.js directly.',
  )
}

const apiPort = process.env.API_PORT
if (!apiPort) {
  throw new Error(
    'API_PORT is not set. The scenario lifecycle supplies it — start this scenario with `vrooli scenario start image-tools` rather than running server.js directly.',
  )
}

// The home UI is itself an API relay. Only shared deployments may expose it
// on the network. Phones reach the home UI through the protected tunnel.
const shared = ['local_multi_user', 'remote_vrooli'].includes(process.env.VROOLI_AUTH_MODE?.trim().toLowerCase())

startScenarioServer({
  uiPort,
  listenHost: shared ? '0.0.0.0' : '127.0.0.1',
  apiPort,
  distDir: './dist',
  serviceName: 'image-tools',
})
