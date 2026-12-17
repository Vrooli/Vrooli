import { buildContext } from '../../../src/session/context-builder';
import type { SessionSpec } from '../../../src/types';
import type { BrowserContextOptions } from 'playwright-core';
import { createMockBrowser, createTestConfig } from '../../helpers';
import { interactionStateForContext } from '../../../src/session/interaction-state';
import { installRoutedWebSocketMarker } from '../../../src/session/routed-websocket';

describe('ContextBuilder', () => {
  let mockBrowser: ReturnType<typeof createMockBrowser>;
  let sessionSpec: SessionSpec;
  let config: ReturnType<typeof createTestConfig>;

  const getNewContextOptions = (
    browser: ReturnType<typeof createMockBrowser>
  ): BrowserContextOptions | undefined => {
    const calls = (browser.newContext as jest.MockedFunction<typeof browser.newContext>)
      .mock.calls as Array<[BrowserContextOptions?]>;
    return calls[0]?.[0];
  };

  beforeEach(() => {
    mockBrowser = createMockBrowser();
    config = createTestConfig();

    sessionSpec = {
      execution_id: 'exec-123',
      workflow_id: 'workflow-123',
      base_url: 'https://example.com',
      viewport: { width: 1280, height: 720 },
      reuse_mode: 'fresh',
      required_capabilities: {},
    };
  });

  describe('buildContext', () => {
    it('installs browser WebSocket routing only for a routed context', async () => {
      const normal = await buildContext(mockBrowser, sessionSpec, config);
      expect(normal.context.addInitScript).not.toHaveBeenCalledWith(installRoutedWebSocketMarker, expect.anything());
      sessionSpec.browser_profile = { header_origins:['http://localhost:15000'], extra_headers: { 'X-Vrooli-Test-Mode': '1', 'X-Vrooli-Test-Lease-ID': 'lease-id' } };
      const result = await buildContext(mockBrowser, sessionSpec, config);
      expect(result.context.addInitScript).toHaveBeenCalledWith(installRoutedWebSocketMarker, {lease:'lease-id',origins:['http://localhost:15000']});
    });

    it('should create browser context with viewport', async () => {
      const result = await buildContext(mockBrowser, sessionSpec, config);

      const options = getNewContextOptions(mockBrowser);
      expect(options).toEqual(
        expect.objectContaining({
          viewport: { width: 1280, height: 720 },
          baseURL: 'https://example.com',
        })
      );
      expect(result.context).toBeDefined();
    });

    it('leaves the default user agent to the serving browser engine', async () => {
      const result = await buildContext(mockBrowser, sessionSpec, config);
      const options = getNewContextOptions(mockBrowser);

      expect(options?.userAgent).toBeUndefined();
      expect(options?.extraHTTPHeaders).toBeUndefined();
      expect(result.identityConfiguration.userAgent).toBeUndefined();
    });

    it.each(['rest', 'hover', 'focus-visible', 'pressed', 'disabled'] as const)(
      'should apply declared interaction state %s to the browser context',
      async (interactionState) => {
        const specWithInteractionState: SessionSpec = {
          ...sessionSpec,
          browser_profile: { interaction_state: interactionState },
        };

        const result = await buildContext(mockBrowser, specWithInteractionState, config);

        expect(interactionStateForContext(result.context)).toBe(interactionState);
      }
    );

    it.each(['execution', 'recording'])('uses browser defaults during %s', async mode => {
      await buildContext(mockBrowser, { ...sessionSpec, labels: { mode } }, config);
      const options = getNewContextOptions(mockBrowser);
      expect(options?.userAgent).toBeUndefined();
      expect(options?.extraHTTPHeaders).toBeUndefined();
      expect(options?.timezoneId).toBeUndefined();
      expect(options?.locale).toBeUndefined();
    });

    it('respects explicit emulation without inventing headers', async () => {
      const extra_headers = { 'X-Test-Mode': 'yes' };
      await buildContext(mockBrowser, {
        ...sessionSpec,
        browser_profile: { fingerprint: { user_agent: 'QA browser', locale: 'de-DE' }, extra_headers, header_origins:['https://example.com'] },
      }, config);
      const options = getNewContextOptions(mockBrowser);
      expect(options?.userAgent).toBe('QA browser');
      expect(options?.extraHTTPHeaders).toBeUndefined();
      expect(options?.serviceWorkers).toBe("block");
      expect(options?.locale).toBe('de-DE');
    });

    it('should create context without HAR when disabled', async () => {
      const configNoHAR = createTestConfig({
        telemetry: { har: { enabled: false } },
      });

      const result = await buildContext(mockBrowser, sessionSpec, configNoHAR);

      const options = getNewContextOptions(mockBrowser);
      expect(options?.recordHar).toBeUndefined();
      expect(result.harPath).toBeUndefined();
    });

    it('should create context with HAR when enabled and required', async () => {
      const configWithHAR = createTestConfig({
        telemetry: { har: { enabled: true } },
      });
      const specWithHAR: SessionSpec = {
        ...sessionSpec,
        required_capabilities: { har: true },
      };

      const result = await buildContext(mockBrowser, specWithHAR, configWithHAR);

      const options = getNewContextOptions(mockBrowser);
      const recordHar = options?.recordHar as { path?: string; mode?: string } | undefined;
      expect(recordHar?.path).toContain('har-exec-123');
      expect(recordHar?.mode).toBe('minimal');
      expect(result.harPath).toBeDefined();
      expect(result.harPath).toContain('har-exec-123');
    });

    it('should not enable HAR when required but config disabled', async () => {
      const configNoHAR = createTestConfig({
        telemetry: { har: { enabled: false } },
      });
      const specWithHAR: SessionSpec = {
        ...sessionSpec,
        required_capabilities: { har: true },
      };

      const result = await buildContext(mockBrowser, specWithHAR, configNoHAR);

      expect(result.harPath).toBeUndefined();
    });

    it('should create context with video when enabled and required', async () => {
      const configWithVideo = createTestConfig();
      const specWithVideo: SessionSpec = {
        ...sessionSpec,
        required_capabilities: { video: true },
      };

      const result = await buildContext(mockBrowser, specWithVideo, configWithVideo);

      const options = getNewContextOptions(mockBrowser);
      const recordVideo = options?.recordVideo as { dir?: string; size?: { width: number; height: number } } | undefined;
      expect(recordVideo?.dir).toContain('videos-exec-123');
      expect(recordVideo?.size).toBeDefined();
      expect(result.videoDir).toBeDefined();
      expect(result.videoDir).toContain('videos-exec-123');
    });

    it('should create context with tracing when enabled and required', async () => {
      const configWithTracing = createTestConfig({
        telemetry: { tracing: { enabled: true } },
      });
      const specWithTracing: SessionSpec = {
        ...sessionSpec,
        required_capabilities: { tracing: true },
      };

      const result = await buildContext(mockBrowser, specWithTracing, configWithTracing);

      expect(result.tracePath).toBeDefined();
      expect(result.tracePath).toContain('trace-exec-123');
    });

    it('should handle custom user agent', async () => {
      const specWithUA: SessionSpec = {
        ...sessionSpec,
        user_agent: 'Mozilla/5.0 Custom',
      };

      await buildContext(mockBrowser, specWithUA, config);

      const options = getNewContextOptions(mockBrowser);
      expect(options).toEqual(
        expect.objectContaining({
          userAgent: 'Mozilla/5.0 Custom',
        })
      );
    });

    it('should handle custom locale', async () => {
      const specWithLocale: SessionSpec = {
        ...sessionSpec,
        locale: 'fr-FR',
      };

      await buildContext(mockBrowser, specWithLocale, config);

      const options = getNewContextOptions(mockBrowser);
      expect(options).toEqual(
        expect.objectContaining({
          locale: 'fr-FR',
        })
      );
    });

    it('should handle custom timezone', async () => {
      const specWithTZ: SessionSpec = {
        ...sessionSpec,
        timezone: 'America/New_York',
      };

      await buildContext(mockBrowser, specWithTZ, config);

      const options = getNewContextOptions(mockBrowser);
      expect(options).toEqual(
        expect.objectContaining({
          timezoneId: 'America/New_York',
        })
      );
    });

    it('should handle geolocation', async () => {
      const specWithGeo: SessionSpec = {
        ...sessionSpec,
        geolocation: { latitude: 40.7128, longitude: -74.006 },
      };

      await buildContext(mockBrowser, specWithGeo, config);

      const options = getNewContextOptions(mockBrowser);
      expect(options).toEqual(
        expect.objectContaining({
          geolocation: { latitude: 40.7128, longitude: -74.006 },
        })
      );
    });

    it('should handle permissions', async () => {
      const specWithPerms: SessionSpec = {
        ...sessionSpec,
        permissions: ['geolocation', 'notifications'],
      };

      await buildContext(mockBrowser, specWithPerms, config);

      const options = getNewContextOptions(mockBrowser);
      expect(options).toEqual(
        expect.objectContaining({
          permissions: ['geolocation', 'notifications'],
        })
      );
    });

    it('grants microphone only in the explicit deterministic media driver', async () => {
      const fixtureConfig = createTestConfig({
        browser: { fakeMicrophoneFile: '/fixtures/reference.wav' },
      });
      const result = await buildContext(mockBrowser, sessionSpec, fixtureConfig);

      expect(result.context.grantPermissions).toHaveBeenCalledWith(['microphone']);
    });

    it('should apply ignoreHTTPSErrors from config', async () => {
      const configWithHTTPS = createTestConfig({
        browser: { headless: true, ignoreHTTPSErrors: true },
      });

      await buildContext(mockBrowser, sessionSpec, configWithHTTPS);

      const options = getNewContextOptions(mockBrowser);
      expect(options).toEqual(
        expect.objectContaining({
          ignoreHTTPSErrors: true,
        })
      );
    });

    it('should handle storage state', async () => {
      const specWithStorage: SessionSpec = {
        ...sessionSpec,
        storage_state: {
          cookies: [
            {
              name: 'test',
              value: '123',
              domain: 'example.com',
              path: '/',
              expires: -1,
              httpOnly: false,
              secure: false,
              sameSite: 'Lax',
            },
          ],
          origins: [],
        },
      };

      await buildContext(mockBrowser, specWithStorage, config);

      const [options] = mockBrowser.newContext.mock.calls[0] ?? [];
      expect(options).toEqual(
        expect.objectContaining({
          storageState: specWithStorage.storage_state,
        })
      );
    });
  });

  describe('viewport source attribution', () => {
    it('emulates coarse no-hover input for a mobile capture', async () => {
      const mobileSpec: SessionSpec = {
        ...sessionSpec,
        viewport: { width: 390, height: 844 },
      };

      await buildContext(mockBrowser, mobileSpec, config);

      const [options] = mockBrowser.newContext.mock.calls[0] ?? [];
      expect(options).toEqual(expect.objectContaining({ hasTouch: true, isMobile: true }));
    });

    it('retains mobile input emulation when a phone rotates to landscape', async () => {
      const mobileLandscapeSpec: SessionSpec = {
        ...sessionSpec,
        viewport: { width: 844, height: 390 },
      };

      await buildContext(mockBrowser, mobileLandscapeSpec, config);

      const [options] = mockBrowser.newContext.mock.calls[0] ?? [];
      expect(options).toEqual(expect.objectContaining({ hasTouch: true, isMobile: true }));
    });

    it('retains fine hover input for a desktop capture', async () => {
      await buildContext(mockBrowser, sessionSpec, config);

      const [options] = mockBrowser.newContext.mock.calls[0] ?? [];
      expect(options).toEqual(expect.objectContaining({ hasTouch: false, isMobile: false }));
    });

    it('should return actualViewport with requested source when using spec viewport', async () => {
      const result = await buildContext(mockBrowser, sessionSpec, config);

      expect(result.actualViewport).toEqual({
        width: 1280,
        height: 720,
        source: 'requested',
        reason: 'Using requested 1280x720',
      });
    });

    it('should return actualViewport with fingerprint source when profile has both dimensions', async () => {
      const specWithProfile: SessionSpec = {
        ...sessionSpec,
        browser_profile: {
          fingerprint: {
            viewport_width: 1920,
            viewport_height: 1080,
          },
        },
      };

      const result = await buildContext(mockBrowser, specWithProfile, config);

      expect(result.actualViewport).toEqual({
        width: 1920,
        height: 1080,
        source: 'fingerprint',
        reason: 'Browser profile specifies 1920x1080',
      });
    });

    it('should use requested viewport when fingerprint has only one dimension (width)', async () => {
      const specWithPartialProfile: SessionSpec = {
        ...sessionSpec,
        viewport: { width: 1280, height: 720 },
        browser_profile: {
          fingerprint: {
            viewport_width: 1920,
            // viewport_height intentionally omitted
          },
        },
      };

      const result = await buildContext(mockBrowser, specWithPartialProfile, config);

      // Should use requested viewport, not fingerprint width
      expect(result.actualViewport.source).toBe('requested');
      expect(result.actualViewport.width).toBe(1280);
      expect(result.actualViewport.height).toBe(720);
    });

    it('should use requested viewport when fingerprint has only one dimension (height)', async () => {
      const specWithPartialProfile: SessionSpec = {
        ...sessionSpec,
        viewport: { width: 1280, height: 720 },
        browser_profile: {
          fingerprint: {
            // viewport_width intentionally omitted
            viewport_height: 1080,
          },
        },
      };

      const result = await buildContext(mockBrowser, specWithPartialProfile, config);

      // Should use requested viewport, not fingerprint height
      expect(result.actualViewport.source).toBe('requested');
      expect(result.actualViewport.width).toBe(1280);
      expect(result.actualViewport.height).toBe(720);
    });

    it('should use requested viewport when fingerprint dimensions are zero', async () => {
      const specWithZeroProfile: SessionSpec = {
        ...sessionSpec,
        viewport: { width: 1280, height: 720 },
        browser_profile: {
          fingerprint: {
            viewport_width: 0,
            viewport_height: 0,
          },
        },
      };

      const result = await buildContext(mockBrowser, specWithZeroProfile, config);

      expect(result.actualViewport.source).toBe('requested');
      expect(result.actualViewport.width).toBe(1280);
      expect(result.actualViewport.height).toBe(720);
    });

    it('should use default viewport when both requested and fingerprint are missing', async () => {
      const specWithNoViewport: SessionSpec = {
        ...sessionSpec,
        viewport: { width: 0, height: 0 },
      };

      const result = await buildContext(mockBrowser, specWithNoViewport, config);

      expect(result.actualViewport.source).toBe('default');
      expect(result.actualViewport.width).toBe(1280);
      expect(result.actualViewport.height).toBe(720);
      expect(result.actualViewport.reason).toContain('default');
    });
  });
});

