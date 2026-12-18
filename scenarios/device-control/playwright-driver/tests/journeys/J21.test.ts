import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { browserEnvironment } from '../../src/session/browser-environment';
import { randomUUID } from 'node:crypto';
import { chromium } from 'playwright-core';
import type {
  AppTargetSpec,
  StartSessionRequest,
  StartSessionResponse,
  ValidationContextSpec,
} from '../../src/types';
import {
  action,
  closeLease,
  driver,
  env,
  fixtureAfter,
  fixtureState,
  registerLeaseCleanup,
  releaseLease,
  runAction,
  type Lease,
  withJourneyResources,
} from './support';

describe('[REQ:BAS-RH-J21] released managed target admission', () => {
  it('reattaches the exact released target and refuses missing or mismatched validation context', () =>
    withJourneyResources(async (resources) => {
      const profileDir = await mkdtemp(path.join(tmpdir(), 'device-control-j21-'));
      resources.add('remove fixture profile', () =>
        rm(profileDir, { recursive: true, force: true })
      );
      const browser = await chromium.launchPersistentContext(profileDir, {
        chromiumSandbox: true,
        executablePath: process.env.BROWSER_EXECUTABLE_PATH,
        env: browserEnvironment(),
        args: ['--remote-debugging-address=127.0.0.1', '--remote-debugging-port=0'],
      });
      resources.add('close fixture Chromium', () => browser.close());
      const page = browser.pages()[0] ?? (await browser.newPage());
      await page.goto(`${env.fixture}/`);
      const port = Number(
        (await readFile(path.join(profileDir, 'DevToolsActivePort'), 'utf8')).split('\n')[0]
      );
      if (!Number.isInteger(port) || port < 1 || port > 65535)
        throw new Error('Invalid fixture CDP port');
      const session = await browser.newCDPSession(page);
      const { targetInfo } = await session.send('Target.getTargetInfo');
      await session.detach();
      const target: AppTargetSpec = {
        target_id: `j21-target-${randomUUID()}`,
        cdp_endpoint: `http://127.0.0.1:${port}`,
        renderer_id: targetInfo.targetId,
        renderer_url: page.url(),
        renderer_title: await page.title(),
        scenario_name: 'device-control',
        artifact_digest: 'sha256:bas-j21-linux-fixture',
        context_id: `j21-context-${randomUUID()}`,
        cdp_transport: 'loopback-authenticated',
      };
      const validation: ValidationContextSpec = {
        context_id: target.context_id,
        scenario_name: target.scenario_name,
        artifact_digest: target.artifact_digest,
        target_id: target.target_id,
        workflow_id: 'bas-rh-j21/linux-managed-session',
        profile_id: 'normal',
        isolation_lease_id: `j21-isolation-${randomUUID()}`,
      };
      const start = (
        executionId: string,
        appTarget = target,
        context: ValidationContextSpec | null = validation
      ): StartSessionRequest => ({
        execution_id: executionId,
        workflow_id: randomUUID(),
        session_options: {
          viewport: { width: 640, height: 480 },
          reuse_mode: 'reuse',
          frame_scale: 'css',
          labels: { journey: 'J21-released-managed-target' },
          app_target: appTarget,
          validation_context: context ?? undefined,
        },
      });
      const asLease = (response: StartSessionResponse, executionId: string): Lease => ({
        sessionId: response.session_id,
        leaseId: response.lease_id,
        executionId,
        sequence: response.last_instruction_sequence,
      });
      const expectRejectedStart = async (
        request: StartSessionRequest,
        message: string
      ): Promise<void> => {
        const body = JSON.stringify(await driver('/session/start', request, 400));
        expect(body).toContain(message);
        expect(body).not.toContain('session_id');
      };

      const before = await fixtureState();
      const firstExecution = randomUUID();
      const initial = await driver<StartSessionResponse>('/session/start', start(firstExecution));
      const first = asLease(initial, firstExecution);
      registerLeaseCleanup(resources, first);
      await runAction(first, action('click', { selector: '#counter' }));
      const clicked = await fixtureAfter('effect', before.effects.length);
      expect(clicked.effects).toHaveLength(before.effects.length + 1);
      await releaseLease(first);

      const secondExecution = randomUUID();
      const resumed = await driver<StartSessionResponse>('/session/start', start(secondExecution));
      const second = asLease(resumed, secondExecution);
      registerLeaseCleanup(resources, second);
      expect(resumed.reused).toBeUndefined();
      expect(resumed.session_id).not.toBe(initial.session_id);
      expect(resumed.lease_id).not.toBe(initial.lease_id);
      await runAction(second, action('click', { selector: '#counter' }));

      await expectRejectedStart(
        start(secondExecution, target, null),
        'Electron validation context is required'
      );
      await expectRejectedStart(
        start(secondExecution, target, { ...validation, isolation_lease_id: '' }),
        'Electron validation context requires an isolation lease'
      );
      await expectRejectedStart(
        start(secondExecution, target, { ...validation, context_id: 'wrong-context' }),
        'does not match target context'
      );
      await expectRejectedStart(
        start(secondExecution, target, { ...validation, target_id: 'wrong-target' }),
        'does not match session identity'
      );

      await closeLease(first);
      await closeLease(second);
    }));
});
