import { type Page } from 'rebrowser-playwright';
import { ownBrowser } from './support/browser-fixture';
import WebSocket = require('ws');
import { handleRecordInput } from '../../src/routes/record-mode/recording-input';
import { startFrameStreaming, stopFrameStreaming } from '../../src/frame-streaming';
import * as driverConfig from '../../src/config';
import type { SessionManager } from '../../src/session';
import { createMockHttpRequest, createMockHttpResponse, createTestConfig } from '../helpers';
import { DriverPageBindings } from '../../src/session/page-bindings';
type ClockSample = { nodeMs: number; offsetMs: number; uncertaintyMs: number };
type FeedbackProbeEvent = {
  kind: 'recording_input' | 'recording_input_applied';
  inputId: string;
  atMs: number;
  appliedSequence?: number;
};
type FeedbackProbeWindow = Window & {
  __basPointerEventTimes?: number[];
  __basInputEvents?: FeedbackProbeEvent[];
  __basOpenedWebSockets?: number;
  __basFrameArrivalTimes?: number[];
  __basFrameDrawTimes?: number[];
  __basFrameTransportAges?: number[];
  __basFrameCaptureTimes?: number[];
  __basFrameDecodeTimes?: number[];
};
type FrameSocket = {
  on: (event: 'message', listener: (message: Buffer) => void) => void;
  terminate: () => void;
};
type NetworkSession = {
  send: (method: string, params?: Record<string, unknown>) => Promise<void>;
  detach: () => Promise<void>;
};
type LiveObservation = {
  pointerEventCount: number;
  pointerEventMs: number | undefined;
  sent: FeedbackProbeEvent | undefined;
  applied: FeedbackProbeEvent | undefined;
  marker: number;
  canvasObservedMs: number | undefined;
};
type TestWebSocketServer = {
  once: (event: 'listening', listener: () => void) => void;
  on: (event: 'connection', listener: (socket: FrameSocket) => void) => void;
  address: () => { port: number } | string | null;
  clients: Set<FrameSocket>;
  close: (callback: () => void) => void;
};
type TestWebSocketServerConstructor = new (options: { host: string; port: number }) => TestWebSocketServer;

const createTestWebSocketServer = WebSocket.Server as unknown as TestWebSocketServerConstructor;

async function calibrateClock(page: Page): Promise<ClockSample> {
  let best: ClockSample | undefined;
  for (let attempt = 0; attempt < 8; attempt++) {
    const before = performance.now();
    const browserMs = await page.evaluate(() => performance.now());
    const after = performance.now();
    const uncertaintyMs = (after - before) / 2;
    if (!best || uncertaintyMs < best.uncertaintyMs) {
      best = { nodeMs: (before + after) / 2, offsetMs: browserMs - (before + after) / 2, uncertaintyMs };
    }
  }
  if (!best) throw new Error('Could not calibrate the driver/browser monotonic clocks');
  return best;
}

function percentile(values: number[], quantile: number): number {
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.ceil(quantile * sorted.length) - 1] ?? 0;
}

// This file includes a live BAS cohort: its whole suite is explicitly managed.
for (const name of ['BAS_REHAB_LIVE_API_BASE', 'BAS_REHAB_LIVE_UI_BASE']) {
  const value = process.env[name];
  if (!value) throw new Error(`Managed feedback qualification requires ${name}`);
  if (!['http:', 'https:'].includes(new URL(value).protocol)) {
    throw new Error(`${name} must be an HTTP(S) URL`);
  }
}

