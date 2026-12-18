import { extractInteractiveElements } from '../screenshot/annotate';
import type { ElementLabel } from '../vision-client/types';
import type { NavigationConfig, VisionAgentDeps } from './types';

type Options = {
  screenshotQuality: number;
  fullPageScreenshot: boolean;
  maxElementLabels: number;
};

interface Selection {
  selection: string;
  reason: string;
  error?: string;
}

function select(mode: NavigationConfig['observationMode'], labels: boolean, pixels: boolean): Selection {
  switch (mode) {
    case 'accessibility-only':
      return labels
        ? { selection: 'accessibility', reason: 'policy_requires_accessibility' }
        : { selection: 'none', reason: 'required_accessibility_unavailable', error: 'accessibility-only policy requires interactive accessibility elements' };
    case 'image-only':
      return pixels
        ? { selection: 'image', reason: 'policy_requires_image' }
        : { selection: 'none', reason: 'required_image_unavailable', error: 'image-only policy requires a non-empty screenshot' };
    case 'accessibility-first':
      if (labels) return { selection: 'accessibility', reason: 'accessibility_available_image_suppressed' };
      return pixels
        ? { selection: 'image_fallback', reason: 'no_interactive_accessibility_elements' }
        : { selection: 'none', reason: 'accessibility_and_image_unavailable', error: 'accessibility-first observation requires accessible elements or a non-empty screenshot fallback' };
    default:
      if (labels && pixels) return { selection: 'accessibility+image', reason: 'policy_selected_all_available' };
      if (labels) return { selection: 'accessibility', reason: 'image_unavailable_accessibility_fallback' };
      if (pixels) return { selection: 'image', reason: 'accessibility_unavailable_image_fallback' };
      return { selection: 'none', reason: 'no_observation_modality_available', error: 'hybrid observation requires a non-empty accessibility snapshot or screenshot' };
  }
}

// Capture only what the policy permits. A partial capture is actionable if
// the policy accepts the surviving modality. Report the selection unchanged.
export async function observe(
  { page, observationMode = 'hybrid' }: NavigationConfig,
  { captureScreenshot }: VisionAgentDeps,
  options: Options,
  signal: AbortSignal
): Promise<Selection & { elementLabels: ElementLabel[]; screenshot: Buffer }> {
  let elementLabels: ElementLabel[] = [];
  let screenshot: Buffer = Buffer.alloc(0);
  if (observationMode !== 'image-only') {
    elementLabels = await extractInteractiveElements(page, { maxElements: options.maxElementLabels })
      .catch(() => []);
  }
  const wantsImage = observationMode === 'hybrid' || observationMode === 'image-only' ||
    (observationMode === 'accessibility-first' && elementLabels.length === 0);
  if (wantsImage && !signal.aborted) {
    screenshot = await captureScreenshot(page, {
      quality: options.screenshotQuality,
      fullPage: options.fullPageScreenshot,
    }).catch(() => Buffer.alloc(0));
  }
  return { elementLabels, screenshot, ...select(observationMode, elementLabels.length > 0, screenshot.length > 0) };
}
