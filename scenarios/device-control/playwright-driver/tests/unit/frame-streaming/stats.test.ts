import { instrumentFrames } from '../../../src/frame-streaming/stats';
import { metrics } from '../../../src/utils/metrics';

describe('capture telemetry', () => {
  beforeEach(() => metrics.getRegistry().resetMetrics());

  it('counts both capture modes with one series per strategy and reason', async () => {
    for (let i = 0; i < 1000; i++) {
      const stream = instrumentFrames({ name: i % 2 ? 'cdp-screencast' : 'polling' });
      stream.onFrameSent({ captureMs: 10, wsSendMs: 2, frameBytes: 1234, compareMs: i % 2 ? undefined : 1 });
      stream.onFrameSkipped('ws_backpressure');
    }
    const report = await metrics.getMetrics();
    expect(report).not.toContain('session_id');
    expect(report).toContain('frame_processing_ms_sum{strategy="cdp-screencast"} 6000');
    expect(report).toContain('frame_processing_ms_sum{strategy="polling"} 6500');
    expect(report).toContain('frame_skip_total{strategy="polling",reason="ws_backpressure"} 500');
    expect(report.match(/^playwright_driver_frame_capture_latency_ms_count/gm)).toHaveLength(2);
  });

  it('sends the same observations to the attached viewer exactly once', () => {
    const local = { onFrameSent: jest.fn(), onFrameSkipped: jest.fn() };
    const stream = instrumentFrames({ name: 'polling' }, local);
    const frame = { captureMs: 1, wsSendMs: 1, frameBytes: 55 };
    stream.onFrameSent(frame);
    stream.onFrameSkipped('timeout');
    expect(local.onFrameSent.mock.calls).toEqual([[frame]]);
    expect(local.onFrameSkipped.mock.calls).toEqual([['timeout']]);
  });
});
