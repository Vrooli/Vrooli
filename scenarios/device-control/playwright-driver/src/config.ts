import type { ConfigComponent, ConfigOption, ConfigTier } from './observability/types';

type Environment = Readonly<Record<string, string | undefined>>;

// Capture defaults are also used by standalone strategies with no driver process.
export const cdpDefaults = Object.freeze({
  ackTimeoutMs: 1000,
  maxAckFailures: 5,
  frameLogInterval: 60,
  pageCheckIntervalMs: 100,
});

// The driver resolves settings once. A value and its public diagnostic row
// come from the same typed read. Only approved fields reach diagnostics.
export function loadConfig(env: Environment = process.env) {
  const read = new Settings(env);
  const headless = read.boolean('HEADLESS', true, 'internal', 'Launch managed Chromium without a display');
  const args = read.privateText('BROWSER_ARGS', '', 'internal', 'Extra browser arguments (comma-separated)').split(',').map(arg => arg.trim()).filter(Boolean);
  if (process.platform === 'linux' && headless && !args.includes('--enable-gpu') && !args.includes('--disable-gpu')) {
    args.unshift('--disable-gpu');
  }
  return freeze({
    server: {
      port: read.integer('PLAYWRIGHT_DRIVER_PORT', undefined, 1, 65535, 'essential', 'HTTP server port'),
      host: read.text('PLAYWRIGHT_DRIVER_HOST', '127.0.0.1', 'internal', 'HTTP server host'),
      requestTimeout: read.integer('REQUEST_TIMEOUT_MS', 300000, 1000, 7200000, 'internal', 'Request timeout'),
      maxRequestSize: read.integer('MAX_REQUEST_SIZE', 5242880, 1024, 52428800, 'internal', 'Max request body size (bytes)'),
      adminSecret: read.privateText('PLAYWRIGHT_DRIVER_ADMIN_SECRET', '', 'internal', 'Shared secret required for loopback administrative session recovery'),
    },
    browser: {
      headless,
      executablePath: read.privateText('BROWSER_EXECUTABLE_PATH', undefined, 'internal', 'Custom browser path'),
      preferSystemChrome: read.boolean('DEVICE_CONTROL_BROWSER_PREFER_SYSTEM_CHROME', true, 'advanced', 'Prefer the host-installed Chrome over the bundled Playwright browser for managed sessions'),
      args,
      ignoreHTTPSErrors: read.boolean('IGNORE_HTTPS_ERRORS', false, 'internal', 'Ignore HTTPS certificate errors'),
      fakeMicrophoneFile: read.privateText('DEVICE_CONTROL_BROWSER_FAKE_MICROPHONE_FILE', undefined, 'internal', 'Absolute WAV path for Chromium fake microphone capture during deterministic media qualification'),
    },
    session: {
      maxConcurrent: read.integer('MAX_SESSIONS', 10, 1, 100, 'essential', 'Maximum parallel browser sessions'),
      idleTimeoutMs: read.integer('SESSION_IDLE_TIMEOUT_MS', 300000, 10000, 7200000, 'advanced', 'Session idle TTL (5 min default)'),
      cleanupIntervalMs: read.integer('CLEANUP_INTERVAL_MS', 60000, 5000, 600000, 'internal', 'Session cleanup interval'),
    },
    execution: {
      defaultTimeoutMs: read.integer('EXECUTION_DEFAULT_TIMEOUT_MS', 30000, 1000, 300000, 'essential', 'Default timeout for operations (click, type, etc.)'),
      navigationTimeoutMs: read.integer('EXECUTION_NAVIGATION_TIMEOUT_MS', 45000, 5000, 300000, 'advanced', 'Navigation timeout (goto, reload)'),
      waitTimeoutMs: read.integer('EXECUTION_WAIT_TIMEOUT_MS', 30000, 1000, 300000, 'advanced', 'Wait timeout (waitForSelector)'),
      assertionTimeoutMs: read.integer('EXECUTION_ASSERTION_TIMEOUT_MS', 15000, 1000, 120000, 'advanced', 'Assertion timeout'),
    },
    recording: {
      minSelectorConfidence: read.float('RECORDING_MIN_SELECTOR_CONFIDENCE', 0.3, 0, 1, 'internal', 'Selector confidence threshold (0-1)'),
      defaultSwipeDistance: read.integer('RECORDING_DEFAULT_SWIPE_DISTANCE', 300, 50, 1000, 'internal', 'Default swipe distance (px)'),
      selector: {
        maxCssDepth: read.integer('RECORDING_MAX_CSS_DEPTH', 5, 2, 10, 'internal', 'CSS path max depth'),
        includeXPath: read.boolean('RECORDING_INCLUDE_XPATH', true, 'internal', 'Include XPath selectors'),
      },
    },
    telemetry: {
      screenshot: {
        enabled: read.boolean('SCREENSHOT_ENABLED', true, 'advanced', 'Screenshot collection'),
        fullPage: read.boolean('SCREENSHOT_FULL_PAGE', false, 'internal', 'Full page screenshots (may cause viewport oscillation)'),
        quality: read.integer('SCREENSHOT_QUALITY', 80, 1, 100, 'advanced', 'Screenshot JPEG quality'),
        maxSizeBytes: read.integer('SCREENSHOT_MAX_SIZE', 512000, 1024, 10485760, 'internal', 'Max screenshot size (bytes)'),
      },
      dom: {
        enabled: read.boolean('DOM_ENABLED', true, 'advanced', 'DOM snapshot collection'),
        maxSizeBytes: read.integer('DOM_MAX_SIZE', 524288, 1024, 10485760, 'internal', 'Max DOM snapshot size (bytes)'),
      },
      console: {
        enabled: read.boolean('CONSOLE_ENABLED', true, 'advanced', 'Console log collection'),
        maxEntries: read.integer('CONSOLE_MAX_ENTRIES', 100, 1, 10000, 'internal', 'Max console entries'),
      },
      network: {
        enabled: read.boolean('NETWORK_ENABLED', true, 'advanced', 'Network event collection'),
        maxEvents: read.integer('NETWORK_MAX_EVENTS', 200, 1, 10000, 'internal', 'Max network events'),
      },
      har: {
        enabled: read.boolean('HAR_ENABLED', false, 'internal', 'HAR recording'),
      },
    },
    logging: {
      level: read.enum('LOG_LEVEL', 'info', ['debug', 'info', 'warn', 'error'], 'essential', 'Log verbosity level'),
      format: read.enum('LOG_FORMAT', 'json', ['json', 'text'], 'internal', 'Log format'),
    },
    metrics: {
      enabled: read.boolean('METRICS_ENABLED', true, 'essential', 'Prometheus metrics endpoint'),
      port: read.integer('METRICS_PORT', 9090, 1, 65535, 'internal', 'Metrics server port'),
    },
    frameStreaming: {
      useScreencast: read.boolean('FRAME_STREAMING_USE_SCREENCAST', true, 'internal', 'Use CDP screencast for streaming'),
      fallbackToPolling: read.boolean('FRAME_STREAMING_FALLBACK', true, 'internal', 'Fall back to polling if screencast fails'),
      cdp: {
        ackTimeoutMs: read.integer('FRAME_STREAMING_CDP_ACK_TIMEOUT_MS', cdpDefaults.ackTimeoutMs, 100, 10000, 'internal', 'CDP frame ACK timeout'),
        maxAckFailures: read.integer('FRAME_STREAMING_CDP_MAX_ACK_FAILURES', cdpDefaults.maxAckFailures, 1, 100, 'internal', 'Max CDP ACK failures before error'),
        frameLogInterval: read.integer('FRAME_STREAMING_CDP_FRAME_LOG_INTERVAL', cdpDefaults.frameLogInterval, 0, 1000, 'internal', 'Log stats every N frames (0 = disable)'),
        pageCheckIntervalMs: read.integer('FRAME_STREAMING_CDP_PAGE_CHECK_INTERVAL_MS', cdpDefaults.pageCheckIntervalMs, 50, 5000, 'internal', 'Multi-tab check interval'),
      },
    },
    performance: {
      enabled: read.boolean('PLAYWRIGHT_DRIVER_PERF_ENABLED', false, 'internal', 'Performance debug mode'),
      includeTimingHeaders: read.boolean('PLAYWRIGHT_DRIVER_PERF_INCLUDE_HEADERS', true, 'internal', 'Include timing headers'),
      logSummaryInterval: read.integer('PLAYWRIGHT_DRIVER_PERF_LOG_INTERVAL', 60, 0, 1000, 'internal', 'Performance log interval (frames)'),
      bufferSize: read.integer('PLAYWRIGHT_DRIVER_PERF_BUFFER_SIZE', 100, 1, 1000, 'internal', 'Performance buffer size'),
    },
    history: {
      callbackUrl: read.privateText('HISTORY_CALLBACK_URL', '', 'internal', 'URL to POST history entries when navigation occurs'),
      thumbnailEnabled: read.boolean('HISTORY_THUMBNAIL_ENABLED', false, 'internal', 'Opt in to masked thumbnails for browser history'),
      thumbnailQuality: read.integer('HISTORY_THUMBNAIL_QUALITY', 60, 10, 100, 'internal', 'JPEG quality for history thumbnails'),
    },
    faultControl: {
      enabled: env.NODE_ENV !== 'production' &&
        read.boolean('PLAYWRIGHT_DRIVER_FAULT_CONTROL', true, 'internal', 'Allow loopback administrative fault drills outside production'),
    },
    diagnostics: read.summary(),
  });
}

