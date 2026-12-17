import { randomUUID } from 'node:crypto';
import type { Page } from 'playwright-core';
import type { WebSocket } from 'ws';
import type {
  StartRecordingRequest,
  StartRecordingResponse,
} from '../../src/routes/record-mode/types';
import { withBrowser } from '../integration/support/browser-fixture';
import { decodeFrame, openFrameObserver } from '../journeys/frames';
import {
  driver,
  fixturePage,
  ownership,
  registerRecordingCleanup,
  withLeases,
  type Lease,
} from '../journeys/support';

export function percentile(values: number[], quantile: number): number {
  const value = [...values].sort((a, b) => a - b)[Math.ceil(values.length * quantile) - 1];
  if (value === undefined) throw new Error('Percentile has no samples');
  return value;
}

// A single-slot consumer models an interactive viewer. The actual viewer and
// the Go relay have their own queue, cancellation and page-change contracts.
interface Viewer {
  stats(): { received: number; maxBytes: number; maxGap: number; coalesced: number };
  read(): Promise<{ marker: number; decode: number; bitmap: number; age: number }>;
}
function observe(socket: WebSocket, viewer: Page, lease: Lease): Viewer {
  let latest: Buffer | undefined;
  let wake: (() => void) | undefined;
  let received = 0;
  let maxBytes = 0;
  let last = 0,
    maxGap = 0,
    coalesced = 0;

  socket.on('message', (packet: Buffer) => {
    const now = performance.now();
    if (latest) coalesced++;
    if (last) {
      maxGap = Math.max(maxGap, now - last);
    }
    last = now;
    latest = packet;
    received++;
    maxBytes = Math.max(maxBytes, packet.length);
    wake?.();
  });
  return {
    stats: () => ({ received, maxBytes, maxGap, coalesced }),
    async read(): ReturnType<Viewer['read']> {
      if (!latest)
        await new Promise<void>((resolve, reject) => {
          const timer = setTimeout(() => {
            wake = undefined;
            reject(new Error('Timed out waiting for a marker frame'));
          }, 5_000);
          wake = (): void => {
            clearTimeout(timer);
            wake = undefined;
            resolve();
          };
        });
      if (!latest) throw new Error('Missing frame');
      const frame = decodeFrame(latest);
      latest = undefined;
      if (!frame || frame.envelope.version !== 1) throw new Error('Invalid frame packet');
      const { source } = frame.envelope;
      if (
        source.session_id !== lease.sessionId ||
        source.execution_id !== lease.executionId ||
        source.lease_id !== lease.leaseId ||
        source.stream_kind !== 'recording' ||
        !source.page_id
      ) {
        throw new Error('Frame is outside the approved session');
      }
      const started = performance.now();
      const { marker, bitmap } = await viewer.evaluate(async (base64) => {
        const data = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
        const context = document
          .querySelector('canvas')
          ?.getContext('2d', { willReadFrequently: true });
        if (!context) throw new Error('Missing viewer canvas');
        // Match Studio's native JPEG path. Keep the harness round trip
        // separate from the browser's actual bitmap and paint cost.
        const start = performance.now();
        const image = await createImageBitmap(new Blob([data], { type: 'image/jpeg' }));
        try {
          context.drawImage(image, 0, 0);
        } finally {
          image.close();
        }
        const pixels = context.getImageData(0, 16, 512, 1).data;
        let value = 0;
        for (let bit = 0; bit < 16; bit++)
          if ((pixels[4 * (bit * 32 + 16)] ?? 0) > 127) value |= 1 << bit;
        return { marker: value, bitmap: performance.now() - start };
      }, frame.jpeg.toString('base64'));
      return {
        marker,
        bitmap,
        decode: performance.now() - started,
        age: Date.now() - Date.parse(frame.envelope.captured_at),
      };
    },
  };
}

export type ProbePage = typeof window & {
  probe: { paints: number[]; sequence: number; draw(value: number): void };
};

export async function withStream(
  run: (stream: { lease: Lease; page: Page; socket: WebSocket; frames: Viewer }) => Promise<void>
): Promise<void> {
  await withLeases(async (open, resources) => {
    const callback = await openFrameObserver(resources);
    const viewport = { width: 800, height: 600 };
    const lease = await open({ viewport });
    const page = await fixturePage(lease);
    const fixture = '<style>body{margin:0}</style><canvas width=800 height=600></canvas>';
    await page.setContent(fixture);
    await page.evaluate(() => {
      const ctx = document.querySelector('canvas')?.getContext('2d');
      if (!ctx) throw new Error('Missing source canvas');
      const probe = ((window as ProbePage).probe = {
        paints: [],
        sequence: 0,
        draw(value: number): void {
          for (let bit = 0; bit < 16; bit++) {
            ctx.fillStyle = value & (1 << bit) ? 'white' : 'black';
            ctx.fillRect(bit * 32, 0, 32, 32);
          }
        },
      });
      probe.draw(0);
    });
    await withBrowser({ headless: true }, async (browser) => {
      const viewer = await browser.newPage({ viewport });
      await viewer.setContent(fixture);
      const stream = callback.nextSocket();
      const start: StartRecordingRequest = {
        ...ownership(lease),
        recording_id: randomUUID(),
        frame_stream_url: callback.url,
        frame_quality: 70,
        frame_fps: 30,
      };
      const started = await driver<StartRecordingResponse>(
        `/session/${lease.sessionId}/record/start`,
        start
      );
      registerRecordingCleanup(resources, lease);
      expect(started.recording_id).toBe(start.recording_id);
      const socket = await stream;
      await run({ lease, page, socket, frames: observe(socket, viewer, lease) });
    });
  });
}
