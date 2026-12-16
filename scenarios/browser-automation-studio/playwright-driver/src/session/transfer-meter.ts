import type { BrowserContext, Request } from 'rebrowser-playwright';

// One meter per context, including redirects, subresources and newly opened tabs.
// Playwright reports HTTP message sizes, excluding TLS and transport overhead.
export function monitorTransfers(context: BrowserContext) {
  let bytes = 0;
  let errors = 0;
  let failed = 0;
  const pending = new Set<Promise<void>>();

  async function measure(request: Request): Promise<void> {
    try {
      const sizes = await request.sizes();
      // Chromium reports zero encoded bytes for a cache hit. Playwright
      // subtracts the response headers from that total to derive body size.
      // Only normalize this exact cancellation, retaining the header charge.
      const cached = sizes.responseBodySize < 0 &&
        sizes.responseBodySize === -sizes.responseHeadersSize;
      const parts = [
        sizes.requestHeadersSize, sizes.requestBodySize,
        sizes.responseHeadersSize, cached ? 0 : sizes.responseBodySize,
      ];
      if (parts.some(size => !Number.isSafeInteger(size) || size < 0)) errors++;
      for (const size of parts) {
        if (Number.isSafeInteger(size) && size > 0) bytes += size;
      }
    } catch {
      errors++;
    }
  }

  context.on('requestfinished', request => {
    if (!/^https?:/i.test(request.url())) return;
    const task = measure(request);
    pending.add(task);
    void task.then(() => pending.delete(task));
  });
  context.on('requestfailed', request => {
    if (/^https?:/i.test(request.url())) failed++;
  });

  return async () => {
    // Drain measurements already started without waiting for future traffic.
    await Promise.all(pending);
    return { transfer_bytes: bytes, transfer_errors: errors, transfer_failed: failed };
  };
}
