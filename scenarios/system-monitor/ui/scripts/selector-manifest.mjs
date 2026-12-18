import { resolve } from 'node:path';
import { exportSelectorManifest } from '../../../../packages/ui-selectors/src/export.mjs';

const root = resolve(process.cwd(), '..');
const check = process.argv.includes('--check');
const manifest = await exportSelectorManifest({ root, check });
console.log(`${check ? 'Verified' : 'Wrote'} ${manifest}`);
