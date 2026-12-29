// @vitest-environment node
import { execFile } from 'node:child_process';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { browserFile, pressEverything, type Findings } from '../scripts/plain-http.mjs';
import { startInventedServer } from './test-utils/inventedServer';

const PAGES = [
  '/', '/#investigations-workspace', '/workloads', '/history', '/incidents', '/scripts', '/reports', '/forensics', '/logs', '/fleet',
  '/metrics/cpu', '/metrics/memory', '/metrics/gpu', '/metrics/disk', '/metrics/network', '/metrics/processes',
];
/** The Plan page over its own invented computers. */
const PLAN = ['/?scene=sm', '/?scene=sm-one', '/?scene=sm-find'];
const UUID = /^[\da-f]{8}-[\da-f]{4}-4[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/;

/**
 * A phone at home opens the app over plain http, where browsers leave out keys,
 * hashes, the clipboard, service workers and notifications. A test on localhost
 * has them all, so only a real browser at another address can tell.
 */
describe.skipIf(!browserFile())('opened from another device at home', () => {
  let directory: string;
  /** What was seen. It stays when a check fails: the next run may be green, and then nobody could tell why. */
  let evidence: string;
  const failures = ['The walk itself broke off.'];
  let server: Awaited<ReturnType<typeof startInventedServer>> | undefined;
  let wide: Findings;
  let phone: Findings;
  let plan: Findings[] = [];

  beforeAll(async () => {
    directory = await mkdtemp(path.join(tmpdir(), 'system-monitor-plain-http-'));
    evidence = path.join(tmpdir(), 'system-monitor-plain-http-failed', `${new Date().toISOString().replaceAll(':', '-')}-${String(process.pid)}`);
    await mkdir(evidence, { recursive: true });
    // Only the development build has the Plan page's scenes.
    const vite = path.resolve('node_modules/vite/bin/vite.js');
    await promisify(execFile)(process.execPath, [vite, 'build', '--mode', 'development', '--outDir', directory, '--emptyOutDir', '--logLevel', 'error'], { env: { ...process.env, NODE_ENV: 'development' } });
    const { port } = server = await startInventedServer(directory);
    const walk = (size: 'wide' | 'phone', pages: string[]) => pressEverything({ port, size, pages, pictures: evidence });
    [wide, phone, ...plan] = await Promise.all([walk('wide', PAGES), walk('phone', PAGES), walk('wide', PLAN), walk('phone', PLAN)]);
    failures.length = 0;
  }, 600_000);

  afterEach(({ task }) => {
    if (task.result?.state === 'fail') failures.push(`${task.name}\n${(task.result.errors ?? []).map(({ message, diff }) => `${message}\n${diff ?? ''}`).join('\n')}`);
  });

  afterAll(async () => {
    // Without a build there is no server, and the build's own error should be the one that shows.
    await server?.stop();
    await rm(directory, { recursive: true, force: true });
    if (failures.length === 0) { await rm(evidence, { recursive: true, force: true }); return; }
    await writeFile(path.join(evidence, 'failures.txt'), failures.join('\n\n'));
    await writeFile(path.join(evidence, 'findings.json'), JSON.stringify({ walks: [wide, phone, ...plan], unanswered: [...server?.unknown ?? []] }, null, 1));
    console.error(`The failing checks, with pictures: ${evidence}`);
  });

  it('is tried where the browser really leaves those functions out', () => {
    for (const { missing } of [wide, phone, ...plan]) expect(missing).toEqual({ secure: false, randomUUID: 'undefined', subtle: 'undefined', clipboard: 'undefined', serviceWorker: false });
  });

  it('opens every page and answers every kind of button without an error', () => {
    const walks = [wide, phone, ...plan];
    expect({ problems: walks.flatMap(({ problems }) => problems), unanswered: [...server?.unknown ?? []] }).toEqual({ problems: [], unanswered: [] });
    for (const { pressed } of walks) expect(pressed.length).toBeGreaterThan(100);
    const missed = [wide, phone].map(({ pressed }) => ['System settings > Alerts', 'Connect a computer > No', ' > Spawn Agent', ' > Auto-fix'].filter(kind => !pressed.includes(kind)));
    expect(missed).toEqual([[], []]);
    for (const { pressed } of plan) expect(pressed.some(kind => kind.includes('Approve up to'))).toBe(true);
  });

  it('starts an investigation, each time with a key of its own', () => {
    const keys = (server?.asked ?? []).filter(({ path: address }) => address.endsWith('/TriggerInvestigation')).map(({ idempotencyKey }) => idempotencyKey);
    expect(keys.length).toBeGreaterThanOrEqual(2);
    for (const key of keys) expect(key).toMatch(UUID);
    expect(new Set(keys).size).toBe(keys.length);
  });

  it('copies what each copy button names', () => {
    for (const { copied } of [wide, phone]) {
      expect(copied['Copy message']).toContain('41 GB');
      expect(JSON.parse(copied['Copy metadata'] ?? '')).toHaveProperty('MESSAGE');
      expect(copied['Copy prompt']).toContain('slowdown');
      expect(copied['Copy skill']).toContain('name: vega-machine-check');
    }
  });
});
