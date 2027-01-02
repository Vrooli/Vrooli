'use strict'

const { createHash, randomUUID, timingSafeEqual } = require('node:crypto')
const { constants, promises: fs } = require('node:fs')
const path = require('node:path')

const RECORD_ENV = 'VROOLI_DESKTOP_REPAIR_RECORD'
const DIGEST_ENV = 'VROOLI_DESKTOP_REPAIR_SHA256'
const OUTPUT_NAME = 'installerRepair.nsh'
const MAX_RECORD_BYTES = 16 * 1024
const MAX_ICON_BYTES = 8 * 2 ** 20
const DIGEST = /^[a-f0-9]{64}$/
const ENV_DIGEST = /^(?:sha256:)?([a-f0-9]{64})$/
const SEMVER = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*)(?:\.(?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*))*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$/
const FIELDS = [
  'schema', 'appId', 'productFilename', 'version',
  'fileListSha256', 'removalSha256', 'iconSha256', 'iconBytes',
]

function fail(message) {
  throw new Error('Invalid desktop installer repair request: ' + message)
}

function isRequested(env) {
  return env !== undefined && (
    Object.prototype.hasOwnProperty.call(env, RECORD_ENV) ||
    Object.prototype.hasOwnProperty.call(env, DIGEST_ENV)
  )
}

// Flat strict JSON: bounded, UTF-8, no duplicate keys, trailing data, nested
// values, comments or non-JSON numbers. The repair record is a binding only.
function parseRecord(bytes) {
  if (!Buffer.isBuffer(bytes) || bytes.length === 0 || bytes.length > MAX_RECORD_BYTES) {
    fail('record file size is outside the allowed bound')
  }
  if (bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf) fail('record file has a byte order mark')
  let text
  try {
    text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes)
  } catch {
    fail('record file is not valid UTF-8')
  }
  let index = 0
  const skip = () => {
    while (index < text.length && ' \t\r\n'.includes(text[index])) index++
  }
  const parseString = () => {
    if (text[index] !== '"') fail('record field name or value is not a string')
    index++
    let value = ''
    while (index < text.length) {
      const ch = text[index++]
      if (ch === '"') return value
      if (ch === '\\') {
        if (index >= text.length) fail('record string escape is incomplete')
        const escaped = text[index++]
        const simple = { '"': '"', '\\': '\\', '/': '/', b: '\b', f: '\f', n: '\n', r: '\r', t: '\t' }
        if (Object.prototype.hasOwnProperty.call(simple, escaped)) {
          value += simple[escaped]
        } else if (escaped === 'u') {
          const hex = text.slice(index, index + 4)
          if (!/^[0-9a-fA-F]{4}$/.test(hex)) fail('record string escape is invalid')
          value += String.fromCharCode(parseInt(hex, 16))
          index += 4
        } else {
          fail('record string escape is invalid')
        }
      } else {
        if (ch.charCodeAt(0) < 0x20) fail('record string contains a control character')
        value += ch
      }
    }
    fail('record string is unterminated')
  }
  const parseValue = () => {
    if (text[index] === '"') return parseString()
    const match = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/.exec(text.slice(index))
    if (!match) fail('record contains an unsupported value')
    index += match[0].length
    if (!/^[1-9][0-9]*$/.test(match[0])) fail('record integer is not canonical')
    return Number(match[0])
  }

  skip()
  if (text[index] !== '{') fail('record must be a JSON object')
  index++
  skip()
  const values = Object.create(null)
  const seen = new Set()
  if (text[index] !== '}') {
    for (;;) {
      skip()
      const key = parseString()
      if (seen.has(key)) fail('record contains a duplicate field')
      seen.add(key)
      skip()
      if (text[index] !== ':') fail('record field separator is missing')
      index++
      skip()
      values[key] = parseValue()
      skip()
      if (text[index] === ',') {
        index++
        continue
      }
      if (text[index] !== '}') fail('record object is malformed')
      break
    }
  }
  index++
  skip()
  if (index !== text.length) fail('record has trailing data')

  if (seen.size !== FIELDS.length || FIELDS.some(field => !seen.has(field))) {
    fail('record fields do not match the exact schema')
  }
  if (values.schema !== 'desktop-installer-repair/v1') fail('record schema is not supported')
  for (const field of ['appId', 'productFilename', 'version']) {
    if (typeof values[field] !== 'string' || values[field].length === 0 || values[field].length > 256 ||
        /[\u0000-\u001f\u007f]/.test(values[field])) {
      fail('record ' + field + ' must be a bounded single-line string')
    }
  }
  for (const field of ['fileListSha256', 'removalSha256', 'iconSha256']) {
    if (typeof values[field] !== 'string' || !DIGEST.test(values[field])) {
      fail('record ' + field + ' must be a canonical sha256 digest')
    }
  }
  if (typeof values.iconBytes !== 'number' || !Number.isSafeInteger(values.iconBytes) ||
      values.iconBytes <= 0 || values.iconBytes > MAX_ICON_BYTES) {
    fail('record iconBytes must be a bounded positive integer')
  }
  if (/[\\/]/.test(values.productFilename)) {
    fail('record productFilename must be a filename')
  }
  return values
}

