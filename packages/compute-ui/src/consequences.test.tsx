import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { create } from '@bufbuild/protobuf';
import { ConsequenceSchema } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { AlsoKnow, Consequences } from './consequences.js';
import { createFixture } from './fixtures/index.js';
import { ComputeProvider } from './provider.js';
import { en } from './words/en.js';

afterEach(cleanup);

/** Every kind the server's code can send, read from that code so the screens can't fall behind it. */
function serverKinds(): string[] {
  let root = process.cwd();
  while (!existsSync(join(root, 'scenarios/compute-manager/api/internal'))) {
    if (root === dirname(root)) throw new Error('Compute Manager is not beside this package');
    root = dirname(root);
  }
  const internal = join(root, 'scenarios/compute-manager/api/internal');
  const code = readdirSync(internal, { recursive: true, encoding: 'utf8' })
    .filter(name => name.endsWith('.go') && !name.endsWith('_test.go'))
    .map(name => ({ name, text: readFileSync(join(internal, name), 'utf8') }))
    // The engine's reviews, and anything else that builds a consequence by hand.
    .filter(file => file.name.startsWith('rental') || file.text.includes('rentalv1.Consequence{'))
    .map(file => file.text)
    .join('\n');
  // A kind passed as a variable would slip past this list. The one that may is the helper for tasks.
  const hidden = [...code.matchAll(/(?<!func \(p \*proposal\) )\b(?:say|sayTask)\((?!")(\w+)/g)].map(m => m[1]);
  expect(hidden).toEqual(['kind']);
  return [...new Set([...code.matchAll(/(?:\b(?:say|sayTask)\(|rentalv1\.Consequence\{Kind: )"([a-z_]+)"/g)].map(m => m[1] ?? ''))];
}

async function reading(items: ReturnType<typeof item>[]) {
  const fixture = await createFixture('home', { pace: 0.01 });
  return render(
    <ComputeProvider clients={fixture.clients} locale="en-US" timeZone={fixture.timeZone} clock={fixture.clock} startWith={fixture.panels} go={() => undefined}>
      <Consequences items={items} />
      <AlsoKnow items={items} />
    </ComputeProvider>,
  );
}

const item = (kind: string, subject = 'Thing') => create(ConsequenceSchema, {
  kind, subject, subjectId: `${kind}-${subject}`, destination: 'Place', takes: { seconds: 3600n }, monthly: { currency: 'USD', micros: 5_000_000n },
});

describe('nothing the server says is dropped', () => {
  it('has words for every kind the server can send', async () => {
    const kinds = serverKinds();
    expect(kinds.length).toBeGreaterThan(20);
    const wordless: string[] = [];
    for (const kind of kinds) {
      const page = await reading([item(kind)]);
      const text = page.container.textContent ?? '';
      if (!text || text.includes(en.change.notShown)) wordless.push(kind);
      cleanup();
    }
    expect(wordless).toEqual([]);
  });

  it('says once that there is more when it does not know a kind, and guesses nothing', async () => {
    const page = await reading([item('task_teleports'), item('something_new')]);
    expect(await screen.findAllByText(en.change.notShown)).toHaveLength(1);
    expect(page.container.textContent).not.toContain(en.end.waits);
    expect(page.container.textContent).not.toContain('Thing');
  });
});

describe('what else to know before agreeing', () => {
  it('says that traffic is not in the price and that the address changes', async () => {
    const fixture = await createFixture('home', { pace: 0.01 });
    render(
      <ComputeProvider clients={fixture.clients} locale="en-US" timeZone={fixture.timeZone} clock={fixture.clock} startWith={fixture.panels} go={() => undefined}>
        <AlsoKnow items={[
          create(ConsequenceSchema, { kind: 'traffic_extra', subject: 'Harbor' }),
          create(ConsequenceSchema, { kind: 'address_changes', subject: '203.0.113.7' }),
        ]} />
      </ComputeProvider>,
    );
    expect(await screen.findByText(en.change.trafficExtra('Harbor'))).toBeTruthy();
    expect(screen.getByText(en.change.addressChanges('203.0.113.7'))).toBeTruthy();
  });
});
