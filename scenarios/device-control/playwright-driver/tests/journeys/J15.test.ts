import { create } from '@bufbuild/protobuf';
import { ActionDefinitionSchema, ActionType, NetworkMockOperation } from '../../src/proto';
import {
  action,
  closeLease,
  driver,
  env,
  ownership,
  readSession,
  releaseLease,
  runAction,
  withLeases,
  type Lease,
} from './support';

describe('[REQ:BAS-RH-J15] session capacity and reuse', () => {
  it('preserves browser storage without leaking routes to another session or reuse lease', () =>
    withLeases(async (open) => {
      const first = await open();
      const second = await open();
      expect(second.sessionId).not.toBe(first.sessionId);
      const target = action('navigate', { url: env.fixture + '/forms' });
      const expectForm = async (lease: Lease): Promise<void> => {
        await runAction(lease, target);
        await runAction(
          lease,
          action('wait', { selector: 'form input[name=name]', timeoutMs: 2500 })
        );
      };
      const mock = create(ActionDefinitionSchema, {
        type: ActionType.NETWORK_MOCK,
        params: {
          case: 'networkMock',
          value: {
            operation: NetworkMockOperation.MOCK,
            urlPattern: '**/forms',
            method: 'GET',
            headers: { 'Content-Type': 'text/html' },
            body: '<h1 id="lease">Leased page</h1><script>localStorage.setItem("continuity","yes")</script>',
          },
        },
      });
      const expectMock = async (lease: Lease): Promise<void> => {
        await runAction(lease, mock);
        await runAction(lease, target);
        await runAction(lease, action('wait', { selector: '#lease', timeoutMs: 2500 }));
      };
      await expectMock(first);
      await expectForm(second);
      await driver('/session/' + first.sessionId + '/reset', ownership(first));
      await expectForm(first);
      await closeLease(first);

      const labels = { journey: 'J15-reusable' };
      const reusable = await open({ labels });
      await expectMock(reusable);
      await releaseLease(reusable);
      const reused = await open({ reuseMode: 'reuse', labels });
      expect(reused.sessionId).toBe(reusable.sessionId);
      expect(reused.leaseId).not.toBe(reusable.leaseId);
      await expectForm(reused);
      const saved = await readSession<{
        storage_state: { origins: Array<{ origin: string; localStorage: unknown[] }> };
      }>(reused, 'storage-state');
      const storage = saved.storage_state.origins.find((entry) => entry.origin === env.fixture);
      expect(storage?.localStorage).toContainEqual({ name: 'continuity', value: 'yes' });
    }));
});
