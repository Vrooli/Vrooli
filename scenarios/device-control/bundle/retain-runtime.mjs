#!/usr/bin/env node
// Stage only declared, already built runtime artifacts. The lifecycle owner
// validates the dependency graph, captures the bytes and verifies the release.
// No install, launch, release selection or modification to the serving tree.
import { execFileSync } from 'node:child_process'
import { cpSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readlinkSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { createRequire, isBuiltin } from 'node:module'
import { delimiter, dirname, isAbsolute, join, relative, resolve, sep } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const scenario = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const repo = resolve(scenario, '../..')
const env = { ...process.env, PATH: dirname(process.execPath) + delimiter + process.env.PATH }

function checkPath(root, target) {
  const rel = relative(root, target)
  if (rel === '..' || rel.startsWith('..' + sep) || rel === '') throw new Error('runtime artifact escapes its root')
  return rel
}

function copy(root, stage, file, allow = () => true) {
  const dest = join(stage, checkPath(root, file))
  mkdirSync(dirname(dest), { recursive: true })
  cpSync(file, dest, {
    recursive: true, verbatimSymlinks: true, force: false, errorOnExist: true,
    filter(path) {
      const rel = checkPath(root, path)
      if (/(^|\/)(?:\.env(?:\.[^/]*)?|credentials|secrets|\.git)(\/|$)/.test(rel)) throw new Error('unexpected private runtime file')
      if (/(^|\/)\.bin(\/|$)/.test(rel)) return false
      if (!lstatSync(path).isSymbolicLink()) return true
      // pnpm keeps links to absent optional packages for other platforms.
      // Required modules remain subject to lifecycle graph validation.
      if (!existsSync(path)) return false
      if (isAbsolute(readlinkSync(path))) throw new Error('runtime requires relocatable relative links')
      const target = realpathSync(path)
      checkPath(root, target)
      return allow(target)
    },
  })
}

// The frontend assets already include their client-side code. Ask the
// existing driver compiler which packages remain external in each server.
// Preserve executable bytes and constrain the staged package scope to those
// imports. No build-time generated clients or development trees belong here.
function runtimeImports(root, stage, dir, variant) {
  const cwd = dirname(dir)
  const service = JSON.parse(readFileSync(join(root, '.vrooli/service.json')))
  const component = service.components[relative(root, cwd)]
  const command = component.run.argv[1]
  const entry = command.startsWith('{{bin.')
    ? relative(cwd, join(root, component.build.output.replaceAll('{variant}', variant)))
    : command
  return stagedImports(root, stage, dir, entry)
}

export function stagedImports(root, stage, dir, entry) {
  const { buildSync } = createRequire(join(root, 'playwright-driver/package.json'))('esbuild')
  const cwd = dirname(dir)
  const { name, type, version, dependencies } = JSON.parse(readFileSync(join(cwd, 'package.json')))
  const out = join(stage, relative(root, cwd))
  const { metafile, warnings } = buildSync({
    absWorkingDir: out, entryPoints: [entry], platform: 'node', bundle: true,
    packages: 'external', write: false, metafile: true, logLevel: 'silent',
  })
  if (warnings.length) throw new Error('unresolved server dependency in ' + name)
  const scope = { name, version, type, dependencies: {} }
  for (const path of Object.keys(metafile.inputs)) {
    checkPath(cwd, resolve(cwd, path))
    if (!existsSync(join(out, path))) throw new Error('missing retained server module ' + path)
  }
  for (const { path } of Object.values(metafile.outputs).flatMap(output => output.imports)) {
    if (isBuiltin(path)) continue
    const pkg = path.split('/').slice(0, path.startsWith('@') ? 2 : 1).join('/')
    if (!Object.hasOwn(dependencies, pkg)) throw new Error('undeclared server dependency ' + pkg)
    scope.dependencies[pkg] = dependencies[pkg]
  }
  writeFileSync(join(out, 'package.json'), JSON.stringify(scope, null, 2) + '\n', { flag: 'wx' })
  return Object.keys(scope.dependencies)
}

// Follow the installed pnpm links. The package listing can omit peers
// resolved against a direct workspace dependency. Walk the actual slots
// and preserve their relative links, including aliases and peer versions.
export function copyProductionModules(root, stage, dir, required) {
  const store = join(dir, '.pnpm')
  const selected = new Set()
  const include = path => {
    const slot = checkPath(store, path).split(sep)[0]
    if (slot === 'node_modules') throw new Error('unsupported hoisted package outside a resolved pnpm slot')
    selected.add(slot)
    return true
  }
  for (const name of required) {
    const link = join(dir, name)
    if (!lstatSync(link).isSymbolicLink() || !existsSync(link)) throw new Error('missing pnpm link for ' + name)
    copy(root, stage, link, include)
  }
  // Set iteration also visits newly discovered links once each.
  for (const key of selected) copy(root, stage, join(store, key), include)
  console.error(`Staged ${selected.size} production packages in ${relative(root, dir)}`)
}

const retainedSettings = ['settings/config.json', 'settings/config.schema.json']

// Lifecycle excludes .vrooli from retained payloads. Copy only the reviewed
// schema and typed, non-sensitive overrides to a dedicated release path.
export function stageSettings(root, stage) {
  const input = name => {
    const path = join(root, '.vrooli', name)
    if (realpathSync(path) !== path || !lstatSync(path).isFile()) throw new Error('settings require regular files')
    return readFileSync(path)
  }
  const schema = input('config.schema.json')
  if (!schema.equals(readFileSync(join(scenario, '.vrooli/config.schema.json')))) throw new Error('unreviewed runtime settings schema')
  const config = input('config.json')
  const declared = JSON.parse(schema).settings
  const { settings, ...other } = JSON.parse(config)
  if (Object.keys(other).length || ![1, 2].includes(settings?.verification_local_slots) ||
      typeof settings.verification_require_lease !== 'boolean') throw new Error('missing or invalid verification policy')
  for (const [key, value] of Object.entries(settings)) {
    if (!Object.hasOwn(declared, key) || !['number', 'boolean'].includes(typeof value)) throw new Error('unsupported retained setting')
  }
  mkdirSync(join(stage, 'settings'), { recursive: true })
  for (const [i, file] of [config, schema].entries()) writeFileSync(join(stage, retainedSettings[i]), file, { flag: 'wx' })
}

export function stageRuntime(source, variant, stage) {
  if (!/^[a-z0-9][a-z0-9-]{0,63}$/.test(variant)) throw new Error('supply an explicit release variant')
  const root = realpathSync(source)
  const manifest = JSON.parse(readFileSync(join(root, '.vrooli/runtime-release.json')))
  const worker = 'verification/runtime/{variant}'
  if (!manifest.paths.includes(worker)) throw new Error('runtime declaration must include the verification worker')
  if (!retainedSettings.every(name => manifest.paths.includes(name))) throw new Error('runtime declaration must include settings')
  stageSettings(root, stage)
  const modules = []
  for (const entry of manifest.paths) {
    if (entry === worker || retainedSettings.includes(entry) || entry.endsWith('/package.json')) continue
    const file = resolve(root, entry.replaceAll('{variant}', variant))
    checkPath(root, file)
    if (realpathSync(file) !== file) throw new Error('runtime entry must be a real file or directory')
    if (entry.endsWith('/node_modules')) modules.push(file)
    else copy(root, stage, file)
  }
  for (const dir of modules) copyProductionModules(root, stage, dir, runtimeImports(root, stage, dir, variant))
  execFileSync('go', ['run', './scenarios/device-control/verification/assets/stage', '--recording', '--variant', variant, '--out', stage], {
    cwd: repo, env, stdio: ['ignore', 2, 2],
  })
}

function retain(variant, source) {
  if (!variant) throw new Error('use make retain-runtime VARIANT=... for the serving instance')
  const root = realpathSync(source || scenario)
  const address = variant === 'live' ? 'device-control' : 'device-control@' + variant
  const stage = mkdtempSync(join(tmpdir(), 'device-control-runtime-'))
  try {
    stageRuntime(root, variant, stage)
    const run = (...args) => JSON.parse(execFileSync('vrooli', ['scenario', ...args, '--json'], { cwd: repo, env, stdio: ['ignore','pipe','inherit'] }))
    const release = run('capture-runtime', address, '--path', root, '--artifact-dir', stage)
    const verified = run('verify-runtime', address, release.ID)
    if (verified.ID !== release.ID || verified.Variant !== variant || verified.SourceDir !== root) throw new Error('unexpected release identity')
    console.log(JSON.stringify(verified, null, 2))
  } finally {
    rmSync(stage, { recursive: true, force: true })
  }
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  try { retain(process.argv[2], process.argv[3]) }
  catch (err) { console.error(err.message); process.exitCode = 1 }
}
