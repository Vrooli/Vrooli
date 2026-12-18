#!/usr/bin/env node
import { execFileSync } from 'node:child_process'
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, renameSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const scenario = realpathSync(resolve(dirname(fileURLToPath(import.meta.url)), '..'))
const repo = resolve(scenario, '../..')
const source = join(scenario, 'playwright-driver')

function stage(root, ...args) {
  return execFileSync('go', ['run', './scenarios/device-control/verification/assets/stage',
    '--desktop', '--out', root, ...args], { cwd: repo, stdio: ['ignore', 'pipe', 'pipe'] })
}

export function verifyDesktop(root) {
  return stage(resolve(root), '--verify-only')
}

// Only the scenario-owned staging path is replaceable. A custom destination
// is an immutable release and may contain operator files.
function publish(temp, target) {
  if (!existsSync(target)) return renameSync(temp, target)
  const files = readdirSync(target).sort()
  if (realpathSync(target) !== target || files.join('/') !== 'driver/release.json/runtime') {
    throw new Error('Unexpected files or symlinks in the managed browser package')
  }
  verifyDesktop(target)
  const previous = temp + '.previous'
  renameSync(target, previous)
  try {
    renameSync(temp, target)
  } catch (err) {
    renameSync(previous, target)
    throw err
  }
  rmSync(previous, { recursive: true })
}

// Build beside the destination so incomplete releases cannot be selected.
// The canonical runtime contains the Playwright library, Node and Chrome.
export function stageDesktopDriver(destination) {
  const target = destination === undefined ? join(scenario, 'resources/managed-browser') : resolve(destination)
  if (destination !== undefined && existsSync(target)) throw new Error('Use a new desktop package directory for each build')
  mkdirSync(dirname(target), { recursive: true })
  const temp = mkdtempSync(join(dirname(target), '.build-driver-'))
  try {
    const driver = join(temp, 'driver')
    execFileSync(process.execPath, [join(source, 'scripts/build.mjs'), '--desktop',
      '--output-dir', join(driver, 'dist')], { stdio: ['ignore', 'inherit', 'inherit'] })
    writeFileSync(join(driver, 'package.json'), '{"private":true,"type":"commonjs"}\n', { flag: 'wx', mode: 0o600 })
    // esbuild and copied helpers inherit the build host's umask. Seal a
    // reproducible private tree before hashing it or sending it to staging.
    for (const entry of readdirSync(driver, { recursive: true, withFileTypes: true })) {
      if (!entry.isFile() && !entry.isDirectory()) throw new Error('Unexpected desktop driver link')
      chmodSync(join(entry.parentPath, entry.name), entry.isDirectory() ? 0o700 : 0o600)
    }
    chmodSync(driver, 0o700)
    stage(temp)
    const release = JSON.parse(readFileSync(join(temp, 'release.json')))
    const { dependencies } = JSON.parse(readFileSync(join(source, 'package.json')))
    if (dependencies['playwright-core'] !== release.runtime_identity.driver_version) {
      throw new Error('Playwright pin differs from the compiled release')
    }
    if (destination === undefined) publish(temp, target)
    else renameSync(temp, target)
    return join(target, 'driver')
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
}
if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  console.log(stageDesktopDriver(process.argv[2]))
}
