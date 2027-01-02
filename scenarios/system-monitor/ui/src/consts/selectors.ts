import { createSelectorRegistry } from '@vrooli/ui-selectors';
import { librarySelectors } from './selectors.library';

/**
 * Stable browser-observation contract shared by BAS and application tests.
 * Page anchors are unique mounted content, never generic headings that can
 * accidentally match the shell or a previously mounted route.
 */
const appSelectors = {
  capacity: 'system-monitor-capacity',
  cpu: 'system-monitor-cpu',
  'cpu-detail-action': 'metric-cpu-detail',
  'cpu-mode-breakdown': 'cpu-mode-breakdown',
  'cpu-stall-panel': 'cpu-stall-panel',
  'cpu-attribution-panel': 'cpu-attribution-panel',
  dashboard: 'system-monitor-dashboard',
  disk: 'system-monitor-disk',
  forensics: 'system-monitor-forensics',
  gpu: 'system-monitor-gpu',
  'gpu-detail-action': 'metric-gpu-detail',
  logs: 'system-monitor-logs',
  memory: 'system-monitor-memory',
  network: 'system-monitor-network',
} as const;

export { librarySelectors };
const registry = createSelectorRegistry(appSelectors, {}, librarySelectors);
export const selectors = registry.selectors;
export const selectorsManifest = registry.manifest;
