// The scenario serves dist while local builds are running. Keep Vite's
// destructive clean step inside a disposable sibling on the same filesystem.
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readdirSync, renameSync, rmSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../',import.meta.url))
const args = process.argv.slice(2)
const target = join(root,'dist')
const custom = args.some(arg => arg === '--outDir' || arg.startsWith('--outDir='))
const stage = custom ? null : mkdtempSync(join(root,'.vite-stage-'))

function publish(source, destination) {
  mkdirSync(destination,{recursive:true})
  for (const item of readdirSync(source,{withFileTypes:true})) {
    const file = join(source,item.name)
    const dest = join(destination,item.name)
    if (item.isDirectory()) publish(file,dest)
    else if (file !== join(stage,'index.html')) renameSync(file,dest)
  }
}

try {
  const result = spawnSync(process.execPath,[
    join(root,'node_modules/vite/bin/vite.js'),'build',...args,...(stage ? ['--outDir',stage] : []),
  ],{cwd:root,stdio:'inherit'})
  if (result.error) throw result.error
  if (result.status !== 0) process.exitCode = result.status ?? 1
  else if (stage) {
    const entry = join(stage,'index.html')
    if (!statSync(entry).size) throw new Error('Empty application entry')
    const assets = join(stage,'assets')
    const current = new Set(readdirSync(assets))
    publish(stage,target)
    renameSync(entry,join(target,'index.html'))
    // Keep recent lazy chunks for already open tabs, with bounded retention.
    const cutoff = Date.now() - 24*60*60*1000
    for (const name of readdirSync(join(target,'assets'))) {
      if (current.has(name) || !/-[\w-]{8}\./.test(name)) continue
      const file = join(target,'assets',name)
      const info = statSync(file,{throwIfNoEntry:false})
      if (info?.isFile() && info.mtimeMs < cutoff) rmSync(file,{force:true})
    }
  }
} finally {
  if (stage) rmSync(stage,{recursive:true,force:true})
}
