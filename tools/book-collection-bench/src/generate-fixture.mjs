import { writeFile } from 'node:fs/promises';
import { FIXTURE_SCHEMA } from './manifest.mjs';

export function createMetadataFixture(count) {
  if (!Number.isInteger(count) || count < 1 || count > 10_000) throw new Error('fixture count must be an integer from 1 to 10000');
  return {
    schema: FIXTURE_SCHEMA,
    fixtureOnly: true,
    visualEvidence: false,
    note: 'Synthetic metadata fixture for measurement harness correctness. It is not book content, a release, cover data, visual evaluation, or operator review material.',
    items: Array.from({ length: count }, (_, index) => {
      const serial = String(index + 1).padStart(4, '0');
      return { id: `fixture-${serial}`, title: `Fixture Item ${serial} — token-${serial}` };
    }),
  };
}

export async function writeMetadataFixture(count, outputPath) {
  const fixture = createMetadataFixture(count);
  await writeFile(outputPath, `${JSON.stringify(fixture, null, 2)}\n`, { flag: 'wx' });
  return fixture;
}
