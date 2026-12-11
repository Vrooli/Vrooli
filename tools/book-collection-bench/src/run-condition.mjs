import { capturePage } from './capture.mjs';
import { readPageEnvironment } from './environment.mjs';
import { isValidatedLoadDataset, isValidatedReleaseManifest } from './manifest.mjs';
import { createRunReceipt } from './metrics.mjs';
import { buildRequiredFindTasks, REQUIRED_TASK_VARIANTS, runFindOpenTasks } from './tasks.mjs';
import { getDeviceProfile } from './profiles.mjs';

/** Execute one controlled browser/device condition against one validated build. */
export async function runCondition({
  page,
  collectionUrl,
  manifestValidation,
  loadDataset,
  items = loadDataset?.items ?? manifestValidation?.books,
  tasks,
  buildSha256,
  presentation,
  baseline = false,
  environment,
  durationMs = 60_000,
  warmupMs = 2_000,
  taskVariants = REQUIRED_TASK_VARIANTS,
  runId = `${presentation}-${Date.now()}`,
}) {
  if (!isValidatedReleaseManifest(manifestValidation)) throw new Error('runtime conditions require a verified NB7 release index and real cover set');
  if (loadDataset) {
    if (!isValidatedLoadDataset(loadDataset) || loadDataset.releaseIndexSha256 !== manifestValidation.releaseIndex.sha256) throw new Error('mechanical load data must derive from the exact validated NB7 release index');
    if (items !== loadDataset.items) throw new Error('mechanical load task items must be the branded dataset items');
  } else {
    const manifestItems = manifestValidation.books;
    if (!Array.isArray(items) || items.length !== manifestValidation.bookCount || items.length !== manifestItems.length) throw new Error('task item count differs from distinct source books in the validated release index');
    const normalizedItems = new Map(manifestItems.map((item) => [item.id, item]));
    if (items.some((item) => {
      const releaseItem = normalizedItems.get(item.id);
      return releaseItem?.title !== item.title ||
        JSON.stringify(releaseItem?.candidateFamilies?.map((candidate) => candidate.releaseId)) !==
        JSON.stringify(item.candidateFamilies?.map((candidate) => candidate.releaseId));
    })) throw new Error('task items differ from the validated release-index identities');
  }
  const requiredTasks = tasks ?? buildRequiredFindTasks(items);
  if (requiredTasks.length < 2 || new Set(requiredTasks.map((task) => task.targetId)).size < 2) throw new Error('at least two distinct release books must be exercised');
  await page.goto(collectionUrl, { waitUntil: 'domcontentloaded' });
  const collectionRoot = page.locator('[data-bench-ready="true"]');
  await collectionRoot.waitFor({ state: 'attached' });
  const renderedBookCount = Number(await collectionRoot.getAttribute('data-book-count'));
  const expectedRenderedCount = loadDataset?.itemCount ?? manifestValidation.bookCount;
  if (renderedBookCount !== expectedRenderedCount) {
    throw new Error(`collection reports ${renderedBookCount} books; current validated dataset expects ${expectedRenderedCount}`);
  }
  let webglInitialization = null;
  if (presentation === 'room-webgl-r2') {
    webglInitialization = await page.waitForFunction(() => {
      const state = document.querySelector('[data-renderer-active]')?.getAttribute('data-renderer-active');
      return state === 'webgl' || state === 'static-list-fallback';
    }, null, { timeout: 30_000 }).then(() => 'settled').catch(() => 'still-pending-after-30s');
  }
  const profile = environment?.deviceProfile ? getDeviceProfile(environment.deviceProfile) : null;
  const measuredEnvironment = await readPageEnvironment(page, { ...environment, viewportProfile: profile?.name ?? environment?.viewportProfile });
  if (webglInitialization) measuredEnvironment.webglInitialization = webglInitialization;
  if (presentation === 'room-webgl-r2') {
    measuredEnvironment.webglStatus = await collectionRoot.getAttribute('data-renderer-active');
    measuredEnvironment.webglContext = await page.evaluate(() => {
      const canvas = document.querySelector('[data-room-canvas]');
      const gl = canvas?.getContext('webgl');
      if (!gl) return null;
      const extension = gl.getExtension('WEBGL_debug_renderer_info');
      return {
        version: gl.getParameter(gl.VERSION),
        shadingLanguageVersion: gl.getParameter(gl.SHADING_LANGUAGE_VERSION),
        vendor: extension ? gl.getParameter(extension.UNMASKED_VENDOR_WEBGL) : gl.getParameter(gl.VENDOR),
        renderer: extension ? gl.getParameter(extension.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER),
      };
    });
  }
  if (profile && (
    measuredEnvironment.viewport.width !== profile.viewport.width ||
    measuredEnvironment.viewport.height !== profile.viewport.height ||
    measuredEnvironment.deviceScaleFactor !== profile.deviceScaleFactor ||
    Boolean(measuredEnvironment.touchPoints) !== profile.hasTouch
  )) {
    const viewportDiagnostics = await page.evaluate(() => ({
      screen: { width: screen.width, height: screen.height },
      visualViewport: window.visualViewport ? { width: visualViewport.width, height: visualViewport.height, scale: visualViewport.scale } : null,
      outerViewport: { width: outerWidth, height: outerHeight },
    }));
    throw new Error(`browser context does not match declared ${profile.name} viewport/device profile; expected=${JSON.stringify({ viewport: profile.viewport, deviceScaleFactor: profile.deviceScaleFactor, hasTouch: profile.hasTouch })}; observed=${JSON.stringify({ viewport: measuredEnvironment.viewport, deviceScaleFactor: measuredEnvironment.deviceScaleFactor, touchPoints: measuredEnvironment.touchPoints, ...viewportDiagnostics })}`);
  }
  const raw = await capturePage(page, { durationMs, warmupMs });
  const taskResults = [];
  const taskErrors = [];
  const selectedVariants = taskVariants ?? profile?.taskVariants ?? REQUIRED_TASK_VARIANTS;
  for (const variant of selectedVariants) {
    try {
      const result = await runFindOpenTasks(page, { collectionUrl, items, tasks: requiredTasks, ...variant });
      taskResults.push(...result);
    } catch (error) {
      taskErrors.push({
        mode: variant.mode,
        listFallback: Boolean(variant.listFallback),
        reducedMotion: Boolean(variant.reducedMotion),
        error: String(error?.message ?? error),
      });
    }
  }
  const receipt = createRunReceipt({ runId, buildSha256, manifestValidation, loadDataset, presentation, baseline, environment: measuredEnvironment, raw, taskResults });
  receipt.taskErrors = taskErrors;
  receipt.taskStatus = taskErrors.length ? 'failed' : 'passed';
  return { receipt, raw };
}