describe('interactive input feedback diagnostic (real Chromium)', () => {
  const browserOwner = ownBrowser({ headless: true });
  it('correlates 1000 driver inputs with the fixture’s affected paint marker', async () => {
    const context = await browserOwner.browser.newContext({ viewport: { width: 800, height: 600 } });
    const page = await context.newPage();
    const pageBindings = new DriverPageBindings(); pageBindings.register(page, 'feedback-page');
    const session = {
      phase: 'ready', ownerExecutionId: 'feedback-owner', leaseId: 'feedback-lease', page,
      pageBindings,
    } as ReturnType<SessionManager['getSession']>;
    const sessionManager = {
      getSessionForLease: () => session,
      updateActivity: jest.fn(),
    } as unknown as SessionManager;
    const config = createTestConfig();
    const count = 1000;

    try {
      const fixture = '<!doctype html><html><body><div id="affected" style="width:30px;height:30px;background:rgb(1,2,3)"></div></body></html>';
      await page.goto(`data:text/html,${encodeURIComponent(fixture)}`, { waitUntil: 'domcontentloaded', timeout: 10000 });
      await page.evaluate(() => {
        type FeedbackFixture = Window & {
          __nextInputId?: string;
          __paintPromises?: Record<string, Promise<number>>;
          __paintWaiters?: Record<string, (paintedAt: number) => void>;
          __paintIds?: string[];
        };
        const fixture = window as FeedbackFixture;
        fixture.__paintPromises = {};
        fixture.__paintWaiters = {};
        fixture.__paintIds = [];
        window.addEventListener('pointermove', (event) => {
          const inputId = fixture.__nextInputId;
          if (!inputId) return;
          const target = document.getElementById('affected');
          if (!target) return;
          target.dataset.inputId = inputId;
          target.style.transform = `translateX(${Math.round(event.clientX)}px)`;
          requestAnimationFrame(() => requestAnimationFrame(() => {
            // The second animation frame observes the DOM update after one
            // intervening paint opportunity, using this browser's monotonic clock.
            const paintedAt = performance.now();
            fixture.__paintIds?.push(inputId);
            fixture.__paintWaiters?.[inputId]?.(paintedAt);
            delete fixture.__paintWaiters?.[inputId];
          }));
        });
      });

      const clockStart = await calibrateClock(page);
      const inputPaintPairs: Array<{ inputId: string; nodeStartedAt: number; browserPaintedAt: number }> = [];
      const receiptSequences: number[] = [];
      let maxClockUncertaintyMs = clockStart.uncertaintyMs;

      for (let index = 0; index < count; index++) {
        const inputId = `feedback-${index}`;
        await page.evaluate((id) => {
          type FeedbackFixture = Window & {
            __nextInputId?: string;
            __paintPromises?: Record<string, Promise<number>>;
            __paintWaiters?: Record<string, (paintedAt: number) => void>;
          };
          const fixture = window as FeedbackFixture;
          fixture.__nextInputId = id;
          const promises = fixture.__paintPromises ?? (fixture.__paintPromises = {});
          const waiters = fixture.__paintWaiters ?? (fixture.__paintWaiters = {});
          promises[id] = new Promise((resolve) => { waiters[id] = resolve; });
        }, inputId);

        const nodeStartedAt = performance.now();
        const response = createMockHttpResponse();
        await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
          execution_id: 'feedback-owner', lease_id: 'feedback-lease', input_id: inputId,
          type: 'pointer', action: 'move', x: 20 + (index % 700), y: 20 + Math.floor(index / 700) * 30,
        } }), response, 'feedback-session', sessionManager, config);
        expect(response.statusCode).toBe(200);
        const receipt = JSON.parse(response.getBody()) as { input_id: string; applied_sequence: number };
        expect(receipt.input_id).toBe(inputId);
        receiptSequences.push(receipt.applied_sequence);

        const paintedAt = await page.evaluate((id) => {
          type FeedbackFixture = Window & { __paintPromises?: Record<string, Promise<number>> };
          return (window as FeedbackFixture).__paintPromises?.[id];
        }, inputId);
        if (typeof paintedAt !== 'number' || !Number.isFinite(paintedAt)) {
          throw new Error(`Input ${index} produced no browser paint timestamp`);
        }
        inputPaintPairs.push({ inputId, nodeStartedAt, browserPaintedAt: paintedAt });
      }

      const clockEnd = await calibrateClock(page);
      maxClockUncertaintyMs = Math.max(maxClockUncertaintyMs, clockEnd.uncertaintyMs);
      const clockOffsetAt = (nodeMs: number): number => {
        const fraction = (nodeMs - clockStart.nodeMs) / Math.max(1, clockEnd.nodeMs - clockStart.nodeMs);
        return clockStart.offsetMs + (clockEnd.offsetMs - clockStart.offsetMs) * fraction;
      };
      const samples = inputPaintPairs.map(({ nodeStartedAt, browserPaintedAt }) =>
        browserPaintedAt - (nodeStartedAt + clockOffsetAt(nodeStartedAt)));
      if (samples.some((elapsed) => !Number.isFinite(elapsed) || elapsed < 0)) {
        throw new Error('Clock-calibrated input-to-paint samples must be finite and nonnegative');
      }
      const paints = await page.evaluate(() => {
        type FeedbackFixture = Window & { __paintIds?: string[] };
        return (window as FeedbackFixture).__paintIds ?? [];
      });
      const report = {
        producer: 'playwright-driver/tests/integration/input-feedback.test.ts',
        scope: 'local driver route to fixture DOM update and two-animation-frame paint observation; excludes API, UI frame decode/draw, and network transit',
        runtimeVersion: process.version,
        osPlatform: process.platform,
        architecture: process.arch,
        browserVersion: browserOwner.browser.version(),
        viewport: { width: 800, height: 600, deviceScaleFactor: 1 },
        sampleCount: samples.length,
        correlatedPaintCount: paints.length,
        correlationComplete: inputPaintPairs.every(({ inputId }, index) => inputId === paints[index]),
        receiptSequencesMonotonic: receiptSequences.slice(0, -1).every((sequence, index) => receiptSequences[index + 1] > sequence),
        p50Ms: percentile(samples, 0.50),
        p95Ms: percentile(samples, 0.95),
        p99Ms: percentile(samples, 0.99),
        maxClockUncertaintyMs,
        minMs: Math.min(...samples),
        maxMs: Math.max(...samples),
        samplesMs: samples,
      };
      // Structured output lets the controlled cohort be retained without a broad suite.
      // The local fixture is diagnostic evidence only, not a full contract-row receipt.
      // eslint-disable-next-line no-console
      console.log(`BAS_INTERACTIVE_FEEDBACK_DIAGNOSTIC ${JSON.stringify(report)}`);
      expect(samples).toHaveLength(count);
      expect(paints).toEqual(Array.from({ length: count }, (_, index) => `feedback-${index}`));
      expect(report.receiptSequencesMonotonic).toBe(true);
      expect(report.correlationComplete).toBe(true);
      expect(maxClockUncertaintyMs).toBeLessThan(10);
    } finally {
      await context.close();
    }
  }, 120000);

  it('correlates input receipts with pixels in native streamed frames', async () => {
    const configuration = jest.spyOn(driverConfig, 'loadConfig').mockReturnValue(createTestConfig({
      frameStreaming: { useScreencast: true, fallbackToPolling: false },
      performance: { enabled: false, includeTimingHeaders: false },
    }));
    const context = await browserOwner.browser.newContext({ viewport: { width: 800, height: 600 } });
    const page = await context.newPage();
    const decoder = await context.newPage();
    const sessionId = 'feedback-frame-session';
    const pageBindings = new DriverPageBindings(); pageBindings.register(page, 'feedback-page');
    const session = {
      id: sessionId, phase: 'ready', ownerExecutionId: 'feedback-owner', leaseId: 'feedback-lease',
      leaseReleasedAt: null, page, pageBindings,
    } as ReturnType<SessionManager['getSession']>;
    const sessionManager = {
      getSessionForLease: () => session,
      updateActivity: jest.fn(),
    } as unknown as SessionManager;
    const server = new createTestWebSocketServer({ host: '127.0.0.1', port: 0 });
    const frameBuffers: Buffer[] = [];
    const frameWaiters: Array<(frame: Buffer) => void> = [];
    let socket: FrameSocket | undefined;
    const count = 1000;

    try {
      await new Promise<void>((resolve) => server.once('listening', resolve));
      const address = server.address();
      if (typeof address === 'string') throw new Error('Expected an ephemeral WebSocket port');
      await page.goto(`data:text/html,${encodeURIComponent('<!doctype html><html><body style="margin:0;background:#777"><div id="marker" style="position:fixed;left:30px;top:30px;display:flex;gap:4px"></div></body></html>')}`, {
        waitUntil: 'domcontentloaded', timeout: 10000,
      });
      await page.evaluate(() => {
        type MarkerFixture = Window & { __nextInputId?: string };
        const marker = document.getElementById('marker');
        if (!marker) throw new Error('Frame marker element is missing');
        const cells = Array.from({ length: 10 }, () => {
          const cell = document.createElement('div');
          cell.style.cssText = 'width:24px;height:24px;background:white';
          marker.appendChild(cell);
          return cell;
        });
        (window as MarkerFixture).__nextInputId = '';
        window.addEventListener('pointermove', () => {
          const id = (window as MarkerFixture).__nextInputId ?? '';
          if (!id) return;
          const value = Number(id.slice('feedback-frame-'.length)) + 1;
          cells.forEach((cell, index) => {
            const bit = (value >> (9 - index)) & 1;
            cell.style.backgroundColor = bit ? 'white' : 'black';
          });
        });
      });
      const connected = new Promise<FrameSocket>((resolve) => server.on('connection', resolve));
      startFrameStreaming(sessionId, { getSession: () => session }, {
        streamUrl: `ws://127.0.0.1:${address.port}/frames`, streamKind:'execution', quality: 65, fps: 30,
      });
      socket = await connected;
      socket.on('message', (message) => {
        const frame = Buffer.from(message);
        const waiter = frameWaiters.shift();
        if (waiter) waiter(frame);
        else frameBuffers.push(frame);
      });
      const nextFrame = (): Promise<Buffer> => {
        const buffered = frameBuffers.shift();
        return buffered ? Promise.resolve(buffered) : new Promise((resolve) => frameWaiters.push(resolve));
      };

      const samples: number[] = [];
      const appliedSequences: number[] = [];
      for (let index = 0; index < count; index++) {
        const inputId = `feedback-frame-${index}`;
        await page.evaluate((id) => {
          (window as Window & { __nextInputId?: string }).__nextInputId = id;
        }, inputId);
        const startedAt = performance.now();
        const response = createMockHttpResponse();
        await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
          execution_id: 'feedback-owner', lease_id: 'feedback-lease', input_id: inputId,
          type: 'pointer', action: 'move', x: 350 + (index % 50), y: 350 + Math.floor(index / 50),
        } }), response, sessionId, sessionManager, createTestConfig());
        expect(response.statusCode).toBe(200);
        const receipt = JSON.parse(response.getBody()) as { input_id: string; applied_sequence: number };
        expect(receipt.input_id).toBe(inputId);
        appliedSequences.push(receipt.applied_sequence);

        let observedValue = -1;
        while (observedValue !== index + 1) {
          const packet = await nextFrame();
          if (packet.length < 6) throw new Error('Streamed frame envelope was truncated');
          const headerLength = packet.readUInt32BE(0);
          if (!headerLength || headerLength > packet.length - 6) throw new Error('Invalid streamed frame header');
          const header = JSON.parse(packet.subarray(4, 4 + headerLength).toString('utf8')) as {
            version?: number; source?: { session_id?: string; page_id?: string };
          };
          expect(header.version).toBe(1);
          expect(header.source?.session_id).toBe(sessionId);
          expect(header.source?.page_id).toBe('feedback-page');
          const jpegBase64 = packet.subarray(4 + headerLength).toString('base64');
          observedValue = await decoder.evaluate(async (encoded) => {
            const bytes = Uint8Array.from(atob(encoded), (character) => character.charCodeAt(0));
            const bitmap = await createImageBitmap(new Blob([bytes], { type: 'image/jpeg' }));
            const canvas = document.createElement('canvas');
            canvas.width = bitmap.width;
            canvas.height = bitmap.height;
            const context = canvas.getContext('2d');
            if (!context) throw new Error('Could not create streamed-frame decoder canvas');
            context.drawImage(bitmap, 0, 0);
            const value = Array.from({ length: 10 }, (_, index) => {
              const pixel = context.getImageData(30 + index * 28 + 12, 42, 1, 1).data;
              return pixel[0] > 160 && pixel[1] > 160 && pixel[2] > 160 ? 1 : 0;
            }).reduce((number, bit) => (number << 1) | bit, 0);
            bitmap.close();
            return value;
          }, jpegBase64);
        }
        samples.push(performance.now() - startedAt);
      }

      const report = {
        producer: 'playwright-driver/tests/integration/input-feedback.test.ts',
        scope: 'driver input receipt to matching pixels in a real Chromium CDP-screencast JPEG frame; excludes Go API/WebSocket relay and viewer canvas decode/draw',
        browserVersion: browserOwner.browser.version(),
        viewport: { width: 800, height: 600, deviceScaleFactor: 1 },
        sampleCount: samples.length,
        correlatedFrameCount: samples.length,
        correlationComplete: true,
        receiptSequencesMonotonic: appliedSequences.slice(0, -1).every((sequence, index) => {
          const nextSequence = appliedSequences[index + 1];
          return typeof nextSequence === 'number' && nextSequence > sequence;
        }),
        p50Ms: percentile(samples, 0.50), p95Ms: percentile(samples, 0.95), p99Ms: percentile(samples, 0.99),
        minMs: Math.min(...samples), maxMs: Math.max(...samples), samplesMs: samples,
      };
      // eslint-disable-next-line no-console
      console.log(`BAS_INTERACTIVE_FEEDBACK_FRAME_DIAGNOSTIC ${JSON.stringify(report)}`);
      expect(samples).toHaveLength(count);
      expect(report.receiptSequencesMonotonic).toBe(true);
    } finally {
      await stopFrameStreaming(sessionId);
      socket?.terminate();
      for (const client of server.clients) client.terminate();
      await new Promise<void>((resolve) => server.close(() => resolve()));
      await context.close();
      configuration.mockRestore();
    }
  }, 120000);

  it('correlates live UI inputs with applied receipts and viewer-canvas pixels', async () => {
    const apiBase = process.env.BAS_REHAB_LIVE_API_BASE as string;
    const uiBase = process.env.BAS_REHAB_LIVE_UI_BASE as string;
    const networkProfile = process.env.BAS_REHAB_NETWORK_PROFILE ?? 'local';
    if (networkProfile !== 'local' && networkProfile !== 'remote') {
      throw new Error('BAS_REHAB_NETWORK_PROFILE must be local or remote');
    }
    const count = Number(process.env.BAS_REHAB_LIVE_SAMPLE_COUNT ?? 1000);
    if (!Number.isSafeInteger(count) || count < 1 || count > 1000) {
      throw new Error('BAS_REHAB_LIVE_SAMPLE_COUNT must be an integer from 1 through 1000');
    }
    const cellCount = 10;
    const cells = Array.from({ length: cellCount }, (_, index) =>
      `<i data-bit="${index}" style="display:block;width:24px;height:24px;background:white"></i>`
    ).join('');
    const fixture = `<!doctype html><html><body style="margin:0;background:rgb(119,119,119)"><div style="position:fixed;left:30px;top:30px;display:flex;gap:4px">${cells}</div><script>window.__inputCount=0;addEventListener('pointermove',()=>{const id=++window.__inputCount;document.querySelectorAll('[data-bit]').forEach((cell,index)=>cell.style.backgroundColor=((id>>(9-index))&1)?'white':'black')})</script></body></html>`;
    let sessionId: string | undefined;
    const page = await browserOwner.browser.newPage({ viewport: { width: 1440, height: 1000 } });
    let networkSession: NetworkSession | undefined;
    await page.addInitScript(() => {
      const probeWindow = window as FeedbackProbeWindow;
      probeWindow.__basPointerEventTimes = [];
      probeWindow.__basInputEvents = [];
      probeWindow.__basOpenedWebSockets = 0;
      probeWindow.__basFrameArrivalTimes = [];
      probeWindow.__basFrameDrawTimes = [];
      probeWindow.__basFrameTransportAges = [];
      probeWindow.__basFrameCaptureTimes = [];
      probeWindow.__basFrameDecodeTimes = [];

      const nativeCreateImageBitmap = window.createImageBitmap.bind(window);
      window.createImageBitmap = async (...args: Parameters<typeof window.createImageBitmap>) => {
        const startedAt = performance.now();
        try {
          return await nativeCreateImageBitmap(...args);
        } finally {
          probeWindow.__basFrameDecodeTimes?.push(performance.now() - startedAt);
        }
      };

      const nativeDrawImage = CanvasRenderingContext2D.prototype.drawImage;
      CanvasRenderingContext2D.prototype.drawImage = function drawImageWithFrameProbe(...args) {
        if (this.canvas.width >= 322 && this.canvas.height >= 60) {
          probeWindow.__basFrameDrawTimes?.push(performance.now());
        }
        return nativeDrawImage.apply(this, args as Parameters<typeof nativeDrawImage>);
      };

      const NativeWebSocket = window.WebSocket;
      const InstrumentedWebSocket = function instrumentedWebSocket(
        this: WebSocket,
        url: string | URL,
        protocols?: string | string[],
      ): WebSocket {
        const socket = protocols === undefined
          ? new NativeWebSocket(url)
          : new NativeWebSocket(url, protocols);
        socket.addEventListener('open', () => {
          probeWindow.__basOpenedWebSockets = (probeWindow.__basOpenedWebSockets ?? 0) + 1;
        }, { once: true });
        return socket;
      } as unknown as typeof WebSocket;
      InstrumentedWebSocket.prototype = NativeWebSocket.prototype;
      Object.setPrototypeOf(InstrumentedWebSocket, NativeWebSocket);
      window.WebSocket = InstrumentedWebSocket;

      window.addEventListener('pointermove', () => {
        probeWindow.__basPointerEventTimes?.push(performance.now());
      }, true);

      const nativeFetch = window.fetch.bind(window);
      window.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
        const response = await nativeFetch(input, init);
        const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
        if (url.includes('/recordings/live/') && url.endsWith('/input') && typeof init?.body === 'string') {
          try {
            const payload = JSON.parse(init.body) as { input_id?: string };
            if (typeof payload.input_id === 'string') {
              probeWindow.__basInputEvents?.push({kind: 'recording_input', inputId: payload.input_id, atMs: performance.now()});
              if (response.ok) {
                const receipt = await response.clone().json() as { input_id?: string; applied_sequence?: number };
                if (receipt.input_id === payload.input_id && typeof receipt.applied_sequence === 'number') {
                  probeWindow.__basInputEvents?.push({kind: 'recording_input_applied', inputId: receipt.input_id, appliedSequence: receipt.applied_sequence, atMs: performance.now()});
                }
              }
            }
          } catch {
            // Non-input requests and malformed test responses remain invisible to the probe.
          }
        }
        return response;
      }) as typeof window.fetch;

      const browserWebSocket = window.WebSocket;
      const nativeSend = browserWebSocket.prototype.send;
      browserWebSocket.prototype.send = function sendWithProbe(this: WebSocket, data: Parameters<typeof nativeSend>[0]): void {
        if (typeof data === 'string') {
          try {
            const message = JSON.parse(data) as { type?: string; input?: { input_id?: string } };
            const inputId = message.input?.input_id;
            if (message.type === 'recording_input' && typeof inputId === 'string') {
              probeWindow.__basInputEvents?.push({ kind: 'recording_input', inputId, atMs: performance.now() });
            }
          } catch {
            // Other application WebSocket messages do not carry input IDs.
          }
        }
        nativeSend.call(this, data);
      };

      const messageHandler = Object.getOwnPropertyDescriptor(browserWebSocket.prototype, 'onmessage');
      if (!messageHandler?.get || !messageHandler.set) throw new Error('WebSocket onmessage instrumentation is unavailable');
      const getMessageHandler = messageHandler.get as ((this: globalThis.WebSocket) => ((event: MessageEvent<unknown>) => void) | null);
      Object.defineProperty(browserWebSocket.prototype, 'onmessage', {
        configurable: true,
        enumerable: messageHandler.enumerable,
        get() { return getMessageHandler.call(this as globalThis.WebSocket); },
        set(handler: ((event: MessageEvent<unknown>) => void) | null) {
          if (!handler) {
            messageHandler.set?.call(this, handler);
            return;
          }
          messageHandler.set?.call(this, function recordAppliedInput(event: MessageEvent<unknown>) {
            if (event.data instanceof ArrayBuffer) {
              const arrivalPerfMs = performance.now();
              probeWindow.__basFrameArrivalTimes?.push(arrivalPerfMs);
              try {
                const headerLength = new DataView(event.data).getUint32(0);
                const header = JSON.parse(
                  new TextDecoder().decode(new Uint8Array(event.data, 4, headerLength))
                ) as { captured_at?: unknown };
                if (typeof header.captured_at === 'string') {
                  const transportAgeMs = Date.now() - Date.parse(header.captured_at);
                  probeWindow.__basFrameTransportAges?.push(transportAgeMs);
                  probeWindow.__basFrameCaptureTimes?.push(arrivalPerfMs - transportAgeMs);
                }
              } catch {
                // The application remains responsible for rejecting malformed frames.
              }
            }
            if (typeof event.data === 'string') {
              try {
                const message = JSON.parse(event.data) as { type?: string; input_id?: string; applied_sequence?: number };
                if (message.type === 'recording_input_applied' && typeof message.input_id === 'string') {
                  probeWindow.__basInputEvents?.push({
                    kind: 'recording_input_applied',
                    inputId: message.input_id,
                    appliedSequence: message.applied_sequence,
                    atMs: performance.now(),
                  });
                }
              } catch {
                // Invalid and non-input events are handled by the application callback.
              }
            }
            return handler.call(this, event);
          });
        },
      });
    });

    try {
      if (networkProfile === 'remote') {
        networkSession = await page.context().newCDPSession(page) as unknown as NetworkSession;
        await networkSession.send('Network.enable');
      }
      // The API issues a session-scoped HttpOnly stream cookie on creation.
      // Use the viewer's cookie jar so the real socket handshake can use it.
      const created = await page.request.post(`${apiBase}/api/v1/recordings/live/session`, {
        data: {
          viewport_width: 1080,
          viewport_height: 836,
          initial_url: `data:text/html,${encodeURIComponent(fixture)}`,
          restore_tabs: false,
          stream_fps: 30,
        },
      });
      if (!created.ok()) throw new Error(`Session creation failed (${created.status()}): ${await created.text()}`);
      const createdSession = await created.json() as { session_id?: string };
      if (!createdSession.session_id) throw new Error('Session creation returned no session_id');
      sessionId = createdSession.session_id;

      // The recording view starts the stream itself on mount.
      await page.goto(`${uiBase}/record/${sessionId}`, { waitUntil: 'domcontentloaded' });
      await page.waitForFunction(() => {
        const canvas = document.querySelector('canvas');
        if (!canvas || canvas.width < 322 || canvas.height < 60 || getComputedStyle(canvas).display === 'none') return false;
        const context = canvas.getContext('2d');
        if (!context) return false;
        const background = context.getImageData(5, 5, 1, 1).data;
        const firstCell = context.getImageData(42, 42, 1, 1).data;
        return background[0] > 90 && background[0] < 150 && firstCell[0] > 180;
      }, undefined, { timeout: 12000 }).catch(async error => {
        const state = await page.evaluate(() => ({
          draws: (window as FeedbackProbeWindow).__basFrameDrawTimes?.length,
          arrivals: (window as FeedbackProbeWindow).__basFrameArrivalTimes?.length,
          canvases: [...document.querySelectorAll('canvas')].map(canvas => ({
            width: canvas.width, height: canvas.height,
            background: canvas.getContext('2d')?.getImageData(5, 5, 1, 1).data[0],
            cell: canvas.getContext('2d')?.getImageData(42, 42, 1, 1).data[0],
          })),
        }));
        throw new Error(`No feedback marker: ${JSON.stringify(state)} (${String(error)})`);
      });
      await page.waitForFunction(() => {
        const probeWindow = window as FeedbackProbeWindow;
        return (probeWindow.__basOpenedWebSockets ?? 0) > 0;
      }, { timeout: 30000 });
      const streamSettingsResponse = await fetch(
        `${apiBase}/api/v1/recordings/live/${sessionId}/stream-settings`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ fps: 30 }),
        }
      );
      if (!streamSettingsResponse.ok) {
        throw new Error(`Could not inspect managed stream settings (${streamSettingsResponse.status}): ${await streamSettingsResponse.text()}`);
      }
      const streamSettings = await streamSettingsResponse.json() as {
        fps?: number;
        current_fps?: number;
        is_streaming?: boolean;
      };
      if (networkSession) {
        await networkSession.send('Network.emulateNetworkConditions', {
          offline: false,
          latency: 50,
          downloadThroughput: 1_250_000,
          uploadThroughput: 1_250_000,
          connectionType: 'wifi',
        });
      }
      const canvas = page.locator('canvas').first();
      const box = await canvas.boundingBox();
      if (!box) throw new Error('The BAS viewer canvas has no visible bounds');
      const dimensions = await canvas.evaluate((element) => ({
        width: (element as HTMLCanvasElement).width,
        height: (element as HTMLCanvasElement).height,
      }));
      const correlatedTimings: Array<{
        pointerEventMs: number;
        socketSendMs: number;
        appliedAckMs: number;
        canvasObservedMs: number;
        appliedSequence: number;
      }> = [];
      const appliedSequences: number[] = [];

      const observeSample = async (pointerIndex: number, inputSendIndex: number, wantedMarker: number): Promise<LiveObservation> => page.evaluate<LiveObservation>(({ pointerIndex: expectedPointer, inputSendIndex: expectedSend, marker: expectedMarker }: { pointerIndex: number; inputSendIndex: number; marker: number }) => {
        const probeWindow = window as FeedbackProbeWindow;
        const pointerTimes = probeWindow.__basPointerEventTimes ?? [];
        const inputEvents = probeWindow.__basInputEvents ?? [];
        const sends = inputEvents.filter(event => event.kind === 'recording_input');
        const pointerEventMs = pointerTimes[expectedPointer];
        const sent = sends[expectedSend];
        const applied = sent
          ? inputEvents.find(event => event.kind === 'recording_input_applied' && event.inputId === sent.inputId)
          : undefined;
        const canvas = document.querySelector('canvas');
        const context = canvas?.getContext('2d');
        if (!context) return { pointerEventCount: pointerTimes.length, pointerEventMs, sent, applied, marker: -1, canvasObservedMs: undefined };
        let marker = 0;
        for (let index = 0; index < 10; index++) {
          const pixel = context.getImageData(42 + index * 28, 42, 1, 1).data;
          if (pixel[0] > 128) marker |= 1 << (9 - index);
        }
        return {
          pointerEventCount: pointerTimes.length,
          pointerEventMs,
          sent,
          applied,
          marker,
          canvasObservedMs: marker === expectedMarker ? performance.now() : undefined,
        };
      }, { pointerIndex, inputSendIndex, marker: wantedMarker });

      for (let index = 0; index < count; index++) {
        const wantedMarker = index + 1;
        const counts = await page.evaluate(() => {
          const probeWindow = window as FeedbackProbeWindow;
          return {
            pointer: probeWindow.__basPointerEventTimes?.length ?? 0,
            sends: probeWindow.__basInputEvents?.filter(event => event.kind === 'recording_input').length ?? 0,
          };
        });
        const x = 200 + (index % Math.min(600, Math.max(1, dimensions.width - 300)));
        const y = 120 + Math.floor(index / 500);
        await page.mouse.move(
          box.x + box.width * x / dimensions.width,
          box.y + box.height * y / dimensions.height,
          { steps: 1 },
        );

        const deadline = performance.now() + 5000;
        let observation = await observeSample(counts.pointer, counts.sends, wantedMarker);
        while ((!observation.sent || !observation.applied || observation.marker !== wantedMarker) && performance.now() < deadline) {
          await new Promise(resolve => setTimeout(resolve, 5));
          observation = await observeSample(counts.pointer, counts.sends, wantedMarker);
        }
        if (!observation.sent || !observation.applied || observation.marker !== wantedMarker || observation.canvasObservedMs === undefined || observation.pointerEventMs === undefined) {
          throw new Error(`Input ${index + 1} did not correlate with its receipt and canvas pixels: ${JSON.stringify({ sent: Boolean(observation.sent), receipt: Boolean(observation.applied), marker: observation.marker, wantedMarker })}`);
        }
        if (typeof observation.applied.appliedSequence !== 'number') {
          throw new Error(`Input ${index + 1} receipt omitted applied_sequence`);
        }
        correlatedTimings.push({
          pointerEventMs: observation.pointerEventMs,
          socketSendMs: observation.sent.atMs,
          appliedAckMs: observation.applied.atMs,
          canvasObservedMs: observation.canvasObservedMs,
          appliedSequence: observation.applied.appliedSequence,
        });
        appliedSequences.push(observation.applied.appliedSequence);
      }

      const samplesMs = correlatedTimings.map(sample =>
        sample.canvasObservedMs - sample.pointerEventMs
      );
      const inputToSocketSendMs = correlatedTimings.map(sample =>
        sample.socketSendMs - sample.pointerEventMs
      );
      const socketSendToAckMs = correlatedTimings.map(sample =>
        sample.appliedAckMs - sample.socketSendMs
      );
      const ackToCanvasMs = correlatedTimings.map(sample =>
        sample.canvasObservedMs - sample.appliedAckMs
      );

      const summarize = (values: number[]): {
        p50Ms: number;
        p95Ms: number;
        p99Ms: number;
        minMs: number;
        maxMs: number;
      } => ({
        p50Ms: percentile(values, 0.50),
        p95Ms: percentile(values, 0.95),
        p99Ms: percentile(values, 0.99),
        minMs: Math.min(...values),
        maxMs: Math.max(...values),
      });
      const frameCadence = await page.evaluate(() => {
        const probeWindow = window as FeedbackProbeWindow;
        const intervals = (values: number[] = []): number[] =>
          values.slice(1).map((time, index) => time - (values[index] ?? time));
        return {
          arrivals: intervals(probeWindow.__basFrameArrivalTimes),
          draws: intervals(probeWindow.__basFrameDrawTimes),
          transportAges: [...(probeWindow.__basFrameTransportAges ?? [])],
          captureTimes: [...(probeWindow.__basFrameCaptureTimes ?? [])],
          decodeTimes: [...(probeWindow.__basFrameDecodeTimes ?? [])],
          arrivalToDraw: (probeWindow.__basFrameArrivalTimes ?? []).flatMap((arrival, index) => {
            const drawnAt = probeWindow.__basFrameDrawTimes?.[index];
            return drawnAt === undefined ? [] : [drawnAt - arrival];
          }),
          captureToDraw: (probeWindow.__basFrameCaptureTimes ?? []).flatMap((capturedAt, index) => {
            const drawnAt = probeWindow.__basFrameDrawTimes?.[index];
            return drawnAt === undefined ? [] : [drawnAt - capturedAt];
          }),
        };
      });
      const frameCaptureTimings = correlatedTimings.flatMap(sample => {
        const matchingCaptures = frameCadence.captureTimes.filter(
          time => time >= sample.pointerEventMs && time <= sample.canvasObservedMs
        );
        const capturedAt = matchingCaptures.at(-1);
        return capturedAt === undefined ? [] : [{
          inputToCaptureMs: capturedAt - sample.pointerEventMs,
          ackToCaptureMs: capturedAt - sample.appliedAckMs,
          captureToCanvasMs: sample.canvasObservedMs - capturedAt,
        }];
      });

      const report = {
        producer: 'playwright-driver/tests/integration/input-feedback.test.ts',
        cohort: networkProfile,
        scope: 'managed BAS recording input over WebSocket/HTTP fallback through Go input forwarding, driver page mutation, Go frame relay and BAS useFrameStream canvas draw',
        network: networkProfile === 'remote'
          ? { emulation: 'Chromium CDP Network.emulateNetworkConditions', rttMs: 50, throughputMbps: 10 }
          : { emulation: 'none', rttMs: 0, throughputMbps: null },
        browserVersion: browserOwner.browser.version(),
        viewport: dimensions,
        sampleCount: samplesMs.length,
        correlatedReceiptCount: appliedSequences.length,
        correlatedCanvasPaintCount: samplesMs.length,
        correlationComplete: samplesMs.length === count && appliedSequences.length === count,
        receiptSequencesMonotonic: appliedSequences.slice(0, -1).every((sequence, index) => appliedSequences[index + 1] > sequence),
        inputClock: 'single BAS workspace browser performance.now clock for capture-phase pointer event, WebSocket send/ack handlers and viewer-canvas marker scan',
        streamSettings,
        p50Ms: percentile(samplesMs, 0.50),
        p95Ms: percentile(samplesMs, 0.95),
        p99Ms: percentile(samplesMs, 0.99),
        minMs: Math.min(...samplesMs),
        maxMs: Math.max(...samplesMs),
        components: {
          inputToSocketSend: summarize(inputToSocketSendMs),
          socketSendToAppliedAck: summarize(socketSendToAckMs),
          appliedAckToCanvasPixels: summarize(ackToCanvasMs),
          frameArrivalInterval: summarize(frameCadence.arrivals),
          frameDrawInterval: summarize(frameCadence.draws),
          frameArrivalToDraw: summarize(frameCadence.arrivalToDraw),
          frameCaptureToDraw: summarize(frameCadence.captureToDraw),
          frameCaptureToArrival: summarize(frameCadence.transportAges),
          frameDecode: summarize(frameCadence.decodeTimes),
          frameCaptureTimings: {
            correlatedSamples: frameCaptureTimings.length,
            inputToCapture: summarize(frameCaptureTimings.map(sample => sample.inputToCaptureMs)),
            ackToCapture: summarize(frameCaptureTimings.map(sample => sample.ackToCaptureMs)),
            captureToCanvas: summarize(frameCaptureTimings.map(sample => sample.captureToCanvasMs)),
          },
        },
        samplesMs,
      };
      const withinBand = networkProfile === 'remote'
        ? report.p95Ms <= 200
        : report.p50Ms <= 50 && report.p95Ms <= 100 && report.p99Ms <= 200;
      // eslint-disable-next-line no-console
      console.log(`BAS_INTERACTIVE_FEEDBACK_LIVE_DIAGNOSTIC ${JSON.stringify(report)}`);
      expect(samplesMs).toHaveLength(count);
      expect(report.maxMs).toBeLessThan(500);
      expect(appliedSequences).toHaveLength(count);
      expect(report.receiptSequencesMonotonic).toBe(true);
      expect(report.correlationComplete).toBe(true);
      if (count === 1000) expect(withinBand).toBe(true);
    } finally {
      if (sessionId) {
        await fetch(`${apiBase}/api/v1/recordings/live/${sessionId}/stop`, { method: 'POST' }).catch(() => undefined);
        await fetch(`${apiBase}/api/v1/recordings/live/session/${sessionId}/close`, { method: 'POST' }).catch(() => undefined);
      }
      if (networkSession) await networkSession.detach().catch(() => undefined);
      await page.close();
    }
  }, 180000);
});