export type Config = ReturnType<typeof loadConfig>;

function freeze<T>(value: T): T {
  if (value && typeof value === 'object') {
    for (const item of Object.values(value)) freeze(item);
    Object.freeze(value);
  }
  return value;
}

type Details = Pick<ConfigOption, 'data_type' | 'min' | 'max' | 'enum_values'>;

class Settings {
  private readonly options: ConfigOption[] = [];

  constructor(private readonly env: Environment) {}

  private record<T>(name: string, value: T, fallback: T | undefined, tier: ConfigTier, description: string, details: Details, redact = false): T {
    this.options.push({
      env_var: name,
      current_value: redact && value ? '[REDACTED]' : String(value ?? ''),
      default_value: String(fallback ?? ''),
      is_modified: value !== fallback,
      tier,
      description,
      editable: false,
      ...details,
    });
    return value;
  }

  private numeric(name: string, fallback: number | undefined, min: number, max: number, tier: ConfigTier, description: string, type: 'integer' | 'float'): number {
    const raw = this.env[name]?.trim();
    const value = raw ? Number(raw) : fallback;
    if (value === undefined) throw new Error('Missing required environment variable ' + name);
    if (!Number.isFinite(value) || (type === 'integer' && !Number.isInteger(value)) ||
        (raw && !/^-?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$/.test(raw)) || value < min || value > max) {
      const kind = type === 'integer' ? 'an integer' : 'a number';
      throw new Error(name + ' must be ' + kind + ' between ' + min + ' and ' + max);
    }
    return this.record(name, value, fallback, tier, description, { data_type: type, min, max });
  }

