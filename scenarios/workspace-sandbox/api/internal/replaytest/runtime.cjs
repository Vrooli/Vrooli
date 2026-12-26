'use strict'

// Owner-provided tiny TypeScript replay harness. It loads candidate source
// through the pinned esbuild files mounted read-only by Workspace Sandbox.
const path = require('node:path')
const Module = require('node:module')
const assert = require('node:assert/strict')
const esbuild = require(process.env.F9_REPLAY_ESBUILD_API)
const results = []
const pending = []
const source = process.env.REPLAY_SOURCE

function loadTS(relative, options = {}) {
  const filename = path.resolve(source, relative)
  if (!filename.startsWith(path.resolve(source) + path.sep)) throw new Error('Source escaped sealed workspace')
  const built = esbuild.buildSync({
    entryPoints: [filename], bundle: true, platform: 'node', format: 'cjs',
    write: false, logLevel: 'silent', packages: 'external', ...options,
  })
  const loaded = new Module(filename, module)
  loaded.filename = filename
  loaded.paths = Module._nodeModulePaths(path.dirname(filename))
  loaded._compile(built.outputFiles[0].text, filename)
  return loaded.exports
}

function test(name, run) {
  const task = (async () => {
  try {
    await run()
    results.push({ name, status: 'pass' })
    console.log('PASS ' + name)
  } catch (error) {
    results.push({ name, status: 'fail', errorName: error && error.name, error: String(error && (error.stack || error)) })
    console.log('FAIL ' + name + '\n' + (error && (error.stack || error)))
  }
  })()
  pending.push(task)
  return task
}

async function finish() {
  await Promise.all(pending)
  const failures = results.filter(result => result.status === 'fail')
  console.log('BOUNTY_RESULT:' + JSON.stringify({ total: results.length, passed: results.length - failures.length, failed: failures.length, tests: results }))
  process.exitCode = failures.length ? 1 : 0
}

module.exports = { loadTS, assert, test, finish, source }
