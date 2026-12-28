import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const from = (...path) => join(root, 'src', ...path);
const to = (...path) => join(root, 'dist', ...path);
rmSync(to(), { recursive: true, force: true });
const result = spawnSync('pnpm', ['exec', 'tsc', '-p', 'tsconfig.json'], {
  cwd: root,
  stdio: 'inherit',
});
if (result.status !== 0) process.exit(result.status ?? 1);
mkdirSync(to(), { recursive: true });
// System Monitor still draws the legacy panels from the same stylesheet.
writeFileSync(to('styles.css'), `${readFileSync(from('styles.css'), 'utf8')}\n${readFileSync(from('legacy', 'styles.css'), 'utf8')}`);
cpSync(from('hw'), to('hw'), { recursive: true });
