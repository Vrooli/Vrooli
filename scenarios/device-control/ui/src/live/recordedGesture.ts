import { parseActivity } from "@vrooli/surface-presentation";
import type { RecordedAction } from "../api/surfaces";

// A recording can contain selectors, URLs and keys. Project only verified
// geometry and never estimate a position from text or the current viewport.
export function recordedGesture(step: RecordedAction) {
  if (step.redacted || !step.width || !step.height || step.x === undefined || step.y === undefined)
    return null;
  const event = parseActivity({
    kind: step.action,
    at: { x: step.x, y: step.y },
    size: { width: step.width, height: step.height },
    ...(step.action === "swipe" || step.action === "drag" ? { to: { x: step.x2, y: step.y2 } } : {}),
  });
  return event?.size && event.at ? { event, size: event.size } : null;
}

// Keep the controls in place through redacted and non-positional steps.
export function diagramFrames(steps: RecordedAction[]) {
  const gestures = steps.map(recordedGesture);
  let box = gestures.find(item => item)?.size;
  return gestures.map(item => {
    if (item) box = item.size;
    return box ? { size: box, event: item?.event } : undefined;
  });
}
