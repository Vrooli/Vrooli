import { createHash, generateKeyPairSync, randomUUID } from 'node:crypto';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { SessionManager } from '../../src/session/manager';
import { installManagedExtension, runManagedExtensionAction } from '../../src/session/managed-extensions';
import { createTestConfig } from '../helpers';

it.each(['workspace', 'agent'])('runs declared actions on the original %s tab', async kind => {
  const key = generateKeyPairSync('rsa', { modulusLength: 2048 }).publicKey.export({ format: 'der', type: 'spki' });
  const id = createHash('sha256').update(key).digest('hex').slice(0, 32)
    .replace(/./g, hex => String.fromCharCode(97 + parseInt(hex, 16)));
  const manifest = JSON.stringify({
    manifest_version: 3, name: 'Tab probe', key: key.toString('base64'), version: '1.0',
    permissions: ['tabs'], background: { service_worker: 'probe.js' }, action: { default_popup: 'probe.html' },
  });
  const script = `globalThis.vrooliExtensionAction = async ({action, args, tabId}) =>
    action === 'discover' ? { actions: ['echo'] } : { title: (await chrome.tabs.query({})).find(t => t.id === tabId).title, args };`;
  const digest = createHash('sha256').update(manifest + script).digest('hex');
  const root = join(tmpdir(), 'vrooli-bas-managed-extensions', digest);
  await mkdir(root, { recursive: true });
  const directory = await mkdtemp(join(root, 'probe-'));
  const manager = new SessionManager(createTestConfig());
  try {
    await writeFile(join(directory, 'manifest.json'), manifest);
    await writeFile(join(directory, 'probe.js'), script);
    await writeFile(join(directory, 'probe.html'), '<title>Probe</title><input style="width:200px;height:40px"><script src="input.js"></script>');
    await writeFile(join(directory, 'input.js'), 'document.oninput = event => document.title = event.target.value;');
    const artifact = {
      extension_id: id, artifact_ref: 'probe', version: '1.0', artifact_sha256: digest,
      manifest_sha256: createHash('sha256').update(manifest).digest('hex'),
      permissions: ['tabs'], host_permissions: [],
    };
    const { sessionId } = await manager.startSession({
      execution_id: randomUUID(), workflow_id: 'extension-actions',
      viewport: { width: 800, height: 600 }, reuse_mode: 'fresh', required_capabilities: {},
      ...(kind === 'workspace' ? {
        labels: { purpose: 'managed-browser-target' }, workspace_extensions: { [id]: digest },
      } : { permission_profile: {
        profile_id: randomUUID(), effect: 'act' as const, approval: 'none' as const,
        extension_install: true, extension_access: true, extension_permissions: { [id]: ['tabs'] },
      } }),
    });
    const session = manager.getSession(sessionId);
    const run = (action: string, args = {}): Promise<unknown> => runManagedExtensionAction(session, directory, artifact, action, args);
    await expect(run('discover')).rejects.toThrow(/installed artifact/);
    await installManagedExtension(session, directory, artifact);
    const page = session.page;
    const title = randomUUID();
    await page.setContent('<title>' + title + '</title>');
    expect(await run('discover')).toEqual({ actions: ['echo'], popup: true });
    await expect(run('unknown')).rejects.toThrow('Undeclared');
    const args = { value: '"); throw new Error(); //', tabId: 0 };
    expect(await run('echo', args)).toEqual({ title, args });
    expect(await run('open_popup')).toEqual({ opened: true });
    expect(session.page).toBe(page);
    const cdp = await session.browser.newBrowserCDPSession();
    try {
      const { targetInfos } = await cdp.send('Target.getTargets');
      expect(targetInfos.some(target => target.url === `chrome-extension://${id}/probe.html`)).toBe(true);
    } finally {
      await cdp.detach();
    }
    await expect(run('popup_frame')).rejects.toThrow('owner access');
    const owner = (action: string, args = {}): Promise<unknown> => runManagedExtensionAction(session, directory, artifact, action, args, true);
    const frame = await owner('popup_frame') as { width: number; height: number; image_base64: string };
    expect(frame.width).toBeGreaterThan(100);
    expect(frame.height).toBeGreaterThan(30);
    expect(frame.image_base64).toMatch(/^iVBOR/);
    await owner('popup_click', { x: 20, y: 20 });
    const typed = await owner('popup_text', { text: 'Example' });
    expect(typed).not.toEqual(frame);
    await owner('popup_key', { key: 'Backspace' });
    const check = await session.browser.newBrowserCDPSession();
    try {
      const { targetInfos } = await check.send('Target.getTargets');
      expect(targetInfos.find(t => t.url === `chrome-extension://${id}/probe.html`)?.title).toBe('Exampl');
    } finally {
      await check.detach();
    }
    expect(await owner('popup_close')).toEqual({ closed: true });
    await expect(owner('popup_frame')).rejects.toThrow('no longer open');
    expect(await page.title()).toEqual(title);
  } finally {
    await manager.shutdown();
    await rm(directory, { recursive: true, force: true });
  }
}, 30000);
