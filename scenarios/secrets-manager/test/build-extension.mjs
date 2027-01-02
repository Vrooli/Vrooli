// Materialise the MV3 sources for a private unpacked build. Release metadata
// belongs to scenario-to-extension and is never overwritten here.
import { readFileSync, writeFileSync, cpSync, mkdirSync } from 'node:fs';
import { resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const destination = process.argv[2];
if (!destination) throw new Error('Provide a new output directory.');
mkdirSync(destination);
const source = resolve(root, 'extension');
const brand = readFileSync(resolve(root, 'name.txt'), 'utf8').trim();
const manifest = JSON.parse(readFileSync(resolve(source, 'manifest.json')));
Object.assign(manifest, {
  name: brand,
  description: 'Use your vault on a site you choose.',
  version: JSON.parse(readFileSync(resolve(source, 'release.json'))).version,
});
manifest.action.default_title = brand;
for (const file of ['popup.js', 'popup.css', 'background.js', 'content.js', 'fonts', 'lib', 'owner-icon.svg', 'vrooli-extension.json']) {
  cpSync(resolve(source, file), resolve(destination, file), {
    recursive: true,
    filter: (path) => !path.endsWith('.test.js'),
  });
}
writeFileSync(
  resolve(destination, 'popup.html'),
  readFileSync(resolve(source, 'popup.html'), 'utf8').replaceAll('{{APP_NAME}}', brand),
);
writeFileSync(resolve(destination, 'manifest.json'), JSON.stringify(manifest, null, 2));
