import { setTimeout as delay } from 'node:timers/promises';
import { percentile, withStream, type ProbePage } from './stream';

it('renders five minutes of distinct 30 FPS motion and recovers from slow reads', async () => {
  const durationMs = 300_000;
  await withStream(async ({ page, frames, socket }) => {
    await page.evaluate(() => {
      const { probe } = window as ProbePage;
      const ctx = document.querySelector('canvas')?.getContext('2d');
      if (!ctx) throw new Error('Missing source canvas');
      const paint = (): void => {
        ctx.fillStyle = 'navy';
        ctx.fillRect(0, 32, 800, 568);
        ctx.fillStyle = 'orange';
        ctx.fillRect(probe.sequence % 710, 245, 90, 90);
        probe.draw(++probe.sequence);
        requestAnimationFrame(paint);
      };
      requestAnimationFrame(paint);
    });
    const readyBy = performance.now() + 5_000;
    while ((await frames.read()).marker === 0) {
      if (performance.now() > readyBy) throw new Error('Fixture did not start animating');
    }
    const ages: number[] = [],
      decode: number[] = [],
      bitmap: number[] = [];
    const markers = new Set<number>();
    const produced = await page.evaluate(() => (window as ProbePage).probe.sequence);
    const initialStats = frames.stats();
    const start = performance.now();
    while (performance.now() - start < durationMs) {
      const frame = await frames.read();
      ages.push(frame.age);
      decode.push(frame.decode);
      bitmap.push(frame.bitmap);
      markers.add(frame.marker);
    }
    const duration = performance.now() - start;
    const delivered = frames.stats();
    const baseline = {
      duration,
      source: (await page.evaluate(() => (window as ProbePage).probe.sequence)) - produced,
      maxReceiveGap: delivered.maxGap,
      coalesced: delivered.coalesced - initialStats.coalesced,
      maxDecode: Math.max(...decode),
      received: delivered.received - initialStats.received,
      rendered: ages.length,
      unique: markers.size,
      p95Age: percentile(ages, 0.95),
      p95Decode: percentile(decode, 0.95),
      p95Bitmap: percentile(bitmap, 0.95),
    };
    process.stdout.write(JSON.stringify(baseline) + '\n');

    // Exercise both transport backpressure and a busy single-slot decoder.
    const initial = frames.stats().received;
    const recovery: number[] = [];
    for (let i = 0; i < 2; i++) {
      socket.pause();
      await delay(300);
      socket.resume();
      await delay(125);
      for (let sample = 0; sample < 30; sample++) {
        recovery.push((await frames.read()).age);
      }
    }
    const stats = frames.stats();
    process.stdout.write(
      JSON.stringify({
        recovery: recovery.length,
        maxAge: Math.max(...recovery),
        maxBytes: stats.maxBytes,
      }) + '\n'
    );
    expect(stats.received - initial).toBeGreaterThan(recovery.length);
    expect(Math.max(...recovery)).toBeLessThanOrEqual(1_000);
    expect(stats.maxBytes).toBeLessThanOrEqual(12 * 1024 * 1024 + 4 * 1024);
    expect(baseline.p95Age).toBeLessThanOrEqual(100);
    expect(baseline.p95Decode).toBeLessThanOrEqual(100);
    expect(baseline.unique).toBeGreaterThanOrEqual((durationMs * 30) / 1000);
    expect(baseline.rendered + 1).toBeGreaterThanOrEqual(Math.ceil((duration * 30) / 1000));
  });
});
