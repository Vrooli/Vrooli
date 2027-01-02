import type { Page, Browser, BrowserContext, Frame, Response, Request } from 'playwright-core';

/**
 * Mock Playwright Page
 */
export function createMockPage(overrides?: Partial<Page>): jest.Mocked<Page> {
  // Create a shared locator that can be reconfigured in tests
  const mockFirstLocator = {
    innerHTML: jest.fn().mockResolvedValue('<span>inner content</span>'),
    textContent: jest.fn().mockResolvedValue('test text'),
    boundingBox: jest.fn().mockResolvedValue({ x: 0, y: 0, width: 100, height: 50 }),
    scrollIntoViewIfNeeded: jest.fn().mockResolvedValue(undefined),
    screenshot: jest.fn().mockResolvedValue(Buffer.from('element-screenshot')),
    // Resolves by default so waiting for an element is a no-op; a test that
    // wants the absent case rejects it explicitly.
    waitFor: jest.fn().mockResolvedValue(undefined),
  };

  const mockLocator = {
    click: jest.fn().mockResolvedValue(undefined),
    hover: jest.fn().mockResolvedValue(undefined),
    focus: jest.fn().mockResolvedValue(undefined),
    fill: jest.fn().mockResolvedValue(undefined),
    press: jest.fn().mockResolvedValue(undefined),
    pressSequentially: jest.fn().mockResolvedValue(undefined),
    and: jest.fn().mockReturnThis(),

    boundingBox: jest.fn().mockResolvedValue({ x: 0, y: 0, width: 100, height: 50 }),
    textContent: jest.fn().mockResolvedValue('test text'),
    getAttribute: jest.fn().mockResolvedValue('test-value'),
    isVisible: jest.fn().mockResolvedValue(true),
    count: jest.fn().mockResolvedValue(1),
    innerHTML: jest.fn().mockResolvedValue('<span>inner content</span>'),
    first: jest.fn().mockReturnValue(mockFirstLocator),
    scrollIntoViewIfNeeded: jest.fn().mockResolvedValue(undefined),
    screenshot: jest.fn().mockResolvedValue(Buffer.from('element-screenshot')),
  };
  const mockCDPSession = {
    send: jest.fn().mockResolvedValue({
      result: {
        type: 'string',
        value: JSON.stringify({
          loaded: true,
          loadTime: Date.now(),
          version: 'test-recording-script',
          ready: true,
          handlersCount: 1,
          inMainContext: true,
        }),
      },
    }),
    detach: jest.fn().mockResolvedValue(undefined),
  };
  const mockPageContext = {
    newCDPSession: jest.fn().mockResolvedValue(mockCDPSession),
  };

  const mockPage = {
    goto: jest.fn().mockResolvedValue(null),
    click: jest.fn().mockResolvedValue(undefined),
    hover: jest.fn().mockResolvedValue(undefined),
    type: jest.fn().mockResolvedValue(undefined),
    fill: jest.fn().mockResolvedValue(undefined),
    textContent: jest.fn().mockResolvedValue('test text'),
    focus: jest.fn().mockResolvedValue(undefined),
    waitForEvent: jest.fn().mockResolvedValue(null),
    waitForSelector: jest.fn().mockResolvedValue(null),
    waitForLoadState: jest.fn().mockResolvedValue(undefined),
    waitForTimeout: jest.fn().mockResolvedValue(undefined),
    screenshot: jest.fn().mockResolvedValue(Buffer.from('fake-screenshot')),
    content: jest.fn().mockResolvedValue('<html><body>Test</body></html>'),
    locator: jest.fn().mockReturnValue(mockLocator),
    getByRole: jest.fn().mockReturnValue(mockLocator),
    getByTestId: jest.fn().mockReturnValue(mockFirstLocator),
    $: jest.fn().mockResolvedValue({ boundingBox: jest.fn().mockResolvedValue({ x: 0, y: 0, width: 100, height: 50 }) }),
    $$: jest.fn().mockResolvedValue([]),
    evaluate: jest.fn().mockResolvedValue({ result: 'test' }),
    setInputFiles: jest.fn().mockResolvedValue(undefined),
    on: jest.fn(),
    once: jest.fn(),
    off: jest.fn(),
    removeListener: jest.fn(),
    close: jest.fn().mockResolvedValue(undefined),
    isClosed: jest.fn().mockReturnValue(false),
    url: jest.fn().mockReturnValue('https://example.com'),
    title: jest.fn().mockResolvedValue('Test Page'),
    viewport: jest.fn().mockReturnValue({ width: 1280, height: 720 }),
    viewportSize: jest.fn().mockReturnValue({ width: 1280, height: 720 }),
    context: jest.fn().mockReturnValue(mockPageContext),
    frames: jest.fn().mockReturnValue([]),
    mainFrame: jest.fn(),
    isVisible: jest.fn().mockResolvedValue(true),
    isHidden: jest.fn().mockResolvedValue(false),
    isEnabled: jest.fn().mockResolvedValue(true),
    isDisabled: jest.fn().mockResolvedValue(false),
    getAttribute: jest.fn().mockResolvedValue(''),
    route: jest.fn().mockResolvedValue(undefined),
    unroute: jest.fn().mockResolvedValue(undefined),
    video: jest.fn().mockReturnValue(null),
    accessibility: {
      snapshot: jest.fn().mockResolvedValue(null),
    },
    ...overrides,
  } as unknown as jest.Mocked<Page>;

  return mockPage;
}

