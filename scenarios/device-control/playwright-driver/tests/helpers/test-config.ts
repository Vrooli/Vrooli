import { loadConfig, type Config } from '../../src/config';

/**
 * Recursive partial type for deep object overrides
 */
type DeepPartial<T> = T extends object
  ? {
      [P in keyof T]?: DeepPartial<T[P]>;
    }
  : T;

/**
 * Create a test configuration with sensible defaults
 */
export function createTestConfig(overrides?: DeepPartial<Config>): Config {
  const defaultConfig = structuredClone(loadConfig({
    PLAYWRIGHT_DRIVER_PORT: '39400',
    BROWSER_EXECUTABLE_PATH: process.env.BROWSER_EXECUTABLE_PATH,
    NODE_ENV: 'production',
  }));

  return {
    ...defaultConfig,
    ...overrides,
    diagnostics: defaultConfig.diagnostics,
    faultControl: { ...defaultConfig.faultControl, ...overrides?.faultControl },
    server: { ...defaultConfig.server, ...overrides?.server },
    browser: {
      ...defaultConfig.browser,
      ...overrides?.browser,
      args: (overrides?.browser?.args as string[]) ?? defaultConfig.browser.args,
    },
    session: { ...defaultConfig.session, ...overrides?.session },
    execution: { ...defaultConfig.execution, ...overrides?.execution },
    recording: {
      ...defaultConfig.recording,
      ...overrides?.recording,
      selector: { ...defaultConfig.recording.selector, ...overrides?.recording?.selector },
    },
    telemetry: {
      screenshot: { ...defaultConfig.telemetry.screenshot, ...overrides?.telemetry?.screenshot },
      console: { ...defaultConfig.telemetry.console, ...overrides?.telemetry?.console },
      network: { ...defaultConfig.telemetry.network, ...overrides?.telemetry?.network },
      dom: { ...defaultConfig.telemetry.dom, ...overrides?.telemetry?.dom },
      har: { ...defaultConfig.telemetry.har, ...overrides?.telemetry?.har },
    },
    logging: { ...defaultConfig.logging, ...overrides?.logging },
    metrics: { ...defaultConfig.metrics, ...overrides?.metrics },
    frameStreaming: {
      ...defaultConfig.frameStreaming,
      ...overrides?.frameStreaming,
      cdp: { ...defaultConfig.frameStreaming.cdp, ...overrides?.frameStreaming?.cdp },
    },
    performance: { ...defaultConfig.performance, ...overrides?.performance },
    history: {
      ...defaultConfig.history,
      ...overrides?.history,
      callbackUrl: overrides?.history?.callbackUrl ?? defaultConfig.history.callbackUrl,
    },
  };
}