  integer(name: string, fallback: number | undefined, min: number, max: number, tier: ConfigTier, description: string): number {
    return this.numeric(name, fallback, min, max, tier, description, 'integer');
  }

  float(name: string, fallback: number, min: number, max: number, tier: ConfigTier, description: string): number {
    return this.numeric(name, fallback, min, max, tier, description, 'float');
  }

  boolean(name: string, fallback: boolean, tier: ConfigTier, description: string): boolean {
    const raw = this.env[name]?.trim().toLowerCase();
    if (raw && !['true', 'false', '1', '0'].includes(raw)) throw new Error(name + ' must be true or false');
    const value = raw ? raw === 'true' || raw === '1' : fallback;
    return this.record(name, value, fallback, tier, description, { data_type: 'boolean' });
  }

  enum<T extends string>(name: string, fallback: T, choices: T[], tier: ConfigTier, description: string): T {
    const raw = this.env[name]?.trim().toLowerCase() || fallback;
    const value = choices.find(choice => raw === choice);
    if (value === undefined) throw new Error(name + ' must be one of ' + choices.join(', '));
    return this.record(name, value, fallback, tier, description, { data_type: 'enum', enum_values: choices });
  }

  text(name: string, fallback: string, tier: ConfigTier, description: string): string {
    return this.record(name, this.env[name]?.trim() || fallback, fallback, tier, description, { data_type: 'string' });
  }

  privateText<T extends string | undefined>(name: string, fallback: T, tier: ConfigTier, description: string): string | T {
    return this.record(name, this.env[name]?.trim() || fallback, fallback, tier, description, { data_type: 'string' }, true);
  }

  summary(): ConfigComponent {
    const grouped: Record<ConfigTier, ConfigOption[]> = { essential: [], advanced: [], internal: [] };
    const counts = { essential: 0, advanced: 0, internal: 0 };
    const changes = [];
    for (const row of this.options.sort((a, b) => a.env_var.localeCompare(b.env_var))) {
      grouped[row.tier].push(row);
      if (!row.is_modified) continue;
      const { env_var, tier, description, current_value, default_value } = row;
      counts[tier]++;
      changes.push({ env_var, tier, description, current_value, default_value });
    }
    return {
      summary: changes.length ? changes.length + ' of ' + this.options.length + ' settings supplied at startup' : 'Using startup defaults',
      total_count: this.options.length,
      modified_count: changes.length,
      by_tier: counts,
      modified_options: changes.length ? changes : undefined,
      all_options: grouped,
    };
  }
}
