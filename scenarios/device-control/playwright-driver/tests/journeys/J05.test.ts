import { randomUUID } from 'node:crypto';
import { openFrameObserver, nextFrame } from './frames';
import type {
  StartRecordingRequest,
  StartRecordingResponse,
} from '../../src/routes/record-mode/types';
import {
  action,
  driver,
  env,
  fixtureInput,
  ownership,
  registerRecordingCleanup,
  runAction,
  withLeases,
} from './support';

describe('[REQ:BAS-RH-J05] bounded frame viewer recovery', () => {
  it('reconnects a slow viewer and only delivers frames for the selected page', () =>
    withLeases(async (open, resources) => {
      const observer = await openFrameObserver(resources);
      const lease = await open();
      expect(
        (await runAction(lease, action('navigate', { url: `${env.fixture}/` }))).finalUrl
      ).toBe(`${env.fixture}/`);
      const firstConnection = observer.nextSocket();
      const record = `/session/${lease.sessionId}/record`;
      const start: StartRecordingRequest = {
        ...ownership(lease),
        recording_id: `j05-${randomUUID()}`,
        frame_stream_url: observer.url,
        frame_quality: 65,
        frame_fps: 15,
      };
      expect((await driver<StartRecordingResponse>(`${record}/start`, start)).recording_id).toBe(
        start.recording_id
      );
      registerRecordingCleanup(resources, lease);
      const slowViewer = await firstConnection;
      const initial = await nextFrame(slowViewer);
      expect(initial.envelope.source).toMatchObject({
        stream_kind: 'recording',
        session_id: lease.sessionId,
        ...ownership(lease),
      });

      // Stop reading while the selected tab changes, then disconnect. The new
      // connection must start with a valid frame owned by the replacement page.
      slowViewer.pause();
      const page = await driver<{ driver_page_id: string }>(`${record}/new-page`, {
        ...ownership(lease),
        url: `${env.fixture}/gestures`,
      });
      expect(page.driver_page_id).not.toBe(initial.envelope.source.page_id);
      const typed = `viewer-paused-${randomUUID()}`;
      await runAction(lease, action('input', { selector: '#shortcut', value: typed }));
      expect((await fixtureInput((input) => input.value === typed)).value).toBe(typed);

      const recoveredConnection = observer.nextSocket();
      // Deliver the close handshake after the pause window so the driver can
      // observe the disconnect and run its reconnect path.
      slowViewer.resume();
      slowViewer.close(1012, 'viewer detached');
      const recovered = await nextFrame(await recoveredConnection);
      expect(recovered.envelope.source).toMatchObject({
        stream_kind: 'recording',
        session_id: lease.sessionId,
        ...ownership(lease),
        page_id: page.driver_page_id,
      });
    }));
});
