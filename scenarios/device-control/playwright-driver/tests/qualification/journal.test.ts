import { setTimeout as delay } from 'node:timers/promises';
import {
  env,
  fixtureAfter,
  fixtureState,
  TIMEOUT_MS,
  withJourneyResources,
} from '../journeys/support';
import { ClickJournal, openRecording } from '../journeys/journal';

describe('recording journal under repeated input', () => {
  it.each([25, 10_000])('commits %i distinct, ordered clicks exactly once', async (count) =>
    withJourneyResources(async (resources) => {
      const start = (await fixtureState()).effects.length;
      const recording = await openRecording(resources, `${env.fixture}/`);
      const journal = new ClickJournal(recording.path);
      const started = performance.now();
      let last = -1;
      for (let i = 1; i <= count; i++) {
        const applied = await recording.click();
        if (applied <= last) throw new Error(`Input order lost at click ${i}`);
        last = applied;
        if (i % 25 !== 0) continue;
        // An input receipt only confirms dispatch. Pace each batch on both
        // observable effects and the owner's durable, ordered commitments.
        const current = await fixtureAfter('effect', start + i - 1);
        if (current.effects.length !== start + i)
          throw new Error(`Unexpected effect count at click ${i}`);
        const deadline = performance.now() + TIMEOUT_MS.wait;
        while ((await journal.read()).length < i) {
          if (performance.now() > deadline) throw new Error(`Journal delay at click ${i}`);
          await delay(25);
        }
      }
      await recording.stop();
      const clicks = await new ClickJournal(recording.path, count === 25 ? 10 : 1000).read();
      expect(clicks).toHaveLength(count);
      expect(new Set(clicks.map((row) => row.id)).size).toBe(count);
      expect(
        clicks.every(
          (row, i) =>
            row.selector === '#counter' &&
            (i === 0 || row.sequence > (clicks[i - 1]?.sequence ?? -1))
        )
      ).toBe(true);
      expect((await fixtureState()).effects).toHaveLength(start + count);
      process.stdout.write(
        JSON.stringify({
          journalClicks: count,
          batch: 25,
          elapsedMs: Math.round(performance.now() - started),
        }) + '\n'
      );
    })
  );
});
