#!/usr/bin/env node
import { createServer } from 'node:http';
import { createReadStream, readFileSync } from 'node:fs';
import { mkdir, readFile, readdir, stat, writeFile, rm } from 'node:fs/promises';
import { createHash } from 'node:crypto';
import { execFile as execFileCb } from 'node:child_process';
import { promisify } from 'node:util';
import { homedir } from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { validateReleaseManifest, buildMechanicalLoadDataset } from './manifest.mjs';
import { buildPresentationBooks } from './runtime-dataset.mjs';
import { runCondition } from './run-condition.mjs';
import { runComparisonMatrix, REQUIRED_PRESENTATIONS } from './run-comparison.mjs';
import { getDeviceProfile } from './profiles.mjs';

const execFile = promisify(execFileCb);
const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const RUN_ROOT = path.resolve(process.env.NB8_RUN_ROOT ?? path.join(homedir(), '.vrooli/research/topics/niche-book-production/runs/niche-book-production-20261123'));
const MANIFEST_PATH = path.join(RUN_ROOT, 'NB7/nb8-normalized-release-manifest.json');
const NB7_ROOT = path.join(RUN_ROOT, 'NB7');
const BROWSER_MAP = Object.freeze({
  'plain-library': { page: 'NB8/plain-library/index.html', files: ['index.html', 'books.json', 'books-data.js'] },
  'horizontal-carousel': { page: 'NB8/carousel-helper/index.html', files: ['index.html', 'styles.css', 'app.js', 'app-data.js', 'collection.json', ...Array.from({ length: 12 }, (_, i) => `assets/${i}`)] },
  'horizontal-carousel-r2': { page: 'NB8/carousel-r2/index.html', files: ['index.html', 'styles.css', 'app.js', 'app-data.js', 'collection.json'] },
  'vertical-bookstand': { page: 'NB8/bookstand-helper/index.html', files: ['index.html', 'bookstand.css', 'bookstand.js'] },
  'room-bookshelf': { page: 'NB8/room-hybrid-helper/room.html', files: ['room.html', 'style.css', 'app.js', 'books.js'] },
  hybrid: { page: 'NB8/room-hybrid-helper/hybrid.html', files: ['hybrid.html', 'style.css', 'app.js', 'books.js'] },
  'hybrid-r2': { page: 'NB8/hybrid-r2/hybrid.html', files: ['hybrid.html', 'style.css', 'app.js', 'books.js'] },
  'vertical-bookstand-r2': { page: 'NB8/bookstand-r2/index.html', files: ['index.html', 'bookstand-r2.css', 'bookstand-r2.js'] },
  'room-webgl-r2': { page: 'NB8/room-webgl-r2/index.html', files: ['index.html', 'room-webgl.css', 'room-webgl.js'] },
});
const CHALLENGE_PRESENTATIONS = Object.freeze([
  { id: 'plain-library', baseline: true },
  { id: 'vertical-bookstand-r2', baseline: false },
  { id: 'room-webgl-r2', baseline: false },
  { id: 'horizontal-carousel-r2', baseline: false },
  { id: 'hybrid-r2', baseline: false },
]);

function parseArgs(argv) {
  const args = {};
  for (let i = 0; i < argv.length; i += 1) {
    const key = argv[i];
    if (!key.startsWith('--')) throw new Error(`unexpected argument ${key}`);
    args[key.slice(2)] = argv[++i];
  }
  return args;
}

function procStart(pid) {
  const source = readFileSync(`/proc/${pid}/stat`, 'utf8');
  const tail = source.slice(source.lastIndexOf(')') + 2).trim().split(/\s+/);
  return tail[19]; // /proc stat field 22; tail starts at field 3.
}

async function hashFiles(root, relativeFiles) {
  const hash = createHash('sha256');
  const sorted = [...relativeFiles].sort();
  for (const relative of sorted) {
    const fullPath = path.join(root, relative);
    const bytes = await readFile(fullPath);
    hash.update(relative).update('\0').update(createHash('sha256').update(bytes).digest('hex')).update('\n');
  }
  return hash.digest('hex');
}

async function treeBytes(dir) {
  let bytes = 0;
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const fullPath = path.join(dir, entry.name);
    if (entry.isDirectory()) bytes += await treeBytes(fullPath);
    else if (entry.isFile()) bytes += (await stat(fullPath)).size;
  }
  return bytes;
}