function parseVersion(value) {
  if (typeof value !== 'string' || value.length > 128 || !SEMVER.test(value)) return null
  const match = SEMVER.exec(value)
  const numeric = part => BigInt(part)
  const pre = match[4] === undefined ? [] : match[4].split('.')
  return { core: [numeric(match[1]), numeric(match[2]), numeric(match[3])], pre }
}

function compareVersions(left, right) {
  for (let i = 0; i < 3; i++) {
    if (left.core[i] !== right.core[i]) return left.core[i] < right.core[i] ? -1 : 1
  }
  if (left.pre.length === 0 || right.pre.length === 0) {
    return left.pre.length === right.pre.length ? 0 : left.pre.length === 0 ? 1 : -1
  }
  const length = Math.min(left.pre.length, right.pre.length)
  for (let i = 0; i < length; i++) {
    const a = left.pre[i], b = right.pre[i]
    if (a === b) continue
    const aNumeric = /^[0-9]+$/.test(a), bNumeric = /^[0-9]+$/.test(b)
    if (aNumeric && bNumeric) return BigInt(a) < BigInt(b) ? -1 : 1
    if (aNumeric !== bNumeric) return aNumeric ? -1 : 1
    return a < b ? -1 : 1
  }
  return left.pre.length === right.pre.length ? 0 : left.pre.length < right.pre.length ? -1 : 1
}

function validateIdentity(record, packager) {
  const appInfo = packager && packager.appInfo
  if (!appInfo || record.appId !== appInfo.id || record.productFilename !== appInfo.productFilename) {
    fail('record identity does not match the current application')
  }
  const previous = parseVersion(record.version)
  const current = parseVersion(appInfo.version)
  if (!previous || !current) fail('repair versions must use strict semantic versioning')
  if (compareVersions(previous, current) >= 0) fail('repair version must precede the current version')
}

function render(record) {
  return [
    '!define RepairVersion "' + record.version + '"',
    '!define RepairFileList "' + record.fileListSha256 + '"',
    '!define RepairRemoval "' + record.removalSha256 + '"',
    '!define RepairIcon "' + record.iconSha256 + '"',
    '!define RepairIconBytes ' + record.iconBytes,
  ].join('\n') + '\n'
}

function absoluteCleanPath(value, label) {
  if (typeof value !== 'string' || value.length === 0 || value.length > 4096 ||
      value.includes('\0') || !path.isAbsolute(value) || path.normalize(value) !== value) {
    fail(label + ' must be an absolute normalized path')
  }
  return value
}

function contains(root, target) {
  const relative = path.relative(root, target)
  return relative === '' || (!relative.startsWith('..' + path.sep) && relative !== '..' && !path.isAbsolute(relative))
}

