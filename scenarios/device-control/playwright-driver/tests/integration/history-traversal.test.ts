import { itWithBrowser } from './support/browser-fixture';
import { createMockHttpRequest, createMockHttpResponse, createTestConfig } from '../helpers';
import { handleRecordNavigationStack, handleRecordTraverse } from '../../src/routes/record-mode/recording-navigation';
import { DriverPageBindings } from '../../src/session/page-bindings';
import type { SessionManager } from '../../src/session/manager';

itWithBrowser('traverses Chromium history by visit, preserving forward entries', { headless: true }, async browser => {
  const page = await browser.newPage();
  await page.route('https://history.test/**', route => route.fulfill({ contentType: 'text/html', body: '<title>History</title>' }));
  await page.goto('https://history.test/a');
  await page.goto('https://history.test/b');
  await page.evaluate(() => history.pushState({}, '', '/a'));
  const pageBindings = new DriverPageBindings();
  pageBindings.register(page, 'tab');
  const session = { page, pageBindings, phase: 'ready', spec: { labels: { purpose: 'managed-browser-target' } } };
  const manager = { getSessionForLease: () => session, updateActivity: jest.fn() } as unknown as SessionManager;
  const config = createTestConfig();
  const owner = { execution_id: 'owner', lease_id: 'lease', expected_page_id: 'tab' };
  const stack = async () => {
    const response = createMockHttpResponse();
    await handleRecordNavigationStack(createMockHttpRequest({ url: '/?' + new URLSearchParams(owner) }), response, 'session', manager, config);
    expect(response.statusCode).toBe(200);
    return response.getJSON() as { current: { entry_id: string }; back_stack: { entry_id: string }[]; forward_stack: { entry_id: string }[] };
  };
  const traverse = async (entry_id: string) => {
    const response = createMockHttpResponse();
    const body = { ...owner, entry_id, timeout_ms: 3000 };
    await handleRecordTraverse(createMockHttpRequest({ method: 'POST', body }), response, 'session', manager, config);
    expect(response.statusCode).toBe(200);
  };
  const original = await stack();
  await traverse(original.back_stack[1].entry_id);
  const first = await stack();
  expect(first.current).toMatchObject({ entry_id: original.back_stack[1].entry_id });
  expect(first.forward_stack[1].entry_id).toBe(original.current.entry_id);
  await traverse(first.forward_stack[0].entry_id);
  await traverse(original.current.entry_id);
  expect((await stack()).current.entry_id).toBe(original.current.entry_id);
});
