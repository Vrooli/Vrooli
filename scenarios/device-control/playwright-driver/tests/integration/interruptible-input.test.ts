import { InteractionHandler } from '../../src/handlers/interaction';
import { isSensitiveInputTarget } from '../../src/session/guarded-input';
import { installWorkspaceScope, setWorkspaceScope, workspaceOperationAllowed, workspaceSignal } from '../../src/session/workspace-scope';
import type { SessionState } from '../../src/types/session';
import { logger, metrics } from '../../src/utils';
import { createTestConfig, createTypedInstruction } from '../helpers';
import { itWithBrowser } from './support/browser-fixture';

itWithBrowser('an interrupt fences old keys before the provider confirms handoff', { headless: true }, async browser => {
  const context = await browser.newContext();
  const page = await context.newPage();
  const origin = 'https://local.invalid';
  await page.route(origin + '/', route => route.fulfill({ contentType: 'text/html', body: '<input id="field">' }));
  await page.goto(origin);
  await installWorkspaceScope(context);
  const session = {
    context, page, spec: { labels: { purpose: 'managed-browser-target' } }, frameStack: [],
  } as unknown as SessionState;
  const grant = { control_id: 'first', origins: [origin], view: true, expires_at: new Date(Date.now() + 30000).toISOString() };
  expect(await setWorkspaceScope(session, 11, grant)).toBe(true);
  const signal = workspaceSignal(session);
  if (!signal) throw new Error('did not attach');
  const allowed = (): boolean => workspaceOperationAllowed(session, 'first', page, 'act');
  expect(allowed()).toBe(true);
  const handler = new InteractionHandler();
  const execute = (delayMs: number): ReturnType<InteractionHandler['execute']> => handler.execute(
    createTypedInstruction('input', { selector: '#field', value: 'Release', delayMs }, { nodeId: 'edit' }),
    {
      sessionId: 'fixture', page, browserContext: context, metrics, logger, config: createTestConfig(),
      workspace: { signal, allowed },
    },
  );
  // A change to a private field or a different document node interrupts the
  // edit even if the *same* locator still matches a focused text box.
  for (const change of ['this.type="password"', 'this.outerHTML="<input id=field autofocus>"', 'this.blur()']) {
    await page.setContent('<input id="field" oninput=\'' + change + '\'>');
    expect((await execute(20)).success).toBe(false);
    expect(['R', '']).toContain(await page.locator('#field').inputValue());
  }
  await page.setContent('<div data-private><input id="field"></div>');
  expect(await isSensitiveInputTarget(page.locator('#field'))).toBe(true);

  await page.setContent('<input id="field">');
  session.instructionInFlight = true;
  let settle!: () => void;
  session.instructionSettlement = new Promise(resolve => { settle = resolve; });
  const editing = execute(2000);
  await page.waitForFunction(() => document.querySelector('input')?.value === 'R', undefined, { timeout: 3000 });
  expect(await setWorkspaceScope(session, 10, null)).toBe(false);
  expect(await setWorkspaceScope(session, 12, { ...grant, control_id: 'other' })).toBe(false);
  expect(allowed()).toBe(true);
  let returned = false;
  const release = setWorkspaceScope(session, 12, null).then(ok => { returned = true; return ok; });
  expect(signal.aborted).toBe(true);
  expect(allowed()).toBe(false);
  expect((await editing).success).toBe(false);
  expect(await page.locator('#field').inputValue()).toBe('R');
  expect(returned).toBe(false);
  session.instructionInFlight = false;
  settle();
  expect(await release).toBe(true);
  expect(await setWorkspaceScope(session, 11, grant)).toBe(false);
  expect(await setWorkspaceScope(session, 13, { ...grant, control_id: 'next' })).toBe(true);
  expect(allowed()).toBe(false);
  expect(workspaceOperationAllowed(session, 'next', page, 'act')).toBe(true);
  await context.close();
});
