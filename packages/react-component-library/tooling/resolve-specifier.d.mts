export interface ResolvedLibrarySpecifier {
  name: string;
  kind: string;
  version: string;
  exactSpecifier: string;
  majorSpecifier: string;
  sourcePath: string;
  libraryId: string;
  draft?: boolean;
}

export interface ResolveLibrarySpecifierOptions {
  libraryRoot: string;
  draftOverrides?: Record<string, string>;
}

export function resolveLibrarySpecifier(
  specifier: string,
  options: ResolveLibrarySpecifierOptions,
): Promise<ResolvedLibrarySpecifier | null>;

export function classifyLibrarySpecifier(specifier: string): "bare" | "major" | "exact" | null;

export function majorSpecifier(name: string, version: string | number): string;

export interface SourceLibraryResolverOptions {
  libraryRoot?: string;
  draftOverrides?: Record<string, string>;
  devOnly?: boolean;
  usageContractsInTests?: boolean;
}

/**
 * The resolver is a small Vite plugin, but consumers may use a different Vite
 * major from this tooling package. Keep its public type structural so the
 * plugin can be used across compatible Vite majors without importing this
 * package's private Vite types into the consumer's config.
 */
export interface SourceLibraryResolverPlugin {
  name: string;
  enforce?: "pre" | "post";
  apply?: "serve" | "build";
  configResolved?: (config: { command: "build" | "serve"; mode: string; root: string }) => void;
  resolveId?: (this: {
    resolve(id: string, importer?: string, options?: { skipSelf?: boolean }): Promise<string | { id: string } | null>;
  }, id: string, importer?: string, options?: unknown) => string | { id: string } | null | Promise<string | { id: string } | null>;
  load?: (id: string) => string | null | Promise<string | null>;
}

export function sourceLibraryResolver(options?: SourceLibraryResolverOptions): SourceLibraryResolverPlugin;
