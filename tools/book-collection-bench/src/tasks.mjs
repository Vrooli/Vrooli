import { findUniqueTarget } from './manifest.mjs';

async function moveFocusWithKeyboard(page, target, label, maxTabs = 64) {
  for (let i = 0; i < maxTabs; i += 1) {
    if (await target.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press('Tab');
  }
  throw new Error(`${label} is not reachable through ${maxTabs} forward Tab presses`);
}

export async function runFindOpenTasks(page, {
  collectionUrl,
  items,
  tasks,
  mode = 'pointer',
  listFallback = false,
  reducedMotion = false,
  record = () => {},
}) {
  if (!collectionUrl || !Array.isArray(items) || !Array.isArray(tasks)) throw new Error('collectionUrl, items, and tasks are required');
  await page.emulateMedia({ reducedMotion: reducedMotion ? 'reduce' : 'no-preference' });
  const results = [];
  for (const task of tasks) {
    const target = items.find((item) => item.id === task.targetId);
    if (!target) throw new Error(`task target not in input release manifest: ${task.targetId}`);
    const uniqueMatch = findUniqueTarget(items, task.query);
    if (uniqueMatch.id !== target.id) throw new Error(`find/open query for task ${task.id} resolves to ${uniqueMatch.id}, expected ${target.id}`);
    const started = performance.now();
    await page.goto(collectionUrl, { waitUntil: 'domcontentloaded' });
    await page.locator('[data-bench-ready="true"]').waitFor({ state: 'attached' });
    if (listFallback) {
      const listToggle = page.locator('[data-bench-list-toggle]');
      await listToggle.waitFor({ state: 'visible' });
      if (mode === 'keyboard') {
        await moveFocusWithKeyboard(page, listToggle, 'list fallback toggle');
        await page.keyboard.press('Enter');
      } else {
        await listToggle.click();
      }
      await page.locator('[data-bench-list-mode="true"]').waitFor({ state: 'attached' });
    }
    const search = page.locator('[data-bench-search]');
    if (await search.count()) {
      const searchTag = await search.evaluate((element) => element.tagName.toLowerCase());
      const searchType = await search.getAttribute('type');
      const searchRole = await search.getAttribute('role');
      const searchName = await search.getAttribute('aria-label') || await search.evaluate((element) => {
        const ids = element.getAttribute('aria-labelledby')?.split(/\s+/) ?? [];
        const fromIds = ids.map((id) => document.getElementById(id)?.textContent?.trim()).filter(Boolean).join(' ');
        const fromLabels = [...(element.labels ?? [])].map((label) => label.textContent.trim()).filter(Boolean).join(' ');
        return fromIds || fromLabels;
      });
      if (!['input', 'textarea'].includes(searchTag) || !(searchType === 'search' || searchRole === 'searchbox') || !searchName) {
        throw new Error('[data-bench-search] must be a labelled search input or searchbox');
      }
      await search.fill(task.query);
      if (mode === 'keyboard') await search.press('Enter');
    } else {
      throw new Error('collection is missing [data-bench-search] for find/open tasks');
    }
    const searchResults = page.locator('[data-book-result]:visible');
    const visibleResultCount = await searchResults.count();
    if (visibleResultCount !== 1) {
      throw new Error(`find query for task ${task.id} exposes ${visibleResultCount} visible results; expected one exact match`);
    }
    const visibleResultId = await searchResults.getAttribute('data-book-id');
    if (visibleResultId !== target.id) throw new Error(`find query for task ${task.id} exposed ${visibleResultId}, expected ${target.id}`);
    const opener = page.locator('[data-book-result]:visible [data-book-open]');
    if (await opener.count() !== 1) throw new Error(`find query for task ${task.id} must expose exactly one open control`);
    await opener.waitFor({ state: 'visible' });
    const openTag = await opener.evaluate((element) => element.tagName.toLowerCase());
    const openRole = await opener.getAttribute('role');
    const openHref = await opener.getAttribute('href');
    const openTabIndex = Number(await opener.getAttribute('tabindex') ?? (openTag === 'button' || (openTag === 'a' && openHref) ? 0 : -1));
    const nativeSemantic = openTag === 'button' || (openTag === 'a' && Boolean(openHref));
    const focusableNamedRole = ['link', 'button'].includes(openRole) && openTabIndex >= 0;
    if (!nativeSemantic && !focusableNamedRole) {
      throw new Error(`book ${target.id} open control must be a keyboard-focusable link or button`);
    }
    const accessibleName = await opener.getAttribute('aria-label') || (await opener.innerText()).trim();
    if (!accessibleName.toLocaleLowerCase().includes(target.title.toLocaleLowerCase())) {
      throw new Error(`open control for ${target.id} has no accessible name containing the exact book title`);
    }
    if (mode === 'keyboard') {
      await moveFocusWithKeyboard(page, opener, `book ${target.id} open control`);
      await page.keyboard.press('Enter');
    } else if (mode === 'touch') {
      await opener.tap();
    } else {
      await opener.click();
    }
    const detail = page.locator('[data-book-detail-id]:visible');
    if (await detail.count() !== 1) throw new Error(`open task ${task.id} must expose one visible book detail`);
    await detail.waitFor({ state: 'visible' });
    const detailId = await detail.getAttribute('data-book-detail-id');
    const activeAnimations = reducedMotion ? await page.evaluate(() => document.getAnimations()
      .filter((animation) => animation.playState === 'running')
      .map((animation) => ({ durationMs: animation.effect?.getComputedTiming?.().duration ?? null }))) : [];
    const reducedMotionViolations = activeAnimations.filter((animation) => animation.durationMs === Infinity || animation.durationMs > 100);
    const expectedDetailId = target.detailId ?? target.id;
    const pass = detailId === expectedDetailId && accessibleName.length > 0;
    const result = {
      id: task.id,
      targetId: target.id,
      expectedDetailId,
      mode,
      listFallback,
      reducedMotion,
      pass,
      elapsedMs: performance.now() - started,
      detailId,
      accessibleName,
      activeAnimations: activeAnimations.length,
      reducedMotionViolations,
    };
    results.push(result);
    record(result);
    if (!pass) throw new Error(`find/open task ${task.id} did not open the exact target`);
    if (reducedMotionViolations.length) throw new Error(`reduced-motion task ${task.id} left ${reducedMotionViolations.length} active animation(s) longer than 100ms`);
  }
  return results;
}

export const REQUIRED_TASK_VARIANTS = Object.freeze([
  { mode: 'pointer', listFallback: false, reducedMotion: false },
  { mode: 'keyboard', listFallback: false, reducedMotion: false },
  { mode: 'touch', listFallback: false, reducedMotion: false },
  { mode: 'pointer', listFallback: false, reducedMotion: true },
  { mode: 'keyboard', listFallback: true, reducedMotion: false },
]);

export function buildRequiredFindTasks(items) {
  const exactTarget = items.find((item) => {
    try { return findUniqueTarget(items, item.title).id === item.id; }
    catch { return false; }
  });
  if (!exactTarget) throw new Error('release has no title that resolves uniquely as an exact-title find task');
  const tokenTarget = items.find((item) => {
    if (item.id === exactTarget.id) return false;
    const tokens = item.title.match(/[\p{L}\p{N}]+/gu) ?? [];
    return tokens.slice(1).some((token) => {
      try { return findUniqueTarget(items, token).id === item.id; }
      catch { return false; }
    });
  });
  if (!tokenTarget) throw new Error('release has no non-leading title token that uniquely finds a second item');
  const token = (tokenTarget.title.match(/[\p{L}\p{N}]+/gu) ?? []).slice(1).find((candidate) => {
    try { return findUniqueTarget(items, candidate).id === tokenTarget.id; }
    catch { return false; }
  });
  return [
    { id: 'exact-title-find-open', targetId: exactTarget.id, query: exactTarget.title },
    { id: 'non-leading-token-find-open', targetId: tokenTarget.id, query: token },
  ];
}
