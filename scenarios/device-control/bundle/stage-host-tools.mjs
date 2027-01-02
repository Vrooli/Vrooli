#!/usr/bin/env node
// Stage the host binaries a Device Control desktop bundle ships, so a device
// works without an SDK or media-package install. The tool set, the platform
// matrix and the per-platform file names are read from the same declared
// component catalog the API embeds
// (api/strategy/components.catalog.json), so the bundle, the resolver, the
// readiness read and the operator declaration cannot drift.
//
// Staging copies provisioned binaries; it performs no acquisition and never
// selects a version. The reviewed lock (bundle/host-tools.lock.json) is the
// authority on what a *release* ships: `--require-pin` stages exactly the tools
// the lock reviewed and refuses any byte it has not seen, so an unreviewed
// binary is never shipped and a tool left out of the lock is host-provided.
import { createHash } from 'node:crypto'
import {
  chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync,
  readdirSync, realpathSync, renameSync, rmSync, statSync, writeFileSync,
} from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const scenario = realpathSync(resolve(dirname(fileURLToPath(import.meta.url)), '..'))
const defaultCatalogPath = join(scenario, 'api', 'strategy', 'components.catalog.json')
const defaultLockPath = join(scenario, 'bundle', 'host-tools.lock.json')

// Release manifest written beside the staged binaries. The resolver ignores it;
// it is the provenance and integrity record for the shipped tree.
export const RELEASE_SCHEMA = 'device-control.host-tools.release/v2'
// The reviewed per-platform pin. Committed; a release staging ships exactly it.
export const LOCK_SCHEMA = 'device-control.host-tools.lock/v1'
const HOST_TOOL_KIND = 'host-tool'

const OS_ALIASES = { linux: 'linux', darwin: 'macos', macos: 'macos', osx: 'macos', win32: 'windows', windows: 'windows' }
const ARCH_ALIASES = { x64: 'amd64', amd64: 'amd64', arm64: 'arm64', aarch64: 'arm64' }

export function loadCatalog(path = defaultCatalogPath) {
  const document = JSON.parse(readFileSync(path, 'utf8'))
  if (!document.schema || !Array.isArray(document.components)) {
    throw new Error(`invalid component catalog: ${path}`)
  }
  return document
}

// hostToolComponents returns the declared host-tool components in order. It is
// the one list of tools the bundle may ship.
export function hostToolComponents(document = loadCatalog()) {
  return document.components.filter((component) => component.kind === HOST_TOOL_KIND)
}

export function declaredTools(document = loadCatalog()) {
  return hostToolComponents(document).map((component) => component.name)
}

function hostTarget() {
  const os = OS_ALIASES[process.platform]
  const arch = ARCH_ALIASES[process.arch]
  if (!os || !arch) throw new Error(`unsupported build host ${process.platform}/${process.arch}; pass --platform`)
  return { os, arch }
}

// normalizeTarget maps a platform argument (os or os-arch) to the catalog's
// vocabulary: a substrate OS (linux, macos, windows) and a GOARCH. The legacy
// darwin spelling is accepted at the boundary.
export function normalizeTarget(raw) {
  const value = String(raw ?? '').trim().toLowerCase()
  if (value === '') return hostTarget()
  const parts = value.split(/[-_]/)
  const os = OS_ALIASES[parts[0]]
  if (!os) throw new Error(`unknown platform ${raw} (expected linux, macos or windows, optionally with -amd64 or -arm64)`)
  const arch = parts[1] ? ARCH_ALIASES[parts[1]] : hostTarget().arch
  if (!arch) throw new Error(`unknown platform architecture ${parts[1]} (expected amd64 or arm64)`)
  if (parts.length > 2) throw new Error(`unknown platform ${raw}`)
  return { os, arch }
}

export function platformKey(target) {
  return `${target.os}-${target.arch}`
}

