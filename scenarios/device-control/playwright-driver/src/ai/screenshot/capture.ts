import type { Page } from 'playwright-core';
import { withViewport } from '../../session/viewport';

const maxBytes = 5 * 1024 * 1024;

// Return the original encoded bytes. A second capture is only worth the
// cost for unusually large frames. Never send an oversize frame to inference.
export async function captureScreenshot(
  page: Page,
  { quality, fullPage }: { quality: number; fullPage: boolean }
): Promise<Buffer> {
  const capture = (quality: number): Promise<Buffer> =>
    withViewport(page, () => page.screenshot({ type: 'jpeg', quality, fullPage }));
  let image = await capture(quality);
  if (image.byteLength > maxBytes && quality > 50) image = await capture(quality - 20);
  if (image.byteLength > maxBytes) throw new Error('Screenshot exceeds the inference byte limit');
  return image;
}