async function assertNoLinks(target) {
  const parsed = path.parse(target)
  let current = parsed.root
  const rootEntry = await fs.lstat(current)
  if (rootEntry.isSymbolicLink() || !rootEntry.isDirectory()) fail('filesystem root is unsafe')
  for (const segment of target.slice(parsed.root.length).split(path.sep).filter(Boolean)) {
    current = path.join(current, segment)
    const entry = await fs.lstat(current)
    if (entry.isSymbolicLink()) fail('path contains a symbolic link')
  }
}

async function readRecord(recordPath) {
  const before = await fs.lstat(recordPath)
  if (!before.isFile() || before.isSymbolicLink() || before.nlink !== 1 ||
      before.size <= 0 || before.size > MAX_RECORD_BYTES) {
    fail('record must be a regular file with bounded size and no links')
  }
  const flags = constants.O_RDONLY | (constants.O_NOFOLLOW || 0)
  let handle
  try {
    handle = await fs.open(recordPath, flags)
    const opened = await handle.stat()
    if (!opened.isFile() || opened.dev !== before.dev || opened.ino !== before.ino ||
        opened.size !== before.size || opened.nlink !== 1) {
      fail('record changed while being opened')
    }
    const buffer = Buffer.alloc(MAX_RECORD_BYTES + 1)
    let total = 0
    for (;;) {
      const { bytesRead } = await handle.read(buffer, total, buffer.length - total, total)
      if (!bytesRead) break
      total += bytesRead
      if (total > MAX_RECORD_BYTES) fail('record file size is outside the allowed bound')
    }
    if (total !== before.size) fail('record changed while being read')
    const after = await handle.stat()
    const pathAfter = await fs.lstat(recordPath)
    if (after.dev !== before.dev || after.ino !== before.ino || after.size !== before.size ||
        after.mtimeMs !== before.mtimeMs || after.ctimeMs !== before.ctimeMs ||
        pathAfter.dev !== before.dev || pathAfter.ino !== before.ino) {
      fail('record changed while being read')
    }
    return buffer.subarray(0, total)
  } finally {
    if (handle) await handle.close()
  }
}

function matchesDigest(expected, actual) {
  const match = typeof expected === 'string' ? ENV_DIGEST.exec(expected) : null
  if (!match) return false
  return timingSafeEqual(Buffer.from(match[1], 'hex'), Buffer.from(actual, 'hex'))
}

async function loadRepairRecord({ packager, appOutDir, env }) {
  const recordPath = env[RECORD_ENV]
  const expected = env[DIGEST_ENV]
  if (typeof recordPath !== 'string' || typeof expected !== 'string' || expected.length === 0) {
    fail('both repair environment variables must be set to non-empty values')
  }
  const clean = absoluteCleanPath(recordPath, 'repair record path')
  const resources = packager && packager.info && packager.info.buildResourcesDir
  if (typeof resources !== 'string' || !path.isAbsolute(resources)) fail('build resources directory is missing')
  const resourcesDir = path.normalize(resources)
  const projectValue = (packager && typeof packager.projectDir === 'string' && packager.projectDir) ||
    (packager && packager.info && typeof packager.info.projectDir === 'string' && packager.info.projectDir) ||
    path.dirname(resourcesDir)
  const projectDir = path.resolve(projectValue)
  if (typeof appOutDir !== 'string' || !path.isAbsolute(appOutDir)) fail('application output directory is missing')
  const outputDir = path.resolve(appOutDir)
  try {
    await assertNoLinks(clean)
  } catch (error) {
    if (error && error.code === 'ENOENT') fail('repair record file does not exist')
    throw error
  }
  const realRecord = await fs.realpath(clean)
  const realProject = await fs.realpath(projectDir)
  const realOutput = await fs.realpath(outputDir)
  if (realRecord !== clean) fail('repair record path contains a symbolic link')
  if (contains(realProject, realRecord)) fail('repair record must be outside the generated project')
  if (contains(realOutput, realRecord)) fail('repair record must be outside the application tree')
  const bytes = await readRecord(clean)
  const hash = createHash('sha256').update(bytes).digest('hex')
  if (!matchesDigest(expected, hash)) fail('repair record digest does not match')
  const record = parseRecord(bytes)
  validateIdentity(record, packager)
  return record
}

