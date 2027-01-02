import { strict as assert } from 'node:assert'
import { execFileSync, spawn } from 'node:child_process'
import { randomBytes, randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { test } from 'node:test'
import { stageDesktopDriver, verifyDesktop } from './stage-desktop-driver.mjs'

async function ephemeralPort() {
  const server = createServer()
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  const { port } = server.address()
  server.close()
  await once(server, 'close')
  return port
}

test('readiness cannot provision a missing root or follow the browser cache', (t) => {
  const root = mkdtempSync(join(tmpdir(), 'device-control-missing-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  const empty = join(root, 'release')
  assert.throws(() => verifyDesktop(empty), /missing browser package directory/)
  assert.equal(existsSync(empty), false)
})

test('desktop driver is self-contained and accepts only its owner', { timeout: 50_000 }, async (t) => {
  const root = mkdtempSync(join(tmpdir(), 'device-control-stage-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  const target = join(root, 'resources/managed-browser')
  const cwd = stageDesktopDriver(target)
  assert.throws(() => stageDesktopDriver(target), /new desktop package directory/)
  assert.ok(existsSync(join(cwd, 'dist/server.js')))
  assert.ok(existsSync(join(cwd, 'dist/browser-scripts')))
  assert.equal(existsSync(join(cwd, 'node_modules')), false)
  for (const file of ['package.json', 'dist/server.js', 'dist/browser-scripts/recording-script.js']) {
    assert.equal(statSync(join(cwd, file)).mode & 0o777, 0o600, 'private staging mode for ' + file)
  }
  const release = JSON.parse(readFileSync(join(target,'release.json')))
  assert.equal(release.runtime_identity.driver, 'playwright-core')
  const runtime = join(target, 'runtime')
  const browser = join(runtime, release.browser)
  const interpreter = join(runtime, 'node')
  const registry = join(cwd, 'dist')
  const encoders = readdirSync(registry).filter(name => /^ffmpeg-\d+$/.test(name))
  assert.equal(encoders.length, 1)
  const port = String(await ephemeralPort())
  const key = randomBytes(32).toString('hex')
  const offline = join(root, 'offline.cjs')
  writeFileSync(offline, "globalThis.fetch = async () => { throw new Error('offline fixture') }")
  const child = spawn(interpreter, ['--require', offline, 'dist/server.js'], {
    cwd, env: {
      HOME: root, TMPDIR: root, CHROME_DEVEL_SANDBOX: process.env.CHROME_DEVEL_SANDBOX, METRICS_ENABLED: 'false',
      PLAYWRIGHT_DRIVER_PORT: port, PLAYWRIGHT_BROWSERS_PATH: registry,
      BROWSER_EXECUTABLE_PATH: browser, DEVICE_CONTROL_DRIVER_KEY: key,
      DEVICE_CONTROL_CALLBACK_KEY: randomBytes(32).toString('hex'),
      DEVICE_CONTROL_OWNER_PORT: String(await ephemeralPort()), DEVICE_CONTROL_OWNER_PIPE: '1',
    }, stdio: ['pipe', 'ignore', 'pipe'],
  })
  const exited = once(child, 'exit')
  let errors = ''
  child.stderr.on('data', b => { errors = (errors + b).slice(-1500) })
  try {
    const base = 'http://127.0.0.1:' + port
    let health
    const deadline = Date.now() + 20000
    while (Date.now() < deadline && child.exitCode === null) {
      try {
        health = await fetch(base + '/health', { signal: AbortSignal.timeout(1000) })
        break
      } catch {
        await delay(100)
      }
    }
    assert.equal(health?.status, 200, errors || 'Driver unavailable')
    const sessions = base + '/observability/sessions'
    for (const [credential, status] of [['invalid', 401], [key, 403]]) {
      const res = await fetch(sessions, {
        headers: { 'X-Device-Control-Driver': credential }, signal: AbortSignal.timeout(2000),
      })
      assert.equal(res.status, status)
      await res.body.cancel()
    }
    const post = async (path, body) => {
      const response = await fetch(base + path, {
        headers: { 'X-Device-Control-Driver': key, 'Content-Type': 'application/json' },
        method: 'POST', body: JSON.stringify(body), signal: AbortSignal.timeout(12000),
      })
      assert.equal(response.status, 200, 'Driver rejected ' + path)
      return response.json()
    }
    const execution_id = randomUUID()
    const start = (execution_id, capture = {}) => post('/session/start', {
      workflow_id: randomUUID(), execution_id,
      session_options: { viewport: { width: 640, height: 480 }, reuse_mode: 'fresh', frame_scale: 'css', ...capture },
    })
    const session = await start(execution_id, { required_capabilities: { video: true }, artifact_paths: { root } })
    assert.equal(session.phase, 'ready')
    assert.ok(session.lease_id && session.session_id)
    const route = '/session/' + session.session_id
    const owner = { execution_id, lease_id: session.lease_id }
    await post(route + '/record/navigate', {
      ...owner, url: 'data:text/html,<title>Offline</title><body style="background:green">Recorded locally', capture: true,
    })
    const closed = await post(route + '/close', owner)
    assert.equal(closed.video_paths.length, 1)
    const video = readFileSync(closed.video_paths[0])
    assert.equal(video.subarray(0, 4).toString('hex'), '1a45dfa3')
    assert.ok(video.includes('webm') && video.includes('V_VP9'))
    const frame = join(root, 'frame.png')
    execFileSync(join(registry, encoders[0], 'ffmpeg-linux'), [
      '-v', 'error', '-i', closed.video_paths[0], '-frames:v', '1', '-c:v', 'png', '-f', 'image2', '-update', '1', frame,
    ], { env: { HOME: root, TMPDIR: root }, timeout: 5000 })
    const png = readFileSync(frame)
    assert.equal(png.subarray(0, 8).toString('hex'), '89504e470d0a1a0a')
    assert.deepEqual([png.readUInt32BE(16), png.readUInt32BE(20)], [640, 480])
    // Leave one live browser behind as if the API crashed during a task.
    await start(randomUUID())
    child.stdin.end()
    const timer = setTimeout(() => child.kill('SIGKILL'), 10_000)
    try {
      const [code, signal] = await exited
      assert.equal(signal, null, errors)
      assert.equal(code, 0, errors)
    } finally {
      clearTimeout(timer)
    }
    await assert.rejects(fetch(base + '/health', { signal: AbortSignal.timeout(1000) }))
    t.diagnostic('Chromium launch, authenticated owner, offline VP9 WebM, explicit close and loss of owner with an open browser passed')
  } finally {
    if (child.exitCode === null && child.signalCode === null) child.kill()
    const timer = setTimeout(() => child.kill('SIGKILL'), 5000)
    try { await exited } finally { clearTimeout(timer) }
  }
  writeFileSync(join(cwd, 'dist/server.js'), 'console.log("unexpected")')
  assert.throws(() => verifyDesktop(target), /digest mismatch/)
})
