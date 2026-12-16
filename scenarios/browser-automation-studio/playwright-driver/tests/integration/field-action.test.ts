import { runFieldAction } from '../../src/routes/field-action';
import { observeAccessibilityTree } from '../../src/tracing/accessibility-observation';
import type { SessionState } from '../../src/types/session';
import { itWithBrowser } from './support/browser-fixture';

itWithBrowser('binds dictation to the original empty field across AX refresh', { headless: true }, async browser => {
  const page = await browser.newPage();
  const render = async (html: string) => { await page.goto("data:text/html," + encodeURIComponent(html), { timeout: 2000 }); };
  page.setDefaultTimeout(1500);
  const session = { page, leaseId: 'lease', pageBindings: { getId: () => 'page' } } as unknown as SessionState;
  const run = async (text?: string, control?: string) => {
    const tree = await observeAccessibilityTree(page);
    const [ref, target] = [...tree.agentReferenceTargets!].find(([, t]) => t.name === 'Message')!;
    session.accessibilityReferenceTargets = new Map([[ref, {
      ...target, url: page.url(), pageId: 'page', expiresAt: Date.now() + 5000,
    }]]);
    return runFieldAction(session, ref, text, () => true, control);
  };
  const editor = '<div contenteditable="true" role="textbox" aria-label="Message" oninput="document.title=event.inputType"><p><br></p></div>';
  await render(editor);
  expect(await run()).toBe(true);
  expect(await run('Hello <b>🌍</b>')).toBe(true);
  expect(await page.locator('[role=textbox]').textContent()).toBe('Hello <b>🌍</b>');
  expect(await page.locator('b').count()).toBe(0);
  expect(await page.title()).toBe('insertText');
  await page.keyboard.press('Control+z');
  expect(await page.locator('[role=textbox]').textContent()).toBe('');
  await render(editor.replace('<br>', '<img alt="attachment">'));
  expect(await run()).toBe(false);
  await render(editor);
  expect(await run()).toBe(true);
  await page.locator('[role=textbox]').evaluate(node => node.textContent = 'manual');
  expect(await run('replacement')).toBe(false);
  expect(await page.locator('[role=textbox]').textContent()).toBe('manual');
  const form = '<form onsubmit="document.title=\'sent\';return false"><label>Message<input></label></form>';
  await render(form);
  expect(await run()).toBe(true);
  expect(await run('other turn', 'new-control')).toBe(false);
  expect(await page.locator('input').inputValue()).toBe('');
  expect(await run()).toBe(true);
  expect(await run('Hello 🌍')).toBe(true);
  expect(await page.locator('input').inputValue()).toBe('Hello 🌍');
  expect(await page.title()).toBe('');
  expect(await run('again')).toBe(false);
  await render(form);
  expect(await run()).toBe(true);
  await render(form);
  await page.locator('input').focus();
  expect(await run('replacement')).toBe(false);
  expect(await page.locator('input').inputValue()).toBe('');
  expect(await run()).toBe(true);
  await page.locator('input').fill('manual');
  expect(await run('overwrite')).toBe(false);
  expect(await page.locator('input').inputValue()).toBe('manual');
  await render(form + form);
  expect(await run()).toBe(false);
  await render('<input aria-label="Message" autocomplete="one-time-code">');
  expect(await run()).toBe(false);
});
