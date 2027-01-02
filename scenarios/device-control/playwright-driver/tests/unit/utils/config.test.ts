import { loadConfig } from '../../../src/config';

describe('Config', () => {
  let env: Record<string, string | undefined>;

  beforeEach(() => {
    env = { PLAYWRIGHT_DRIVER_PORT: '39400' };
  });

  it('only exposes the development drill setting where it can take effect', () => {
    const key = 'PLAYWRIGHT_DRIVER_FAULT_CONTROL';
    expect(loadConfig(env).faultControl.enabled).toBe(true);
    expect(loadConfig({ ...env, [key]: '0' }).faultControl.enabled).toBe(false);
    expect(() => loadConfig({ ...env, [key]: 'typo' })).toThrow(key);
    const prod = loadConfig({ ...env, NODE_ENV: 'production', [key]: 'true' });
    expect(prod.faultControl.enabled).toBe(false);
    expect(prod.diagnostics.all_options?.internal.map(item => item.env_var)).not.toContain(key);
  });

  describe('observability summary', () => {
    it('marks every process-start option as unavailable for runtime editing', () => {
      const summary = loadConfig(env).diagnostics;
      const options = Object.values(summary.all_options ?? {}).flat();

      const names = options.map(option => option.env_var);
      expect(new Set(names).size).toBe(summary.total_count);
      expect(names).toContain('FRAME_STREAMING_CDP_ACK_TIMEOUT_MS');
      expect(names).not.toContain('RECORDING_INPUT_DEBOUNCE_MS');
      expect(names).not.toContain('AI_ACTION_TIMEOUT_MS');
      expect(options.every(option => option.editable === false)).toBe(true);
    });

    it.each([
      ['unset', undefined, false],
      ['set to default', '', false],
      ['modified', 'synthetic-recovery-credential', true],
    ])('redacts recovery credential in serialized %s summary while preserving metadata', (_state, value, modified) => {
      if (value === undefined) delete env.PLAYWRIGHT_DRIVER_ADMIN_SECRET;
      else env.PLAYWRIGHT_DRIVER_ADMIN_SECRET = value;

      const summary = loadConfig(env).diagnostics;
      const internal = summary.all_options?.internal.find(option => option.env_var === 'PLAYWRIGHT_DRIVER_ADMIN_SECRET');
      expect(internal).toMatchObject({
        current_value: modified ? '[REDACTED]' : '',
        default_value: '',
        is_modified: modified,
        description: expect.any(String),
      });
      const serialized = JSON.stringify(summary);
      expect(serialized).not.toContain('synthetic-recovery-credential');
      expect(loadConfig(env).server.adminSecret).toBe(value?.trim() ?? '');
      if (modified) {
        expect(summary.modified_options?.find(option => option.env_var === 'PLAYWRIGHT_DRIVER_ADMIN_SECRET'))
          .toMatchObject({ current_value: '[REDACTED]', default_value: '' });
      }
    });
  });

  describe('loadConfig', () => {
    it('should load default configuration', () => {
      const config = loadConfig(env);

      expect(config.server.port).toBe(39400);
      expect(config.server.host).toBe('127.0.0.1');
      expect(config.browser.headless).toBe(true);
      if (process.platform === 'linux') expect(config.browser.args).toContain('--disable-gpu');
      expect(config.session.maxConcurrent).toBe(10);
      expect(config.telemetry.screenshot.enabled).toBe(true);
      expect(config.logging.level).toBe('info');
      expect(config.metrics.enabled).toBe(true);
    });

    it('should override port from environment', () => {
      env.PLAYWRIGHT_DRIVER_PORT = '9999';
      const config = loadConfig(env);

      expect(config.server.port).toBe(9999);
    });

    it('allows an explicit GPU opt-in without contradictory launch flags', () => {
      env.BROWSER_ARGS = ' --enable-gpu, --some-option ';
      const args = loadConfig(env).browser.args;
      expect(args).toContain('--enable-gpu');
      expect(args).toContain('--some-option');
      expect(args).not.toContain('--disable-gpu');
    });

    it('should override host from environment', () => {
      env.PLAYWRIGHT_DRIVER_HOST = '0.0.0.0';
      const config = loadConfig(env);

      expect(config.server.host).toBe('0.0.0.0');
    });

    it('should set headless to false when HEADLESS=false', () => {
      env.HEADLESS = 'false';
      const config = loadConfig(env);

      expect(config.browser.headless).toBe(false);
    });

    it('respects HEADLESS=true', () => {
      env.HEADLESS = 'true';
      const config = loadConfig(env);

      expect(config.browser.headless).toBe(true);
    });

    it('should set browser executable path from environment', () => {
      env.BROWSER_EXECUTABLE_PATH = '/path/to/chrome';
      const config = loadConfig(env);

      expect(config.browser.executablePath).toBe('/path/to/chrome');
    });

    it('loads an opt-in deterministic microphone fixture path', () => {
      env.DEVICE_CONTROL_BROWSER_FAKE_MICROPHONE_FILE = ' /fixtures/reference.wav ';
      const config = loadConfig(env);

      expect(config.browser.fakeMicrophoneFile).toBe('/fixtures/reference.wav');
    });

    it('should set ignoreHTTPSErrors when enabled', () => {
      env.IGNORE_HTTPS_ERRORS = 'true';
      const config = loadConfig(env);

      expect(config.browser.ignoreHTTPSErrors).toBe(true);
    });

    it('should override max sessions from environment', () => {
      env.MAX_SESSIONS = '20';
      const config = loadConfig(env);

      expect(config.session.maxConcurrent).toBe(20);
    });

    it('should override session idle timeout from environment', () => {
      env.SESSION_IDLE_TIMEOUT_MS = '600000';
      const config = loadConfig(env);

      expect(config.session.idleTimeoutMs).toBe(600000);
    });

    it('should disable screenshots when SCREENSHOT_ENABLED=false', () => {
      env.SCREENSHOT_ENABLED = 'false';
      const config = loadConfig(env);

      expect(config.telemetry.screenshot.enabled).toBe(false);
    });

    it('should set screenshot quality from environment', () => {
      env.SCREENSHOT_QUALITY = '90';
      const config = loadConfig(env);

      expect(config.telemetry.screenshot.quality).toBe(90);
    });

    it('should enable HAR recording when HAR_ENABLED=true', () => {
      env.HAR_ENABLED = 'true';
      const config = loadConfig(env);

      expect(config.telemetry.har.enabled).toBe(true);
    });

    it('should set log level from environment', () => {
      env.LOG_LEVEL = 'debug';
      const config = loadConfig(env);

      expect(config.logging.level).toBe('debug');
    });

    it('should disable metrics when METRICS_ENABLED=false', () => {
      env.METRICS_ENABLED = 'false';
      const config = loadConfig(env);

      expect(config.metrics.enabled).toBe(false);
    });

    it('should override metrics port from environment', () => {
      env.METRICS_PORT = '8080';
      const config = loadConfig(env);

      expect(config.metrics.port).toBe(8080);
    });

    it('rejects missing or invalid limits without echoing private input', () => {
      expect(() => loadConfig({})).toThrow('PLAYWRIGHT_DRIVER_PORT');
      for (const [key, raw] of Object.entries({
        PLAYWRIGHT_DRIVER_PORT: '39400junk',
        REQUEST_TIMEOUT_MS: '100ms',
        MAX_SESSIONS: '7.2',
        SCREENSHOT_QUALITY: '101',
        FRAME_STREAMING_CDP_MAX_ACK_FAILURES: '-1',
        RECORDING_MIN_SELECTOR_CONFIDENCE: '0.5oops',
        LOG_LEVEL: 'private-destination',
        HEADLESS: 'not-a-boolean',
      })) {
        const invalid = () => loadConfig({ ...env, [key]: raw });
        expect(invalid).toThrow(key);
        expect(invalid).not.toThrow('private-destination');
      }
    });

    it('reports effective settings for the running instance and masks private arguments', () => {
      const source = { ...env, HEADLESS: '0', BROWSER_ARGS: '--private-argument',
        HISTORY_CALLBACK_URL: 'http://private-host', DEVICE_CONTROL_BROWSER_FAKE_MICROPHONE_FILE: '/private/file',
        FRAME_STREAMING_CDP_FRAME_LOG_INTERVAL: '0', MAX_SESSIONS: '007' };
      const config = loadConfig(source);
      source.MAX_SESSIONS = '42';
      expect(config.session.maxConcurrent).toBe(7);
      expect(config.browser.headless).toBe(false);
      expect(Object.isFrozen(config.frameStreaming.cdp)).toBe(true);
      expect(Object.isFrozen(config.diagnostics.modified_options)).toBe(true);
      const serialized = JSON.stringify(config.diagnostics);
      expect(serialized).not.toContain('private-argument');
      expect(serialized).not.toContain('private-host');
      expect(serialized).not.toContain('/private/file');
      const options = Object.values(config.diagnostics.all_options ?? {}).flat();
      expect(options.find(row => row.env_var === 'MAX_SESSIONS')).toMatchObject({ current_value: '7' });
      expect(options.find(row => row.env_var === 'HEADLESS')).toMatchObject({ current_value: 'false' });
      expect(options.find(row => row.env_var === 'FRAME_STREAMING_CDP_FRAME_LOG_INTERVAL')).toMatchObject({
        current_value: '0', default_value: '60', is_modified: true, min: 0,
      });
    });
  });
});
