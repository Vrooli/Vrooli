import { startCollectionInstrumentation, stopCollectionInstrumentation } from './browser-instrumentation.mjs';

/** Run an in-page sample using a Playwright-compatible Page object. */
export async function capturePage(page, { durationMs = 60_000, warmupMs = 2_000 } = {}) {
  if (durationMs < 1_000 || warmupMs < 0 || warmupMs >= durationMs) throw new Error('duration must be >=1000ms and warmup shorter than duration');
  await page.evaluate(startCollectionInstrumentation, { durationMs, warmupMs });
  await page.waitForTimeout(durationMs + 250);
  const raw = await page.evaluate(stopCollectionInstrumentation);
  if (!raw || !Array.isArray(raw.intervals)) throw new Error('in-page instrumentation did not return raw frame intervals');
  return raw;
}