function contentType(filePath) {
  return ({ '.html': 'text/html; charset=utf-8', '.css': 'text/css; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.json': 'application/json; charset=utf-8', '.png': 'image/png', '.md': 'text/markdown; charset=utf-8' })[path.extname(filePath)] ?? 'application/octet-stream';
}

async function startStaticServer() {
  const server = createServer(async (request, response) => {
    const pathname = decodeURIComponent(new URL(request.url, 'http://127.0.0.1').pathname);
    const requested = path.resolve(RUN_ROOT, `.${pathname}`);
    if (requested !== RUN_ROOT && !requested.startsWith(`${RUN_ROOT}${path.sep}`)) { response.writeHead(403).end(); return; }
    let candidate = requested;
    if ((await stat(candidate).catch(() => null))?.isDirectory()) candidate = path.join(candidate, 'index.html');
    const metadata = await stat(candidate).catch(() => null);
    if (!metadata?.isFile()) { response.writeHead(404).end('Not found'); return; }
    response.writeHead(200, { 'content-type': contentType(candidate), 'content-length': metadata.size, 'cache-control': 'no-store' });
    createReadStream(candidate).pipe(response);
  });
  await new Promise((resolve, reject) => { server.once('error', reject); server.listen(0, '127.0.0.1', resolve); });
  const { port } = server.address();
  return { server, origin: `http://127.0.0.1:${port}` };
}

async function callCapacity(command, args) {
  const { stdout } = await execFile('vrooli', ['capacity', command, ...args, '--json'], { maxBuffer: 1024 * 1024 });
  return JSON.parse(stdout);
}

async function verifyAdmission(admissionPath, leasePath) {
  const admission = JSON.parse(await readFile(admissionPath, 'utf8'));
  if (admission.status !== 'granted' || !Array.isArray(admission.resourceClaims) || admission.resourceClaims.length < 2 || !admission.diskJob?.id) {
    throw new Error('admission receipt must contain granted RAM/CPU claims and a disk job receipt');
  }
  if (admission.producer?.pid !== process.pid || admission.producer?.start !== procStart(process.pid)) {
    throw new Error('admission receipt producer PID/start token does not match this process');
  }
  const lease = JSON.parse(await readFile(leasePath, 'utf8'));
  if (lease.process_id !== process.pid || lease.process_start !== procStart(process.pid)) {
    throw new Error('disk lease producer PID/start token does not match this process');
  }
  return { admission, lease };
}

