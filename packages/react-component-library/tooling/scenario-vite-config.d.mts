type ViteProfileEnvironment = { mode: string };
type ViteProfile = Record<string, unknown>;

export function scenarioViteConfig<TPlugin>(
  plugins: readonly TPlugin[],
  profile?: ViteProfile | ((environment: ViteProfileEnvironment) => ViteProfile),
): (environment: ViteProfileEnvironment) => Record<string, unknown>;
