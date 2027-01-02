import { randomUUID } from 'node:crypto';
import { openFrameObserver, nextFrame } from './frames';
import type {
  StartRecordingRequest,
  StartRecordingResponse,
  StreamSettingsRequest,
  StreamSettingsResponse,
} from '../../src/routes/record-mode/types';
import {
  action,
  driver,
  env,
  ownership,
  registerRecordingCleanup,
  runAction,
  withLeases,
} from './support';

describe('[REQ:BAS-RH-J23] frame stream controls and reconnect', () => {
  it('given an active frame stream, when controls change and the transport reconnects, then receipts match and a valid frame returns', () =>
    withLeases(async (open, resources) => {
      const observer = await openFrameObserver(resources);
      const lease = await open();
      const record = `/session/${lease.sessionId}/record`;
      expect(
        (await runAction(lease, action('navigate', { url: `${env.fixture}/` }))).finalUrl
      ).toBe(`${env.fixture}/`);

      const firstSocket = observer.nextSocket();
      const start: StartRecordingRequest = {
        ...ownership(lease),
        recording_id: `j23-${randomUUID()}`,
        frame_stream_url: observer.url,
        frame_quality: 65,
        frame_fps: 15,
      };
      expect((await driver<StartRecordingResponse>(`${record}/start`, start)).recording_id).toBe(
        start.recording_id
      );
      registerRecordingCleanup(resources, lease);
      const socket = await firstSocket;
      const first = await nextFrame(socket);
      expect(first.envelope.source).toMatchObject({
        session_id: lease.sessionId,
        ...ownership(lease),
      });

      const applied = await driver<StreamSettingsResponse>(`${record}/stream-settings`, {
        ...ownership(lease),
        quality: 42,
        fps: 8,
        perfMode: true,
      } satisfies StreamSettingsRequest);
      expect(applied).toMatchObject({
        quality: 42,
        fps: 8,
        perf_mode: true,
        is_streaming: true,
        updated: true,
      });
      expect(Number.isFinite(applied.current_fps)).toBe(true);

      const unsupported = await driver<StreamSettingsResponse>(`${record}/stream-settings`, {
        ...ownership(lease),
        scale: 'device',
      } satisfies StreamSettingsRequest);
      expect(unsupported.scale).toBe('css');
      expect(unsupported.scale_warning).toContain('cannot be changed mid-session');

      const reconnected = observer.nextSocket();
      socket.close(1012, 'exercise frame transport reconnect');
      const afterReconnect = await nextFrame(await reconnected);
      expect(afterReconnect.envelope.source).toEqual(first.envelope.source);
      expect(afterReconnect.envelope.timing?.frame_bytes).toBe(afterReconnect.jpeg.length);
      expect(typeof afterReconnect.envelope.timing?.frame_id).toBe('string');
      expect(afterReconnect.envelope.timing?.frame_id).not.toBe('');
    }));
});