async function awaitAdmission(args) {
  if (args.prepare !== 'true') return;
  const readyPath = path.resolve(args.ready);
  await writeFile(readyPath, `${JSON.stringify({ pid: process.pid, start: procStart(process.pid), readyAt: new Date().toISOString(), status: 'waiting-for-host-admission' }, null, 2)}\n`, { flag: 'wx', mode: 0o600 });
  process.stdout.write(`producer ready pid=${process.pid} start=${procStart(process.pid)}; waiting for broker receipt\n`);
  const deadline = Date.now() + 10 * 60_000;
  while (Date.now() < deadline) {
    if (await stat(path.resolve(args.admission)).then(() => true).catch(() => false) &&
        await stat(path.resolve(args['lease-file'])).then(() => true).catch(() => false)) return;
    await new Promise((resolve) => setTimeout(resolve, 1_000));
  }
  throw new Error('host admission did not arrive before the 10-minute producer wait deadline');
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  if (!args.admission || !args['lease-file'] || !args.output || !args.temp || (args.prepare === 'true' && !args.ready)) {
    throw new Error('usage: node src/run-browser.mjs --admission RECEIPT --lease-file PRIVATE_LEASE --output EVIDENCE_DIR --temp RESERVED_TEMP_DIR [--ready PRIVATE_READY_FILE --prepare true] [--round base|challenge|all] [--sizes 4,100,500] [--devices desktop,phone] [--samples 5] [--duration-ms 60000]');
  }
  const output = path.resolve(args.output);
  const temp = path.resolve(args.temp);
  if (!output.startsWith(`${RUN_ROOT}${path.sep}`)) throw new Error('output path must remain inside the NB8 run');
  if (await readdir(output).then((entries) => entries.length).catch(() => 0)) throw new Error('output path must be empty before the admitted run');
  if (await readdir(temp).then((entries) => entries.length).catch(() => 0)) throw new Error('temporary path must be empty before the admitted run');
  await awaitAdmission(args);
  const { admission } = await verifyAdmission(path.resolve(args.admission), path.resolve(args['lease-file']));
  if (path.resolve(admission.outputPath) !== output || path.resolve(admission.tempPath) !== temp) throw new Error('admission output/temp paths do not match the requested producer paths');
  for (const claim of admission.resourceClaims) await callCapacity('activity', ['--claim-id', claim.id, '--state', 'active']);

  const manifest = JSON.parse(await readFile(MANIFEST_PATH, 'utf8'));
  const manifestValidation = await validateReleaseManifest(manifest, { manifestPath: MANIFEST_PATH, assetsRoot: NB7_ROOT });
  const sizes = (args.sizes ?? '4,100,500').split(',').map(Number);
  const devices = (args.devices ?? 'desktop,phone').split(',');
  const samples = Number(args.samples ?? 5);
  const round = args.round ?? 'all';
  const durationMs = Number(args['duration-ms'] ?? 60_000);
  const warmupMs = Number(args['warmup-ms'] ?? 2_000);
  if (!sizes.every((size) => size === 4 || size === 100 || size === 500) || !devices.every((device) => ['desktop', 'phone'].includes(device))) throw new Error('sizes must be 4,100,500 and devices desktop,phone');

  await mkdir(output, { recursive: true });
  await mkdir(temp, { recursive: true });
  process.env.TMPDIR = temp;
  const browserModule = path.resolve(process.env.NB8_PLAYWRIGHT_ENTRY ?? path.join(REPO_ROOT, 'scenarios/device-control/playwright-driver/node_modules/rebrowser-playwright/index.mjs'));
  const { chromium } = await import(pathToFileURL(browserModule).href);
  const { server, origin } = await startStaticServer();
  let browser;
  let observedOutputBytes = 0;
  let observedTempBytes = 0;
  const samplePath = async (pathValue, current, label) => {
    const size = await treeBytes(pathValue);
    const peak = Math.max(current, size);
    const pathKey = pathValue === output ? 'output' : 'temp';
    const reservedPeak = admission.pathPeaks?.[pathKey];
    if (Number.isFinite(reservedPeak) && peak > reservedPeak) throw new Error(`${label} measured growth exceeded its admitted ${reservedPeak}-byte path peak`);
    if (peak !== current) {
      await callCapacity('disk-sample', ['--lease-file', path.resolve(args['lease-file']), '--path', pathValue, '--bytes', String(peak)]);
      process.stdout.write(`disk sample ${label}: ${peak} bytes\n`);
    }
    return peak;
  };
  const heartbeat = setInterval(async () => {
    try {
      await Promise.all([
        callCapacity('disk-heartbeat', ['--lease-file', path.resolve(args['lease-file'])]),
        ...admission.resourceClaims.map((claim) => callCapacity('heartbeat', ['--claim-id', claim.id, '--ttl', '15m'])),
      ]);
      observedOutputBytes = await samplePath(output, observedOutputBytes, 'output');
      observedTempBytes = await samplePath(temp, observedTempBytes, 'temporary');
    } catch (error) {
      process.stderr.write(`capacity heartbeat failed: ${error.message}\n`);
      process.kill(process.pid, 'SIGTERM');
    }
  }, 4 * 60_000);
  heartbeat.unref();
  try {
    browser = await chromium.launch({ headless: true, executablePath: process.env.NB8_CHROME_PATH ?? '/usr/bin/google-chrome', args: ['--no-sandbox', '--disable-dev-shm-usage'] });
    const outputReceipt = {
      schema: 'vrooli.book-collection-bench-session/v1',
      sourceIndexSha256: manifestValidation.releaseIndex.sha256,
      normalizedManifestSha256: createHash('sha256').update(await readFile(path.join(NB7_ROOT, 'nb8-normalized-release-manifest.json'))).digest('hex'),
      candidateCoverCount: manifestValidation.count,
      uniqueCoverAssetCount: manifestValidation.assets.length,
      realBookCount: manifestValidation.bookCount,
      syntheticSizes: sizes.filter((size) => size > 4),
      challengePresentations: round === 'base' ? [] : CHALLENGE_PRESENTATIONS.map(({ id }) => id),
      syntheticRowsOperatorReviewEligible: false,
      admission: { ramCpuClaims: admission.resourceClaims.map(({ id, resourceKind, preferred, floor }) => ({ id, resourceKind, preferred, floor })), diskJobId: admission.diskJob.id, producerPid: process.pid, producerStart: procStart(process.pid) },
      createdAt: new Date().toISOString(),
      samplePlan: { sizes, devices, samples, durationMs, warmupMs },
      results: [],
    };
    await writeFile(path.join(output, 'session-start.json'), `${JSON.stringify(outputReceipt, null, 2)}\n`, { flag: 'wx' });
    const sizeDatasets = new Map();
    for (const size of sizes) {
      if (size === 4) sizeDatasets.set(4, null);
      else sizeDatasets.set(size, buildMechanicalLoadDataset(manifestValidation, size));
    }
    const layoutFor = Object.fromEntries(Object.keys(BROWSER_MAP).map((id) => [id, id]));
    const presentationRounds = [];
    if (round === 'base' || round === 'all') presentationRounds.push({ id: 'base', presentations: REQUIRED_PRESENTATIONS, sizes });
    if (round === 'challenge' || round === 'all') presentationRounds.push({ id: 'challenge', presentations: CHALLENGE_PRESENTATIONS, sizes });
    if (!presentationRounds.length) throw new Error('round must be base, challenge, or all');

    for (const deviceName of devices) {
      const profile = getDeviceProfile(deviceName);
      for (const { id: roundId, presentations, sizes: roundSizes } of presentationRounds) for (const size of roundSizes) {
        const loadDataset = sizeDatasets.get(size);
        const results = await runComparisonMatrix({ presentations, samples, runOne: async ({ presentation, sampleIndex, position, order }) => {
          const config = BROWSER_MAP[presentation.id];
          if (!config) throw new Error(`no local build for ${presentation.id}`);
          const buildRoot = path.dirname(path.join(RUN_ROOT, config.page));
          const buildFiles = config.files.filter((file) => !/^assets\/\d+$/.test(file));
          if (presentation.id === 'horizontal-carousel' || presentation.id === 'horizontal-carousel-r2') buildFiles.push(...(await readdir(path.join(buildRoot, 'assets'))).map((file) => `assets/${file}`));
          if (presentation.id === 'room-bookshelf' || presentation.id === 'hybrid' || presentation.id === 'hybrid-r2') buildFiles.push(...(await readdir(path.join(buildRoot, 'assets'))).map((file) => `assets/${file}`));
          const buildSha256 = await hashFiles(buildRoot, buildFiles);
          const context = await browser.newContext({
            viewport: profile.viewport,
            deviceScaleFactor: profile.deviceScaleFactor,
            hasTouch: profile.hasTouch,
            isMobile: profile.name.startsWith('phone-'),
            reducedMotion: 'no-preference',
          });
          const page = await context.newPage();
          // The context viewport is the device condition. Avoid reapplying it
          // to the page: even a same-size resize event can perturb runtimes.
          if (loadDataset) {
            const layout = layoutFor[presentation.id];
            const benchBooks = buildPresentationBooks(manifestValidation, loadDataset, layout);
            await page.addInitScript((books) => { window.NB8_BENCH_BOOKS = books; }, benchBooks);
          }
          const collectionUrl = `${origin}/${config.page}`;
          const runId = `${roundId}-${size}-${deviceName}-${presentation.id}-sample-${sampleIndex + 1}`;
          let result;
          try {
            result = await runCondition({
              page,
              collectionUrl,
              manifestValidation,
              loadDataset: loadDataset ?? undefined,
              buildSha256,
              presentation: presentation.id,
              baseline: presentation.baseline,
              environment: { deviceProfile: deviceName, viewportProfile: profile.name, dataset: size === 4 ? 'four-real-title-records' : `mechanical-repeated-covers-${size}`, cache: 'fresh-context-per-condition', sampleIndex: sampleIndex + 1, order, adversarialRound: roundId },
              durationMs,
              warmupMs,
              taskVariants: profile.taskVariants,
              runId,
            });
          } catch (error) {
            const failure = {
              schema: 'vrooli.book-collection-bench-condition-failure/v1',
              runId,
              presentation: presentation.id,
              baseline: presentation.baseline,
              size,
              deviceProfile: deviceName,
              viewportProfile: profile.name,
              dataset: size === 4 ? 'four-real-title-records' : `mechanical-repeated-covers-${size}`,
              buildSha256,
              releaseIndexSha256: manifestValidation.releaseIndex.sha256,
              sampleIndex: sampleIndex + 1,
              order,
              error: String(error?.stack ?? error?.message ?? error),
              failedAt: new Date().toISOString(),
            };
            const failurePath = path.join(output, `${runId}.failure.json`);
            await writeFile(failurePath, `${JSON.stringify(failure, null, 2)}\n`, { flag: 'wx' });
            const record = { failurePath: path.relative(output, failurePath), failure, sampleIndex, position, order };
            outputReceipt.results.push(record);
            outputReceipt.failures ??= [];
            outputReceipt.failures.push(failure);
            await writeFile(path.join(output, 'session-current.json'), `${JSON.stringify(outputReceipt, null, 2)}\n`, { flag: 'w' });
            process.stderr.write(`failed ${runId} · ${failure.error.split('\n')[0]}\n`);
            await context.close();
            observedOutputBytes = await samplePath(output, observedOutputBytes, 'output');
            return record;
          }
          const rawPath = path.join(output, `${runId}.raw.json`);
          await writeFile(rawPath, `${JSON.stringify(result.raw)}\n`, { flag: 'wx' });
          let screenshotPath = null;
          if (size === 4 && sampleIndex === 0) {
            await page.goto(collectionUrl, { waitUntil: 'domcontentloaded' });
            await page.locator('[data-bench-ready="true"]').waitFor({ state: 'attached' });
            if (presentation.id === 'room-webgl-r2') {
              await page.waitForFunction(() => {
                const state = document.querySelector('[data-renderer-active]')?.getAttribute('data-renderer-active');
                return state === 'webgl' || state === 'static-list-fallback';
              }, null, { timeout: 30_000 }).catch(() => {});
            }
            screenshotPath = path.join(output, 'screenshots', `${roundId}--${deviceName}--${size}-${presentation.id}-sample-${sampleIndex + 1}.png`);
            await mkdir(path.dirname(screenshotPath), { recursive: true });
            await writeFile(screenshotPath, await page.screenshot({ fullPage: true }), { flag: 'wx' });
          }
          const record = { receipt: result.receipt, rawPath: path.relative(output, rawPath), screenshotPath: screenshotPath ? path.relative(output, screenshotPath) : null, sampleIndex, position, order };
          outputReceipt.results.push(record);
          process.stdout.write(`completed ${runId} · p95 ${result.receipt.frameIntervalsMs.p95Ms}ms · JS heap ${result.receipt.memory.available ? result.receipt.memory.peakBytes : 'unavailable'}\n`);
          await writeFile(path.join(output, 'session-current.json'), `${JSON.stringify(outputReceipt, null, 2)}\n`, { flag: 'w' });
          await context.close();
          observedOutputBytes = await samplePath(output, observedOutputBytes, 'output');
          return record;
        } });
        outputReceipt.results.push(...results.filter((entry) => !outputReceipt.results.includes(entry)));
        outputReceipt.attemptedConditions = (outputReceipt.attemptedConditions ?? 0) + results.length;
        outputReceipt.completedConditions = outputReceipt.results.filter((entry) => Boolean(entry.receipt)).length;
        outputReceipt.failedConditions = outputReceipt.results.filter((entry) => Boolean(entry.failure)).length;
        outputReceipt.failedTaskConditions = outputReceipt.results.filter((entry) => (entry.receipt?.taskErrors?.length ?? 0) > 0).length;
        await writeFile(path.join(output, 'session-current.json'), `${JSON.stringify(outputReceipt, null, 2)}\n`, { flag: 'w' });
      }
    }
    outputReceipt.completedAt = new Date().toISOString();
    outputReceipt.status = (outputReceipt.failedConditions || outputReceipt.failedTaskConditions) ? 'completed-with-failures' : 'completed';
    await writeFile(path.join(output, 'session-complete.json'), `${JSON.stringify(outputReceipt, null, 2)}\n`, { flag: 'wx' });
  } finally {
    clearInterval(heartbeat);
    if (browser) await browser.close();
    await new Promise((resolve) => server.close(resolve));
    await rm(temp, { recursive: true, force: true });
    if (admission.diskJob?.id) {
      observedOutputBytes = await samplePath(output, observedOutputBytes, 'output');
      await callCapacity('disk-complete', ['--lease-file', path.resolve(args['lease-file']), '--cleanup-verified']);
      for (const claim of JSON.parse(await readFile(path.resolve(args.admission), 'utf8')).resourceClaims) {
        await callCapacity('activity', ['--claim-id', claim.id, '--state', 'idle']);
        await callCapacity('release', ['--claim-id', claim.id]);
      }
    }
  }
}

main().catch((error) => { process.stderr.write(`${error.stack ?? error.message}\n`); process.exitCode = 1; });
