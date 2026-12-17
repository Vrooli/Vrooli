import type { ProfilerOnRenderCallback } from "react";

// The profile build exposes React render durations in Chrome's User Timing track.
export const onProfilerRender: ProfilerOnRenderCallback = (
  id,
  phase,
  actualDuration,
  _baseDuration,
  startTime,
) => {
  try {
    performance.measure(`⚛ ${id} (${phase})`, { start: startTime, duration: actualDuration });
  } catch {
    // Older engines may not accept the options form.
  }
};