// artifactFor selects the artifact for a target, exact OS/arch first, then the
// platform-agnostic wildcard — mirroring strategy.Component.ComponentForHost.
export function artifactFor(component, target) {
  let wildcard
  for (const artifact of component.artifacts ?? []) {
    const artifactOS = String(artifact.os ?? '').toLowerCase()
    const artifactArch = String(artifact.arch ?? '').toLowerCase()
    const osMatch = artifactOS === 'any' || artifactOS === target.os
    const archMatch = artifactArch === 'any' || artifactArch === target.arch
    if (!osMatch || !archMatch) continue
    if (artifactOS === target.os && artifactArch === target.arch) return artifact
    if (artifactOS === 'any' && artifactArch === 'any' && !wildcard) wildcard = artifact
  }
  return wildcard
}

// diskName resolves the on-disk name of a declared file for a target: a
// platform-agnostic name gains the Windows executable suffix, exactly as the Go
// resolver appends ".exe".
export function diskName(file, target) {
  if (target.os === 'windows' && !/\.[A-Za-z0-9]+$/.test(file)) return `${file}.exe`
  return file
}

// executableName names the launchable file for a component: the declared file
// whose stem matches the tool name, else the first file.
export function executableName(component, artifact, target) {
  const names = (artifact.files ?? []).map((file) => diskName(file, target))
  return names.find((name) => name.replace(/\.exe$/i, '') === component.name) ?? names[0]
}

function digestFile(path) {
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}

function isFile(path) {
  try {
    return statSync(path).isFile()
  } catch {
    return false
  }
}

// findProvisionedFile locates one declared file in a provisioned source tree:
// either <source>/<name> or <source>/<tool>/<name>.
function findProvisionedFile(source, tool, name) {
  for (const candidate of [join(source, name), join(source, tool, name)]) {
    if (isFile(candidate)) return candidate
  }
  return null
}

function missingFile(source, component, artifact, target) {
  for (const declared of artifact.files ?? []) {
    const name = diskName(declared, target)
    if (!findProvisionedFile(source, component.name, name)) return name
  }
  return null
}

export function loadLock(path = defaultLockPath) {
  if (!existsSync(path)) return { schema: LOCK_SCHEMA, platforms: {} }
  const lock = JSON.parse(readFileSync(path, 'utf8'))
  if (lock.schema !== LOCK_SCHEMA || typeof lock.platforms !== 'object') {
    throw new Error(`invalid host-tools lock: ${path}`)
  }
  return lock
}

// lockedToolNames returns the tools the reviewed lock pinned for one platform.
export function lockedToolNames(lock, target) {
  return Object.keys(lock?.platforms?.[platformKey(target)]?.tools ?? {})
}

// copyStaged copies the declared files for a component and records their
// digests. It throws when a declared file is absent from the source.
function copyStaged(component, artifact, target, source, into) {
  const missing = missingFile(source, component, artifact, target)
  if (missing) throw new Error(`provisioned source is missing ${missing} for ${component.name}`)
  const files = []
  for (const declared of artifact.files ?? []) {
    const name = diskName(declared, target)
    const to = join(into, name)
    copyFileSync(findProvisionedFile(source, component.name, name), to)
    if (target.os !== 'windows') chmodSync(to, 0o755)
    files.push({ name, sha256: digestFile(to), size_bytes: statSync(to).size })
  }
  return {
    files,
    executable: executableName(component, artifact, target),
    source: artifact.source ?? '',
    archive: artifact.archive ?? '',
    url: artifact.url ?? '',
    archive_sha256: artifact.sha256 ?? '',
    license: artifact.license ?? component.license ?? '',
    notice: component.notice ?? '',
  }
}

