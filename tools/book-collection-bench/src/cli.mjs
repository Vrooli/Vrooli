#!/usr/bin/env node
import { readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { createMetadataFixture, writeMetadataFixture } from './generate-fixture.mjs';
import { buildMechanicalLoadDataset, validateFixture, validateReleaseManifest } from './manifest.mjs';

function args(argv) {
  const [command, ...rest] = argv;
  const options = {};
  for (let i = 0; i < rest.length; i += 1) {
    if (rest[i].startsWith('--')) options[rest[i].slice(2)] = rest[++i];
    else if (!options.input) options.input = rest[i];
    else throw new Error(`unexpected argument: ${rest[i]}`);
  }
  return { command, options };
}

const { command, options } = args(process.argv.slice(2));
try {
  if (command === 'fixture') {
    const count = Number(options.count ?? 500);
    const out = options.out;
    if (!out) throw new Error('fixture requires --out PATH');
    const fixture = await writeMetadataFixture(count, out);
    await validateFixture(fixture);
    process.stdout.write(`${JSON.stringify({ result: 'ok', count, visualEvidence: false, output: out })}\n`);
  } else if (command === 'validate-fixture') {
    if (!options.input) throw new Error('validate-fixture requires PATH');
    const fixture = JSON.parse(await readFile(options.input, 'utf8'));
    process.stdout.write(`${JSON.stringify(await validateFixture(fixture))}\n`);
  } else if (command === 'validate-release') {
    if (!options.input || !options['assets-root']) throw new Error('validate-release requires MANIFEST --assets-root ROOT');
    const manifestPath = path.resolve(options.input);
    const manifest = JSON.parse(await readFile(manifestPath, 'utf8'));
    const validated = await validateReleaseManifest(manifest, { manifestPath, assetsRoot: path.resolve(options['assets-root']) });
    if (options.out) await writeFile(options.out, `${JSON.stringify(validated, null, 2)}\n`, { flag: 'wx' });
    process.stdout.write(`${JSON.stringify({ result: 'release-index-and-covers-verified', count: validated.count, releaseIndexSha256: validated.releaseIndex.sha256, visualEvidence: true, output: options.out ?? null })}\n`);
  } else if (command === 'mechanical-load') {
    if (!options.input || !options['assets-root'] || !options.out) throw new Error('mechanical-load requires MANIFEST --assets-root ROOT --count N --out FILE');
    const manifestPath = path.resolve(options.input);
    const manifest = JSON.parse(await readFile(manifestPath, 'utf8'));
    const validated = await validateReleaseManifest(manifest, { manifestPath, assetsRoot: path.resolve(options['assets-root']) });
    const dataset = buildMechanicalLoadDataset(validated, Number(options.count ?? 500));
    await writeFile(options.out, `${JSON.stringify(dataset, null, 2)}\n`, { flag: 'wx' });
    process.stdout.write(`${JSON.stringify({ result: 'ok', itemCount: dataset.itemCount, realBookCount: dataset.realBookCount, candidateCount: dataset.candidateCount, uniqueCoverAssetCount: dataset.uniqueCoverAssetCount, operatorReviewEligible: dataset.operatorReviewEligible, output: options.out })}\n`);
  } else if (command === 'tasks') {
    const fixture = createMetadataFixture(Number(options.count ?? 500));
    const first = fixture.items[0];
    const last = fixture.items.at(-1);
    process.stdout.write(`${JSON.stringify({
      result: 'plan-only',
      visualEvidence: false,
      tasks: [
        { id: 'exact-title-find', targetId: first.id, query: first.title },
        { id: 'non-leading-token-find', targetId: last.id, query: last.title.slice(last.title.indexOf('token-')) },
      ],
    }, null, 2)}\n`);
  } else {
    process.stderr.write('Usage: node src/cli.mjs fixture --count 500 --out FILE | validate-fixture FILE | validate-release MANIFEST --assets-root ROOT [--out FILE] | mechanical-load MANIFEST --assets-root ROOT --count 500 --out FILE | tasks --count 500\n');
    process.exitCode = 2;
  }
} catch (error) {
  process.stderr.write(`${error.message}\n`);
  process.exitCode = 1;
}
