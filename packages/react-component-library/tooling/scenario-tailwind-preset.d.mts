export type ScenarioTailwindColor = string | ((options: { opacityValue?: string }) => string) | ScenarioTailwindColorMap | ScenarioTailwindColor[];
export interface ScenarioTailwindColorMap {
  [key: string]: ScenarioTailwindColor;
}
export type ScenarioTailwindTheme = Record<string, unknown> & {
  colors?: ScenarioTailwindColorMap;
  extend?: Record<string, unknown> & { colors?: ScenarioTailwindColorMap };
};

export function scenarioTailwindConfig(profile?: {
  extend?: Record<string, unknown> & { colors?: ScenarioTailwindColorMap };
  includeLibraryDist?: boolean;
  /** Adds alpha-capable functions to string colors without wrapping `<alpha-value>` placeholders. */
  colorOpacity?: boolean;
  sourcePattern?: string;
  htmlFile?: string;
  contentBeforeLibrary?: string[];
  contentAfterLibrary?: string[];
  content?: string[];
  theme?: ScenarioTailwindTheme;
  [key: string]: unknown;
}, extensions?: {
  plugins?: unknown[];
  presets?: unknown[];
}): {
  content: string[];
  theme: ScenarioTailwindTheme & { extend: Record<string, unknown> & { colors: ScenarioTailwindColorMap } };
  plugins: unknown[];
  [key: string]: unknown;
};