async function safeOutputPaths(packager) {
  const resources = packager && packager.info && packager.info.buildResourcesDir
  const resourcesDir = absoluteCleanPath(resources, 'build resources directory')
  const projectValue = (packager && typeof packager.projectDir === 'string' && packager.projectDir) ||
    (packager && packager.info && typeof packager.info.projectDir === 'string' && packager.info.projectDir) ||
    path.dirname(resourcesDir)
  const projectDir = path.resolve(projectValue)
  let resourcesStat, projectStat
  try {
    resourcesStat = await fs.lstat(resourcesDir)
    projectStat = await fs.lstat(projectDir)
  } catch (error) {
    if (error && error.code === 'ENOENT') return null
    throw error
  }
  if (resourcesStat.isSymbolicLink() || !resourcesStat.isDirectory()) fail('build resources directory is unsafe')
  if (projectStat.isSymbolicLink() || !projectStat.isDirectory()) fail('generated project directory is unsafe')
  if (!contains(projectDir, resourcesDir) || path.resolve(resourcesDir) === path.resolve(projectDir)) {
    fail('build resources directory is outside the generated project')
  }
  const relative = path.relative(projectDir, resourcesDir)
  let current = projectDir
  for (const segment of relative.split(path.sep).filter(Boolean)) {
    current = path.join(current, segment)
    const entry = await fs.lstat(current)
    if (entry.isSymbolicLink()) fail('build resources path contains a symbolic link')
    if (current !== resourcesDir && !entry.isDirectory()) fail('build resources directory is unsafe')
  }
  const realProject = await fs.realpath(projectDir)
  const realResources = await fs.realpath(resourcesDir)
  if (!contains(realProject, realResources) || realResources === realProject) {
    fail('build resources directory is outside the generated project')
  }
  return { resourcesDir, target: path.join(resourcesDir, OUTPUT_NAME) }
}

async function existingTarget(target) {
  let stat
  try {
    stat = await fs.lstat(target)
  } catch (error) {
    if (error && error.code === 'ENOENT') return null
    throw error
  }
  if (stat.isSymbolicLink() || !stat.isFile() || stat.nlink !== 1) {
    fail('repair record output path is unsafe')
  }
  return stat
}

async function clearInstallerRepair({ packager }) {
  const resources = packager && packager.info && packager.info.buildResourcesDir
  if (typeof resources !== 'string' || !path.isAbsolute(resources) ||
      resources.includes('\0') || path.normalize(resources) !== resources) return
  const paths = await safeOutputPaths(packager)
  if (!paths) return
  if (await existingTarget(paths.target)) await fs.unlink(paths.target)
}

async function prepareInstallerRepair({ packager, appOutDir, env }) {
  if (!isRequested(env)) {
    await clearInstallerRepair({ packager })
    return null
  }
  const record = await loadRepairRecord({ packager, appOutDir, env })
  const paths = await safeOutputPaths(packager)
  if (!paths) fail('build resources directory does not exist')
  await existingTarget(paths.target)
  const contents = Buffer.from(render(record), 'utf8')
  const temporary = paths.target + '.' + randomUUID()
  let handle
  try {
    handle = await fs.open(temporary, 'wx', 0o600)
    await handle.writeFile(contents)
    await handle.sync()
    await handle.close()
    handle = null
    await fs.rename(temporary, paths.target)
  } catch (error) {
    if (handle) await handle.close().catch(() => {})
    await fs.unlink(temporary).catch(() => {})
    throw error
  }
  return paths.target
}

module.exports = {
  RECORD_ENV,
  DIGEST_ENV,
  OUTPUT_NAME,
  MAX_RECORD_BYTES,
  MAX_ICON_BYTES,
  isRequested,
  parseRecord,
  parseVersion,
  compareVersions,
  validateIdentity,
  render,
  loadRepairRecord,
  prepareInstallerRepair,
  clearInstallerRepair,
}