// stageHostTools copies host binaries for one target platform from a provisioned
// source into a managed directory and records their digests.
//
//   - development (requirePin false): stage every declared tool.
//   - release (requirePin true): stage exactly the tools the reviewed lock
//     pinned, enforce their digests, and leave every other declared tool
//     host-provided. An unreviewed binary is never shipped.
//
// It refuses an existing destination that is not a prior staging.
export function stageHostTools({ source, destination, platform, catalog, lock, requirePin = false } = {}) {
  const document = catalog ?? loadCatalog()
  const target = normalizeTarget(platform)
  const src = source ?? process.env.DEVICE_CONTROL_HOST_TOOLS_SRC
  if (!src) throw new Error('set DEVICE_CONTROL_HOST_TOOLS_SRC to the provisioned tools directory')
  if (!existsSync(src)) throw new Error(`provisioned tools directory does not exist: ${src}`)
  const dest = destination === undefined ? join(scenario, 'resources/host-tools') : resolve(destination)
  const lockDoc = requirePin ? lock ?? loadLock() : null
  const reviewed = requirePin ? lockedToolNames(lockDoc, target) : null
  if (requirePin && reviewed.length === 0) {
    throw new Error(`no reviewed pin for ${platformKey(target)}; run freeze on a reviewed staging before a release build`)
  }
  if (existsSync(dest)) {
    verifyHostTools(dest, { platform: target, catalog: document })
    rmSync(dest, { recursive: true, force: true })
  }
  mkdirSync(dirname(dest), { recursive: true })
  const temp = mkdtempSync(join(dirname(dest), '.build-host-tools-'))
  try {
    const release = { schema: RELEASE_SCHEMA, platform: target, release: requirePin, tools: {}, host_provided: [] }
    for (const component of hostToolComponents(document)) {
      const artifact = artifactFor(component, target)
      if (!artifact) {
        throw new Error(`${component.name} has no artifact for ${platformKey(target)}; the platform is unsupported`)
      }
      if (requirePin && !reviewed.includes(component.name)) {
        release.host_provided.push(component.name)
        continue
      }
      const tool = copyStaged(component, artifact, target, src, temp)
      if (requirePin) {
        const want = lockDoc.platforms[platformKey(target)].tools[component.name]?.files ?? {}
        for (const file of tool.files) {
          if (want[file.name] !== file.sha256) {
            throw new Error(`${file.name} is not the reviewed pin for ${platformKey(target)}; re-freeze on a reviewed staging`)
          }
        }
      }
      release.tools[component.name] = tool
    }
    if (Object.keys(release.tools).length === 0) {
      throw new Error(`the reviewed pin for ${platformKey(target)} names no stageable tool`)
    }
    writeFileSync(join(temp, 'release.json'), `${JSON.stringify(release, null, 2)}\n`, { mode: 0o644 })
    verifyHostTools(temp, { platform: target, catalog: document })
    renameSync(temp, dest)
    return dest
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
}

// verifyHostTools checks a staged directory against its own release manifest and
// the declared catalog: exactly the recorded tools and their platform files,
// each at its recorded digest, with no extra files.
export function verifyHostTools(root, { platform, catalog } = {}) {
  const document = catalog ?? loadCatalog()
  const release = JSON.parse(readFileSync(join(root, 'release.json'), 'utf8'))
  if (release.schema !== RELEASE_SCHEMA) throw new Error(`unexpected release schema ${release.schema}`)
  const target = platform === undefined ? release.platform : typeof platform === 'string' ? normalizeTarget(platform) : platform
  if (platformKey(target) !== platformKey(release.platform)) {
    throw new Error(`staged tree is for ${platformKey(release.platform)}, not ${platformKey(target)}`)
  }
  const byName = new Map(hostToolComponents(document).map((component) => [component.name, component]))
  const expected = []
  for (const [name, record] of Object.entries(release.tools ?? {})) {
    const component = byName.get(name)
    if (!component) throw new Error(`release names an undeclared tool ${name}`)
    const artifact = artifactFor(component, target)
    if (!artifact) throw new Error(`${name} has no artifact for ${platformKey(target)}`)
    const names = (artifact.files ?? []).map((file) => diskName(file, target)).sort()
    const recorded = (record.files ?? []).map((file) => file.name).sort()
    if (names.join(',') !== recorded.join(',')) {
      throw new Error(`unexpected files for ${name}: ${recorded.join(',')} (want ${names.join(',')})`)
    }
    for (const file of record.files) {
      const path = join(root, file.name)
      if (!existsSync(path)) throw new Error(`missing staged file ${file.name}`)
      if (digestFile(path) !== file.sha256) throw new Error(`digest mismatch for ${file.name}`)
      expected.push(file.name)
    }
  }
  if (expected.length === 0) throw new Error('the staged tree ships no tools')
  const extra = readdirSync(root).filter((name) => name !== 'release.json' && !expected.includes(name))
  if (extra.length) throw new Error(`unexpected staged files: ${extra.join(', ')}`)
  return release
}

// freezeHostTools records the provisioned digests for one platform into the
// reviewed lock, turning an unreviewed staging into a pin. A declared tool whose
// files are absent from the source is left unreviewed, so the operator controls
// exactly which bytes the lock authorizes.
export function freezeHostTools({ source, platform, catalog, lock, lockPath = defaultLockPath } = {}) {
  const document = catalog ?? loadCatalog()
  const target = normalizeTarget(platform)
  const src = source ?? process.env.DEVICE_CONTROL_HOST_TOOLS_SRC
  if (!src) throw new Error('set DEVICE_CONTROL_HOST_TOOLS_SRC to the provisioned tools directory')
  if (!existsSync(src)) throw new Error(`provisioned tools directory does not exist: ${src}`)
  const current = lock ?? loadLock(lockPath)
  const temp = mkdtempSync(join(dirname(src), '.freeze-host-tools-'))
  let pinned
  try {
    pinned = { tools: {} }
    for (const component of hostToolComponents(document)) {
      const artifact = artifactFor(component, target)
      if (!artifact) throw new Error(`${component.name} has no artifact for ${platformKey(target)}`)
      if (missingFile(src, component, artifact, target)) continue
      const tool = copyStaged(component, artifact, target, src, temp)
      pinned.tools[component.name] = { executable: tool.executable, files: Object.fromEntries(tool.files.map((file) => [file.name, file.sha256])) }
    }
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
  if (Object.keys(pinned.tools).length === 0) {
    throw new Error(`the provisioned source holds no files for ${platformKey(target)}`)
  }
  const updated = { schema: LOCK_SCHEMA, platforms: { ...current.platforms, [platformKey(target)]: pinned } }
  const paths = Object.keys(updated.platforms).sort()
  updated.platforms = Object.fromEntries(paths.map((key) => [key, updated.platforms[key]]))
  writeFileSync(lockPath, `${JSON.stringify(updated, null, 2)}\n`, { mode: 0o644 })
  return updated
}

// verifyLock checks a staged tree against the reviewed lock, so a release
// manifest cannot claim a pin the reviewed lock does not hold.
export function verifyLock(root, { platform, lock, lockPath = defaultLockPath } = {}) {
  const target = typeof platform === 'string' ? normalizeTarget(platform) : platform
  if (!target || !target.os) throw new Error('verifyLock requires a platform')
  const pinned = (lock ?? loadLock(lockPath)).platforms?.[platformKey(target)]
  if (!pinned) throw new Error(`no reviewed pin for ${platformKey(target)}`)
  const release = JSON.parse(readFileSync(join(root, 'release.json'), 'utf8'))
  for (const [tool, record] of Object.entries(release.tools ?? {})) {
    const want = pinned.tools?.[tool]?.files ?? {}
    for (const file of record.files ?? []) {
      if (want[file.name] !== file.sha256) throw new Error(`${file.name} does not match the reviewed pin for ${platformKey(target)}`)
    }
  }
  return release
}

function parseArgs(argv) {
  const flags = { command: argv[0], positional: [] }
  for (const arg of argv.slice(1)) {
    const match = /^--([^=]+)(?:=(.*))?$/.exec(arg)
    if (match) flags[match[1]] = match[2] ?? true
    else flags.positional.push(arg)
  }
  return flags
}

function run(argv) {
  const flags = parseArgs(argv)
  const platform = typeof flags.platform === 'string' ? flags.platform : undefined
  switch (flags.command) {
    case undefined:
    case 'stage':
      return stageHostTools({
        source: flags.positional[0], destination: flags.positional[1], platform,
        requirePin: flags['require-pin'] === true || flags['require-pin'] === 'true',
      })
    case 'verify':
      verifyHostTools(resolve(flags.positional[0] ?? join(scenario, 'resources/host-tools')), { platform })
      return flags.positional[0] ?? join(scenario, 'resources/host-tools')
    case 'freeze':
      freezeHostTools({ source: flags.positional[0], platform, lockPath: typeof flags.lock === 'string' ? flags.lock : undefined })
      return typeof flags.lock === 'string' ? flags.lock : defaultLockPath
    default:
      throw new Error(`unknown command ${flags.command} (expected stage, verify or freeze)`)
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  try {
    console.log(run(process.argv.slice(2)))
  } catch (error) {
    console.error(error.message)
    process.exit(1)
  }
}
