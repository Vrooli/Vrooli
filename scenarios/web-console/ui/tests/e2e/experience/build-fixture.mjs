// Each scenario resolves its own Vite and dependencies. Never load an adopter's server plugins.
import {createRequire} from 'node:module'
import {pathToFileURL} from 'node:url'
import {packetDrafts, browserWarning} from '../archive-drafts.mjs'

const [, , outDir, target] = process.argv
if (!outDir || !['archive', 'console', 'hub'].includes(target)) throw Error('Use stream-recovery.py --experience')
const vite = createRequire(process.cwd() + '/package.json').resolve('vite/package.json')
const {build, normalizePath} = await import(new URL('dist/node/index.js', pathToFileURL(vite)))
export const root = normalizePath(process.cwd())
export const entry = root + '/review.jsx'
export const hub = target === 'hub'
const draft = hub && process.env.WC_DRAWER_DRAFT === '1'

export function buildFixture(plugin) {
  return build({
    configFile: false, publicDir: false, logLevel: 'error', esbuild: {jsx: 'automatic'},
    resolve: {alias: draft ? packetDrafts : {}, dedupe: ["lucide-react", "react", "react-dom", "@vrooli/react-component-library", '@tanstack/react-query']},
    build: {
      outDir, target: 'esnext', minify: false, cssCodeSplit: false,
      rollupOptions: {
        input: entry,
        output: {entryFileNames: 'app.js', assetFileNames: '[name][extname]'},
        onwarn: browserWarning,
      },
    },
    plugins: [plugin],
  })
}
