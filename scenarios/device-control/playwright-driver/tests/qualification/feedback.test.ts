import type { Page } from 'playwright-core';
import { driver, ownership } from '../journeys/support';
import { withStream, percentile, type ProbePage } from './stream';

async function calibrate(page: Page): Promise<number> {
  let best = { offset: 0, uncertainty: Infinity };
  for (let trial = 0; trial < 8; trial++) {
    const start = performance.now();
    const browser = await page.evaluate(() => performance.now());
    const uncertainty = (performance.now() - start) / 2;
    if (uncertainty < best.uncertainty)
      best = { offset: browser - start - uncertainty, uncertainty };
  }
  expect(best.uncertainty).toBeLessThan(10);
  return best.offset;
}

it('correlates 1000 leased inputs, affected paints and streamed pixels in order', async () => {
  await withStream(async ({ lease, page, frames }) => {
    await page.evaluate(() => {
      const { probe } = window as ProbePage;
      document.addEventListener('pointermove', (event) => {
        const id = event.clientX + (event.clientY - 100) * 500;
        probe.draw(id);
        requestAnimationFrame(() =>
          requestAnimationFrame(() => {
            probe.paints[id] = performance.now();
          })
        );
      });
    });
    const paint: number[] = [],
      pixels: number[] = [];
    let last = -1;
    let offset = await calibrate(page);
    for (let id = 1; id <= 1000; id++) {
      if (id % 100 === 0) offset = await calibrate(page);
      const input_id = 'feedback-' + id;
      const start = performance.now();
      const receipt = await driver<{ input_id: string; applied_sequence: number }>(
        `/session/${lease.sessionId}/record/input`,
        {
          ...ownership(lease),
          type: 'pointer',
          action: 'move',
          input_id,
          x: 1 + ((id - 1) % 500),
          y: 100 + Math.floor((id - 1) / 500),
        }
      );
      if (
        receipt.input_id !== input_id ||
        !Number.isSafeInteger(receipt.applied_sequence) ||
        receipt.applied_sequence <= last
      ) {
        throw new Error(`Invalid input receipt at sample ${id}`);
      }
      last = receipt.applied_sequence;
      while ((await frames.read()).marker !== id) {
        if (performance.now() - start > 5000)
          throw new Error(`Marker did not reach the viewer at sample ${id}`);
      }
      pixels.push(performance.now() - start);
      const painted = await page.waitForFunction((i) => (window as ProbePage).probe.paints[i], id, {
        timeout: 5000,
      });
      const at = await painted.jsonValue();
      if (at === undefined) throw new Error('Missing paint timestamp');
      paint.push(at - offset - start);
      await painted.dispose();
    }
    for (const [source, samples] of Object.entries({ paint, pixels })) {
      expect(samples).toHaveLength(1000);
      expect(samples.every((x) => Number.isFinite(x) && x >= 0)).toBe(true);
      const p95 = percentile(samples, 0.95);
      const max = Math.max(...samples);
      process.stdout.write(
        JSON.stringify({
          source,
          count: samples.length,
          p50: percentile(samples, 0.5),
          p95,
          p99: percentile(samples, 0.99),
          max,
        }) + '\n'
      );
      expect(max).toBeLessThan(500);
      expect(percentile(samples, 0.5)).toBeLessThanOrEqual(50);
      expect(p95).toBeLessThanOrEqual(100);
      expect(percentile(samples, 0.99)).toBeLessThanOrEqual(200);
    }
  });
});