describe('mobile safe-area insets', () => {
  // eslint-disable-next-line @typescript-eslint/no-var-requires
  const { isMobileViewport, applySafeAreaInsets, MOBILE_SAFE_AREA_INSETS } =
    require('../../../src/session/context-builder');

  it('classifies phone-class viewports by their shorter edge', () => {
    expect(isMobileViewport({ width: 390, height: 844 })).toBe(true);
    expect(isMobileViewport({ width: 844, height: 390 })).toBe(true); // landscape phone
    expect(isMobileViewport({ width: 1280, height: 720 })).toBe(false);
    expect(isMobileViewport(undefined)).toBe(false);
  });

  it('overrides safe-area insets via CDP for a mobile viewport', async () => {
    const send = jest.fn().mockResolvedValue(undefined);
    const detach = jest.fn().mockResolvedValue(undefined);
    const mainFrame = {};
    const page = {
      context: () => ({ newCDPSession: jest.fn().mockResolvedValue({ send, detach }) }),
      once: jest.fn(),
      on: jest.fn(),
      mainFrame: () => mainFrame,
    };

    await applySafeAreaInsets(page as never, { width: 390, height: 844 });

    expect(send).toHaveBeenCalledWith('Emulation.setSafeAreaInsetsOverride', {
      insets: MOBILE_SAFE_AREA_INSETS,
    });
    // The override cancels the page's touch emulation unless it is asserted again after it.
    expect(send).toHaveBeenLastCalledWith('Emulation.setTouchEmulationEnabled', {
      enabled: true,
      maxTouchPoints: 1,
    });
    // Detaching drops the override on the next navigation.
    expect(detach).not.toHaveBeenCalled();
    expect(page.once).toHaveBeenCalledWith('close', expect.any(Function));
    page.once.mock.calls[0][1]();
    expect(detach).toHaveBeenCalledTimes(1);
    expect(MOBILE_SAFE_AREA_INSETS.bottom).toBeGreaterThan(0); // home indicator must be non-zero
  });

  it('asserts the phone emulation again as the main frame commits and as the document loads', async () => {
    const send = jest.fn().mockResolvedValue(undefined);
    const mainFrame = {};
    const handlers = new Map<string, (arg?: unknown) => void>();
    const page = {
      context: () => ({ newCDPSession: jest.fn().mockResolvedValue({ send, detach: jest.fn() }) }),
      once: jest.fn(),
      on: jest.fn((event: string, handler: (arg?: unknown) => void) => handlers.set(event, handler)),
      mainFrame: () => mainFrame,
    };
    await applySafeAreaInsets(page as never, { width: 390, height: 844 });
    send.mockClear();

    handlers.get('framenavigated')?.({}); // a subframe does not reset the page
    expect(send).not.toHaveBeenCalled();
    handlers.get('framenavigated')?.(mainFrame);
    handlers.get('domcontentloaded')?.();
    handlers.get('load')?.();
    await new Promise((resolve) => setImmediate(resolve));

    const touch = send.mock.calls.filter(([method]) => method === 'Emulation.setTouchEmulationEnabled');
    expect(touch).toHaveLength(3);
    expect(touch.every(([, params]) => params.enabled === true && params.maxTouchPoints === 1)).toBe(true);
  });

  it('is a no-op for a desktop viewport', async () => {
    const newCDPSession = jest.fn();
    const page = { context: () => ({ newCDPSession }) };

    await applySafeAreaInsets(page as never, { width: 1280, height: 720 });

    expect(newCDPSession).not.toHaveBeenCalled();
  });

  it('never fails the capture when the CDP command is unavailable', async () => {
    const page = {
      context: () => ({ newCDPSession: jest.fn().mockRejectedValue(new Error('unsupported')) }),
    };
    await expect(applySafeAreaInsets(page as never, { width: 390, height: 844 })).resolves.toBeUndefined();
  });
});
