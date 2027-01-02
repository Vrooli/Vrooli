import { workbenchColor } from "../color-data";
/**
 * The workbench is a Nocturne surface, so a fixture that renders on a white
 * island is a lie about the component's surroundings. These are the same
 * BaseStyles token names the harness already understands; the specimen inherits
 * the surface the operator is actually looking at.
 */
export type FixtureSurface = "dark" | "light";

export interface FixtureTheme {
  id: string;
  tokens: Record<string, string>;
  resolved: FixtureSurface;
}

const DARK_TOKENS: Record<string, string> = {
  "--color-background": workbenchColor("hex_0b0a0f"),
  "--color-shell": workbenchColor("hex_0b0a0f"),
  "--color-surface": workbenchColor("hex_141219"),
  "--color-surface-muted": workbenchColor("hex_1a1721"),
  "--color-surface-raised": workbenchColor("hex_211c27"),
  "--color-surface-sunken": workbenchColor("hex_0d0c12"),
  "--color-field": workbenchColor("hex_1a1721"),
  "--color-foreground": workbenchColor("hex_f7f1e8"),
  "--color-muted-foreground": workbenchColor("hex_a79b92"),
  "--color-border": workbenchColor("hex_2b2531"),
  "--color-border-strong": workbenchColor("hex_3a3340"),
  "--color-primary": workbenchColor("hex_ffb35c"),
  "--color-primary-foreground": workbenchColor("hex_1a1108"),
  "--color-primary-hover": workbenchColor("hex_ffc785"),
  "--color-focus": workbenchColor("hex_ffb35c"),
  "--color-danger": workbenchColor("hex_ff8e8e"),
  "--color-success": workbenchColor("hex_82e0b0"),
  "--color-warning": workbenchColor("hex_ffcc80"),
  "--color-info": workbenchColor("hex_8fd8ff"),
  "--color-accent": workbenchColor("hex_8fd8ff"),
};

const LIGHT_TOKENS: Record<string, string> = {
  "--color-background": workbenchColor("hex_f8fafc"),
  "--color-shell": workbenchColor("hex_f8fafc"),
  "--color-surface": workbenchColor("hex_ffffff"),
  "--color-surface-muted": workbenchColor("hex_f1f5f9"),
  "--color-surface-raised": workbenchColor("hex_ffffff"),
  "--color-surface-sunken": workbenchColor("hex_eef2f7"),
  "--color-field": workbenchColor("hex_ffffff"),
  "--color-foreground": workbenchColor("hex_0f172a"),
  "--color-muted-foreground": workbenchColor("hex_64748b"),
  "--color-border": workbenchColor("hex_cbd5e1"),
  "--color-border-strong": workbenchColor("hex_94a3b8"),
  "--color-primary": workbenchColor("hex_0891b2"),
  "--color-primary-foreground": workbenchColor("hex_ffffff"),
  "--color-primary-hover": workbenchColor("hex_0e7490"),
  "--color-focus": workbenchColor("hex_0891b2"),
  "--color-danger": workbenchColor("hex_dc2626"),
  "--color-success": workbenchColor("hex_16803c"),
  "--color-warning": workbenchColor("hex_a15c00"),
  "--color-info": workbenchColor("hex_0369a1"),
  "--color-accent": workbenchColor("hex_0891b2"),
};

export function fixtureTheme(surface: FixtureSurface): FixtureTheme {
  return surface === "light"
    ? { id: "workbench-light", tokens: LIGHT_TOKENS, resolved: "light" }
    : { id: "workbench-dark", tokens: DARK_TOKENS, resolved: "dark" };
}

/**
 * The neutral half of a page palette for a surface, read from the same token
 * tables the harness receives, so the In Context page and the specimen painted
 * inside it always agree about what "light" and "dark" mean.
 */
export function surfacePalette(surface: FixtureSurface): {
  bg: string;
  surface: string;
  surfaceAlt: string;
  ink: string;
  muted: string;
  line: string;
} {
  const tokens = fixtureTheme(surface).tokens;
  return {
    bg: tokens["--color-background"] ?? "",
    surface: tokens["--color-surface"] ?? "",
    surfaceAlt: tokens["--color-surface-muted"] ?? "",
    ink: tokens["--color-foreground"] ?? "",
    muted: tokens["--color-muted-foreground"] ?? "",
    line: tokens["--color-border"] ?? "",
  };
}
