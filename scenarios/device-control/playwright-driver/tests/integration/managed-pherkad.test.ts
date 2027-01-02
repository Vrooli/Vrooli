import { createServer } from 'node:http';
import { execFileSync } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { mkdir, mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { SessionManager } from '../../src/session/manager';
import { runManagedExtensionAction, installManagedExtension, inventoryManagedExtensions, waitForExtensionWorker } from '../../src/session/managed-extensions';
import { createTestConfig } from '../helpers';

const archive = process.env.PHERKAD_RELEASE_ZIP;
(archive ? it : it.skip).each(['workspace', 'agent'])('loads Pherkad in a managed %s context', async (kind) => {
  const release = JSON.parse(await readFile(join(__dirname,'../../../../secrets-manager/extension/release.json'),'utf8'));
  const {extension_id: id,artifact_sha256: digest,build_id,version}=release;
  expect(createHash('sha256').update(await readFile(archive!)).digest('hex')).toBe(digest);
  const root = join(tmpdir(), 'vrooli-bas-managed-extensions', digest);
  await mkdir(root, { recursive: true });
  const manager = new SessionManager(createTestConfig());
  const directory = await mkdtemp(join(root, 'probe-'));
  const title = randomUUID();
  const server = createServer((_, res) => res.end('<title>' + title + '</title>'));
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
  const origin = 'http://127.0.0.1:' + (server.address() as {port:number}).port;
  try {
    execFileSync('unzip', ['-q', archive!, '-d', directory]);
    const manifest = await readFile(join(directory, 'manifest.json'));
    const { permissions, optional_host_permissions } = JSON.parse(manifest.toString());
    const artifact = {
      extension_id: id, artifact_ref: build_id, version,
      artifact_sha256: digest, manifest_sha256: createHash('sha256').update(manifest).digest('hex'),
      permissions, host_permissions: optional_host_permissions, permission_probe: 'chrome.permissions.getAll.v1' as const,
    };
    const { sessionId } = await manager.startSession({
      execution_id: randomUUID(), workflow_id: 'pherkad-integration',
      viewport: { width: 800, height: 600 }, reuse_mode: 'fresh', required_capabilities: {},
      ...(kind === 'workspace' ? {
        labels: { purpose: 'managed-browser-target' }, workspace_extensions: { [id]: digest },
      } : { permission_profile: {
        profile_id: randomUUID(), effect: 'act' as const, approval: 'none' as const,
        control: true, url_allow: [origin + '/*'], extension_install: true, extension_access: true, extension_load: true,
        extension_permissions: { [id]: [...permissions, ...optional_host_permissions] },
      } }),
    });
    const session = manager.getSession(sessionId);
    expect(await installManagedExtension(session, directory, artifact)).toMatchObject({
      id, enabled: true, version: artifact.version,
    });
    await session.page.goto(origin + '/login?private=hidden');
    const invoke = (name: string) => runManagedExtensionAction(session, directory, artifact, name);
    expect(await invoke('discover')).toEqual({ actions: ['prepare_credential_use'], popup: true });
    expect(await invoke('prepare_credential_use')).toEqual({
      origin, operation: 'inject', next: expect.stringContaining('secrets-manager browser open'),
    });
    await expect(invoke('read_password')).rejects.toThrow();
    expect(await invoke('open_popup')).toEqual({ opened: true });
    await expect(invoke('popup_frame')).rejects.toThrow('owner access');
    const owner = (name: string) => runManagedExtensionAction(session, directory, artifact, name, {}, true);
    expect(await owner('popup_frame')).toMatchObject({ image_base64: expect.stringMatching(/^iVBOR/) });
    expect(await owner('popup_close')).toEqual({ closed: true });
    expect(await session.page.title()).toBe(title);
    if (kind === 'agent') {
      const entries = await inventoryManagedExtensions(session, [{ directory_path: directory, artifact }]);
      expect(entries).toMatchObject([{
        id, enabled: true, permissions: expect.arrayContaining(['nativeMessaging', 'scripting']),
        host_permissions: [], permission_evidence: { status: 'effective' },
      }]);
    }
    const cdp = await session.browser.newBrowserCDPSession();
    try {
      const worker = await waitForExtensionWorker(id, () => cdp.send('Target.getTargets'));
      expect(worker).toBeDefined();
      const { sessionId: workerSession } = await cdp.send('Target.attachToTarget', { targetId: worker!.targetId });
      const result = new Promise<boolean>((resolve, reject) => {
        const timeout = setTimeout(() => reject(new Error('Worker query timed out')), 5000);
        cdp.on('Target.receivedMessageFromTarget', event => {
          if (event.sessionId !== workerSession) return;
          const message = JSON.parse(event.message);
          if (message.id !== 1) return;
          clearTimeout(timeout);
          resolve(message.result?.result?.value);
        });
      });
      await cdp.send('Target.sendMessageToTarget', {
        sessionId: workerSession, message: JSON.stringify({
          id: 1, method: 'Runtime.evaluate', params: {
            expression: 'chrome.tabs.query({}).then(tabs => tabs.some(t => t.title === ' + JSON.stringify(title) + '))',
            awaitPromise: true, returnByValue: true,
          },
        }),
      });
      expect(await result).toBe(true);
    } finally {
      await cdp.detach();
    }
  } finally {
    server.close();
    await manager.shutdown();
    await rm(directory, { recursive: true, force: true });
  }
}, 30000);
