import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import postcss from 'postcss';

const fromConsumer = createRequire(resolve(process.cwd(), 'package.json'));
const repoRoot = resolve(fileURLToPath(new URL('.', import.meta.url)), '../../../../');
const tailwind = fromConsumer('@tailwindcss/postcss');
const compile = async (path, source) => postcss([tailwind()]).process(source ?? await readFile(path, 'utf8'), { from: path });
const selectors = ['.text-app-success', '.bg-app-success', '.text-app-muted-foreground'];
const assertSemanticColors = (css, label) => {
  for (const selector of selectors) assert.match(css, new RegExp(`${selector.replaceAll('.', '\\.')}\\s*\\{`), `${label} emits ${selector}`);
  assert.match(css, /--color-app-success:\s*var\(--color-success\)/, `${label} maps success to its RCL role`);
  assert.match(css, /--color-app-muted-foreground:\s*var\(--color-muted-foreground\)/, `${label} maps muted foreground to its RCL role`);
  assert.match(css, /color:\s*var\(--color-app-success\)/, `${label} utility reads the shared success variable`);
  assert.match(css, /background-color:\s*var\(--color-app-success\)/, `${label} background utility reads the shared success variable`);
  assert.match(css, /color:\s*var\(--color-app-muted-foreground\)/, `${label} utility reads the shared muted foreground variable`);
};

const fixturePath = resolve(repoRoot, 'scenarios/react-component-library/ui/tailwind-v4/fixture.css');
const secretsPath = resolve(repoRoot, 'scenarios/secrets-manager/ui/src/styles.css');
const fixtureInput = (await readFile(fixturePath, 'utf8'))
  .replace('@import "tailwindcss";', `@import "${resolve(process.cwd(), 'node_modules/tailwindcss/index.css')}";`)
  .replace('../src/theme/tailwind-v4.css', resolve(repoRoot, 'scenarios/react-component-library/ui/src/theme/tailwind-v4.css'))
  .replace('./consumer.tsx', resolve(repoRoot, 'scenarios/react-component-library/ui/tailwind-v4/consumer.tsx'));
const fixture = await compile(fixturePath, fixtureInput);
const secrets = await compile(secretsPath);
assertSemanticColors(fixture.css, 'Tailwind 4 fixture');
assertSemanticColors(secrets.css, 'Secrets Manager');
console.log('PASS: Tailwind 4 fixture and Secrets Manager emit all RCL semantic app color utilities');
