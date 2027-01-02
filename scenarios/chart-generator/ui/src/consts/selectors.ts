import { createSelectorRegistry } from '@vrooli/ui-selectors';

// Workflow keys bind to the test IDs rendered by the chart controls.
const literalSelectors = {
  // Main tabs
  TAB_CHARTS: 'tab-charts',
  TAB_STYLES: 'tab-styles',
  TAB_DATA: 'tab-data',

  // Chart type selector
  CHART_TYPE_BAR: 'chart-type-bar',
  CHART_TYPE_LINE: 'chart-type-line',
  CHART_TYPE_PIE: 'chart-type-pie',
  CHART_TYPE_SCATTER: 'chart-type-scatter',
  CHART_TYPE_AREA: 'chart-type-area',

  // Style selector
  STYLE_PROFESSIONAL: 'style-professional',
  STYLE_DARK: 'style-dark',
  STYLE_CORPORATE: 'style-corporate',
  STYLE_VIBRANT: 'style-vibrant',
  STYLE_MINIMAL: 'style-minimal',

  // Data panel
  DATA_INPUT_TEXTAREA: 'data-input',
  DATA_VALIDATE_BUTTON: 'data-validate',
  DATA_ERROR_MESSAGE: 'data-error',
  SAMPLE_DATA_BUTTON: 'sample-data',

  // Chart preview
  CHART_PREVIEW_CONTAINER: 'chart-preview',
  RENDERED_CHART: 'rendered-chart',
  CHART_SVG: 'chart-svg',

  // Export controls
  EXPORT_PNG_BUTTON: 'export-png',
  EXPORT_SVG_BUTTON: 'export-svg',
} as const;

const registry = createSelectorRegistry(literalSelectors, {});
export const selectors = registry.selectors;
export const selectorsManifest = registry.manifest;