/**
 * Mock Playwright BrowserContext
 */
export function createMockContext(overrides?: Partial<BrowserContext>): jest.Mocked<BrowserContext> {
  const mockContext = {
    newPage: jest.fn().mockResolvedValue(createMockPage()),
    pages: jest.fn().mockReturnValue([]),
    close: jest.fn().mockResolvedValue(undefined),
    clearCookies: jest.fn().mockResolvedValue(undefined),
    clearPermissions: jest.fn().mockResolvedValue(undefined),
    grantPermissions: jest.fn().mockResolvedValue(undefined),
    addCookies: jest.fn().mockResolvedValue(undefined),
    cookies: jest.fn().mockResolvedValue([]),
    storageState: jest.fn().mockResolvedValue({ cookies: [], origins: [] }),
    tracing: {
      start: jest.fn().mockResolvedValue(undefined),
      stop: jest.fn().mockResolvedValue(undefined),
    },
    on: jest.fn(),
    off: jest.fn(),
    once: jest.fn(),
    removeListener: jest.fn(),
    route: jest.fn().mockResolvedValue(undefined),
    unroute: jest.fn().mockResolvedValue(undefined),
    addInitScript: jest.fn().mockResolvedValue(undefined),
    exposeBinding: jest.fn().mockResolvedValue(undefined),
    setDefaultNavigationTimeout: jest.fn(),
    setDefaultTimeout: jest.fn(),
    ...overrides,
  } as unknown as jest.Mocked<BrowserContext>;

  return mockContext;
}

/**
 * Mock Playwright Browser
 */
export function createMockBrowser(overrides?: Partial<Browser>): jest.Mocked<Browser> {
  const mockBrowser = {
    newContext: jest.fn().mockResolvedValue(createMockContext()),
    close: jest.fn().mockResolvedValue(undefined),
    isConnected: jest.fn().mockReturnValue(true),
    contexts: jest.fn().mockReturnValue([]),
    version: jest.fn().mockReturnValue('mock-browser-version'),
    ...overrides,
  } as unknown as jest.Mocked<Browser>;

  return mockBrowser;
}

/**
 * Mock Playwright Frame
 */
export function createMockFrame(overrides?: Partial<Frame>): jest.Mocked<Frame> {
  const mockFrame = {
    name: jest.fn().mockReturnValue('test-frame'),
    url: jest.fn().mockReturnValue('https://example.com/frame'),
    parentFrame: jest.fn().mockReturnValue(null),
    childFrames: jest.fn().mockReturnValue([]),
    locator: jest.fn().mockReturnValue({
      boundingBox: jest.fn().mockResolvedValue({ x: 0, y: 0, width: 100, height: 50 }),
    }),
    ...overrides,
  } as unknown as jest.Mocked<Frame>;

  return mockFrame;
}

/**
 * Mock Playwright Response
 */
export function createMockResponse(overrides?: Partial<Response>): jest.Mocked<Response> {
  const mockResponse = {
    status: jest.fn().mockReturnValue(200),
    statusText: jest.fn().mockReturnValue('OK'),
    url: jest.fn().mockReturnValue('https://example.com'),
    headers: jest.fn().mockReturnValue({}),
    body: jest.fn().mockResolvedValue(Buffer.from('response body')),
    json: jest.fn().mockResolvedValue({}),
    text: jest.fn().mockResolvedValue('response text'),
    ...overrides,
  } as unknown as jest.Mocked<Response>;

  return mockResponse;
}

/**
 * Mock Playwright Request
 */
export function createMockRequest(overrides?: Partial<Request>): jest.Mocked<Request> {
  const mockRequest = {
    url: jest.fn().mockReturnValue('https://example.com'),
    method: jest.fn().mockReturnValue('GET'),
    headers: jest.fn().mockReturnValue({}),
    postData: jest.fn().mockReturnValue(null),
    resourceType: jest.fn().mockReturnValue('document'),
    ...overrides,
  } as unknown as jest.Mocked<Request>;

  return mockRequest;
}

/**
 * Setup common Playwright mocks for tests
 */
export function setupPlaywrightMocks(): void {
  jest.mock('playwright', () => ({
    chromium: {
      launch: jest.fn().mockResolvedValue(createMockBrowser()),
    },
  }));
}

/**
 * Mock RecordingContextInitializer for controller tests
 *
 * The controller uses these methods:
 * - setEventHandler(handler) - registers the event handler
 * - clearEventHandler() - clears the event handler
 * - getBindingName() - returns the binding name
 */
export interface MockRecordingInitializer {
  setEventHandler: jest.Mock;
  clearEventHandler: jest.Mock;
  getBindingName: jest.Mock;
  initialize: jest.Mock;
  getInjectionStats: jest.Mock;
}

export function createMockRecordingInitializer(): MockRecordingInitializer {
  return {
    setEventHandler: jest.fn(),
    clearEventHandler: jest.fn(),
    getBindingName: jest.fn().mockReturnValue('__vrooli_recordAction'),
    initialize: jest.fn().mockResolvedValue(undefined),
    getInjectionStats: jest.fn().mockReturnValue({
      attempted: 0,
      successful: 0,
      failed: 0,
      skipped: 0,
      methods: { head: 0, HEAD: 0, doctype: 0, prepend: 0 },
    }),
  };
}
