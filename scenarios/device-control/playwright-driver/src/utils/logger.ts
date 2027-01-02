import { createHmac, randomBytes } from 'node:crypto';
import type { Config } from '../config';

/**
 * Log context categories for consistent signal prefixing.
 * Use these to ensure logs are easily searchable and categorized.
 */
export const LogContext = {
  SERVER: 'server',
  SESSION: 'session',
  BROWSER: 'browser',
  INSTRUCTION: 'instruction',
  RECORDING: 'recording',
  CLEANUP: 'cleanup',
  TELEMETRY: 'telemetry',
  HEALTH: 'health',
  /**
   * Script injection diagnostics.
   * Logs related to injecting recording scripts into pages.
   * Use for debugging injection failures or verification.
   */
  INJECTION: 'injection',
  /**
   * Event flow tracing.
   * Logs related to events flowing from browser to Node.js.
   * Use for debugging event communication issues.
   */
  EVENT_FLOW: 'event-flow',
  /**
   * Configuration changes.
   * Logs related to runtime configuration updates.
   */
  CONFIG: 'config',
} as const;

export type LogContextType = (typeof LogContext)[keyof typeof LogContext];

type Settings = Config['logging'];
type Level = Settings['level'];
type Write = (event: string, details?: unknown) => void;
export type Logger = Record<Level, Write>;
const priorities: Record<Level, number> = { debug: 0, info: 1, warn: 2, error: 3 };

// Browser error messages, page URLs, field names and diagnostic objects can
// contain credentials. Service logs accept only operational measurements.
// An opaque, process-local tag correlates events without disclosing a lease.
const key = randomBytes(32);
const measurements = [
  'statusCode', 'kind', 'durationMs', 'elapsedMs', 'attempt', 'retryable',
  'timeoutMs', 'port', 'fps', 'frames', 'droppedFrames', 'sizeBytes',
  'count', 'queued', 'active', 'headless', 'enabled', 'success', 'status',
] as const;

function fields(details: unknown): Record<string, number | string | boolean> {
  const out: Record<string, number | string | boolean> = {};
  if (!details || typeof details !== 'object') return out;
  const values = details as Record<string, unknown>;
  for (const name of measurements) {
    const value = values[name];
    if (typeof value === 'boolean' || (typeof value === 'number' && Number.isFinite(value))) {
      out[name] = value;
    }
  }
  if (typeof values.sessionId === 'string' && values.sessionId) {
    out.session = createHmac('sha256', key).update(values.sessionId).digest('hex').slice(0, 16);
  }
  if (typeof values.errorCode === 'string' && /^[A-Z][A-Z0-9_]{1,62}$/.test(values.errorCode)) {
    out.errorCode = values.errorCode;
  }
  return out;
}

let blocked = false;
function emit(line: string): void {
  if (blocked || process.env.NODE_ENV === 'test') return;
  if (!process.stdout.write(line + '\n')) {
    blocked = true;
    process.stdout.once('drain', () => { blocked = false; });
  }
}

export function createLogger({ logging }: Pick<Config, 'logging'>, write = emit): Logger {
  function log(level: Level): Write {
    return (event, details) => {
      if (priorities[level] < priorities[logging.level]) return;
      // Events are short developer-authored labels. Never interpolate the
      // message field on metadata into an event, even on startup failure.
      const message = typeof event === 'string' && event.length <= 160 &&
        !/[\r\n?=&@]|:\/\//.test(event) ? event : 'driver event';
      const timestamp = new Date().toISOString();
      const data = fields(details);
      write(logging.format === 'json'
        ? JSON.stringify({ timestamp, level, message, ...data })
        : `${timestamp} [${level}] ${message} ${JSON.stringify(data)}`);
    };
  }
  return { error: log('error'), warn: log('warn'), info: log('info'), debug: log('debug') };
}

export let logger = createLogger({ logging: { level: 'info', format: 'json' } });

export function setLogger(next: Logger): void {
  logger = next;
}

export function scopedLog(context: LogContextType, event: string): string {
  return `${context}: ${event}`;
}

export function createNoOpLogger(): Logger {
  const noop = () => {};
  return { error: noop, warn: noop, info: noop, debug: noop };
}
