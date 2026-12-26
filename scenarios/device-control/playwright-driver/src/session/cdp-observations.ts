import type { CDPSession, Page } from 'playwright-core';

/** Console and network are the two CDP event modalities Device Control exposes. */
export type ObservationModality = 'console' | 'network';

export const OBSERVATION_MODALITIES: readonly ObservationModality[] = ['console', 'network'];

/** One bounded, projected DevTools event. Mirrors the Go CDP observer shape. */
export interface CDPObservation {
  modality: ObservationModality;
  kind: string;
  data: Record<string, unknown>;
}

const MAX_TEXT_BYTES = 8 * 1024;
const MAX_CONSOLE_ARGS = 32;
const MAX_CONSOLE_VALUE_BYTES = 4 * 1024;

/** Normalize a modality query selection, failing closed on unknown names. */
export function parseObservationModalities(values: readonly string[]): ObservationModality[] {
  const selected: ObservationModality[] = [];
  for (const raw of values) {
    for (const part of raw.split(',')) {
      const value = part.trim().toLowerCase();
      if (!value) continue;
      if (value !== 'console' && value !== 'network') {
        throw new Error('modality must select console and/or network');
      }
      if (!selected.includes(value)) selected.push(value);
    }
  }
  if (selected.length === 0) {
    throw new Error('modality must select console and/or network');
  }
  return selected;
}

function boundedText(value: unknown, limit = MAX_TEXT_BYTES): string {
  if (typeof value !== 'string') {
    if (value === undefined || value === null) return '';
    try {
      value = JSON.stringify(value);
    } catch {
      value = String(value);
    }
  }
  const text = value as string;
  if (Buffer.byteLength(text, 'utf8') <= limit) return text;
  return Buffer.from(text, 'utf8').subarray(0, limit).toString('utf8');
}

function consoleArg(arg: unknown): string {
  if (!arg || typeof arg !== 'object') return '';
  const entry = arg as { type?: unknown; value?: unknown; description?: unknown; unserializableValue?: unknown };
  if (typeof entry.unserializableValue === 'string') return boundedText(entry.unserializableValue, MAX_CONSOLE_VALUE_BYTES);
  if (typeof entry.value === 'string') return boundedText(entry.value, MAX_CONSOLE_VALUE_BYTES);
  if (entry.value !== undefined && entry.value !== null) {
    return boundedText(entry.value, MAX_CONSOLE_VALUE_BYTES);
  }
  if (typeof entry.description === 'string') return boundedText(entry.description, MAX_CONSOLE_VALUE_BYTES);
  return typeof entry.type === 'string' ? entry.type : '';
}

/**
 * Project one raw CDP protocol event into the bounded observation contract.
 * Unsupported methods and command results yield no observation. This is the
 * same projection the Go observer uses for externally discovered CDP surfaces,
 * so browser-session events and device events read the same way.
 */
export function projectCDPEvent(method: string, params: unknown): CDPObservation | undefined {
  if (!method || !params || typeof params !== 'object') return undefined;
  const input = params as Record<string, unknown>;
  switch (method) {
    case 'Runtime.consoleAPICalled': {
      const args = Array.isArray(input.args) ? input.args.slice(0, MAX_CONSOLE_ARGS) : [];
      return {
        modality: 'console',
        kind: 'console',
        data: {
          type: typeof input.type === 'string' ? boundedText(input.type, 64) : '',
          values: args.map(consoleArg),
        },
      };
    }
    case 'Runtime.exceptionThrown': {
      const details = (input.exceptionDetails ?? {}) as Record<string, unknown>;
      return {
        modality: 'console',
        kind: 'exception',
        data: {
          text: boundedText(details.text),
          url: boundedText(details.url),
        },
      };
    }
    case 'Log.entryAdded': {
      const entry = (input.entry ?? {}) as Record<string, unknown>;
      return {
        modality: 'console',
        kind: 'log',
        data: {
          level: boundedText(entry.level, 64),
          text: boundedText(entry.text),
          url: boundedText(entry.url),
        },
      };
    }
    case 'Network.requestWillBeSent': {
      const request = (input.request ?? {}) as Record<string, unknown>;
      return {
        modality: 'network',
        kind: 'request',
        data: {
          request_id: boundedText(input.requestId, 256),
          method: boundedText(request.method, 32),
          url: boundedText(request.url),
          resource_type: boundedText(input.type, 64),
        },
      };
    }
    case 'Network.responseReceived': {
      const response = (input.response ?? {}) as Record<string, unknown>;
      return {
        modality: 'network',
        kind: 'response',
        data: {
          request_id: boundedText(input.requestId, 256),
          status: typeof response.status === 'number' ? response.status : 0,
          url: boundedText(response.url),
          mime_type: boundedText(response.mimeType, 256),
        },
      };
    }
    case 'Network.loadingFailed':
      return {
        modality: 'network',
        kind: 'failure',
        data: {
          request_id: boundedText(input.requestId, 256),
          error_text: boundedText(input.errorText),
          resource_type: boundedText(input.type, 64),
        },
      };
    default:
      return undefined;
  }
}

export interface PageObservationOptions {
  /** Called after the CDP session is attached and before domains are enabled. */
  onReady?: () => void;
  /** Called at most once when the observation ends, with a reason when unexpected. */
  onClose?: (reason?: string) => void;
}

export interface PageObservationHandle {
  stop(): Promise<void>;
}

/**
 * Attach a read-only CDPSession to the session's current page and stream
 * projected console/network events. It never evaluates scripts, reads page
 * storage or navigates. The driver owns the browser and the session lease; no
 * raw CDP endpoint or handle leaves this process.
 */
export async function startPageObservations(
  page: Page,
  modalities: readonly ObservationModality[],
  emit: (observation: CDPObservation) => void,
  options: PageObservationOptions = {},
): Promise<PageObservationHandle> {
  const session: CDPSession = await page.context().newCDPSession(page);
  let stopped = false;
  let closing: Promise<void> | undefined;
  let closeNotified = false;
  const notifyClose = (reason?: string): void => {
    if (closeNotified) return;
    closeNotified = true;
    options.onClose?.(reason);
  };

  const listen = (method: string): void => {
    session.on(method as never, (params: unknown) => {
      if (stopped) return;
      const observation = projectCDPEvent(method, params);
      if (observation && modalities.includes(observation.modality)) emit(observation);
    });
  };
  const runtimeMethods = ['Runtime.consoleAPICalled', 'Runtime.exceptionThrown', 'Log.entryAdded'];
  const networkMethods = [
    'Network.requestWillBeSent',
    'Network.responseReceived',
    'Network.loadingFailed',
  ];
  for (const method of runtimeMethods) listen(method);
  for (const method of networkMethods) listen(method);

  const stop = (reason?: string): Promise<void> => {
    if (closing) return closing;
    stopped = true;
    notifyClose(reason);
    page.off('close', onPageClose);
    closing = (async () => {
      try {
        if (!page.isClosed()) await session.detach();
      } catch {
        // A page or browser that already closed detaches with the context.
      }
    })();
    return closing;
  };
  const onPageClose = (): void => {
    void stop('page closed');
  };
  page.once('close', onPageClose);

  options.onReady?.();
  try {
    if (modalities.includes('console')) {
      await session.send('Runtime.enable');
      await session.send('Log.enable');
    }
    if (modalities.includes('network')) {
      await session.send('Network.enable');
    }
  } catch (error) {
    await stop(error instanceof Error ? error.message : 'CDP setup failed');
    throw error;
  }
  return { stop: () => stop() };
}
