import { metrics } from '../utils/metrics';
import type { FrameStatsReporter, FrameStreamingStrategy } from './strategies/interface';

// Bind once per capture. Only the installed strategy and finite skip reasons
// belong in process metrics. The viewer owns any per-session detail.
export function instrumentFrames(
  { name }: Pick<FrameStreamingStrategy, 'name'>,
  viewer?: FrameStatsReporter,
): FrameStatsReporter {
  const capture = metrics.frameCaptureLatency.labels(name);
  const processing = metrics.frameProcessingLatency.labels(name);
  return {
    onFrameSent(stats) {
      capture.observe(stats.captureMs);
      processing.observe(stats.captureMs + (stats.compareMs ?? 0) + stats.wsSendMs);
      viewer?.onFrameSent(stats);
    },
    onFrameSkipped(reason) {
      metrics.frameSkipCount.inc({ strategy: name, reason });
      viewer?.onFrameSkipped(reason);
    },
  };
}
