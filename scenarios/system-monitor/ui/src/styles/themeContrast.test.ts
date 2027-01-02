import { readFileSync, readdirSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const source = (path: string) => readFileSync(resolve(process.cwd(), 'src', path), 'utf8');
const tokensCss = source('styles/tokens.css');
const baseCss = source('styles/base.css');
const rclDist = resolve(process.cwd(), '../../../packages/react-component-library/dist');
const rclResolution = JSON.parse(readFileSync(resolve(rclDist, 'exports/resolution.json'), 'utf8')) as Record<string, { source?: string }>;
const baseStylesSource = rclResolution['./BaseStyles/1']?.source;
if (!baseStylesSource) throw new Error('RCL BaseStyles/1 has no active source resolution.');
const rclBaseStyles = readFileSync(resolve(rclDist, baseStylesSource), 'utf8');
const html = readFileSync(resolve(process.cwd(), 'index.html'), 'utf8');
const definedColorTokens = new Set(
  [...`${tokensCss}\n${rclBaseStyles}`.matchAll(/(--color-[\w-]+)\s*:/g)].flatMap(([, token]) => token ? [token] : []),
);

function themeTokens(theme: 'dark' | 'light'): Record<string, string> {
  const start = theme === 'dark' ? tokensCss.indexOf(':root,') : tokensCss.indexOf('[data-theme="light"]');
  const end = tokensCss.indexOf('/* ═', start);
  return Object.fromEntries(
    [...tokensCss.slice(start, end).matchAll(/--([\w-]+):\s*([^;]+);/g)]
      .flatMap(([, name, value]) => name && value ? [[name, value.trim()]] : []),
  );
}

type Color = readonly [red: number, green: number, blue: number, alpha: number];

function color(tokens: Record<string, string>, name: string, seen = new Set<string>()): Color {
  if (seen.has(name)) throw new Error(`Cyclic color token --${name}`);
  seen.add(name);
  const value = tokens[name];
  if (!value) throw new Error(`Missing color token --${name}`);
  const alias = /^var\(--([\w-]+)\)$/.exec(value);
  if (alias?.[1]) return color(tokens, alias[1], seen);
  const hex = /^#([\da-f]{6})$/i.exec(value);
  if (hex?.[1]) {
    const digits = hex[1];
    const [red, green, blue] = [0, 2, 4].map(index => Number.parseInt(digits.slice(index, index + 2), 16));
    return [red ?? 0, green ?? 0, blue ?? 0, 1];
  }
  const rgba = /^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)(?:\s*,\s*([\d.]+))?\s*\)$/.exec(value);
  if (rgba) return [Number(rgba[1]), Number(rgba[2]), Number(rgba[3]), Number(rgba[4] ?? 1)];
  throw new Error(`Unsupported color token --${name}: ${value}`);
}

function composite(foreground: Color, background: Color): Color {
  const alpha = foreground[3] + background[3] * (1 - foreground[3]);
  const channel = (index: 0 | 1 | 2) => (
    foreground[index] * foreground[3] + background[index] * background[3] * (1 - foreground[3])
  ) / alpha;
  return [channel(0), channel(1), channel(2), alpha];
}

function luminance([red, green, blue]: Color): number {
  const linear = [red, green, blue].map(channel => {
    const normalized = channel / 255;
    return normalized <= 0.04045 ? normalized / 12.92 : ((normalized + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * (linear[0] ?? 0) + 0.7152 * (linear[1] ?? 0) + 0.0722 * (linear[2] ?? 0);
}

function contrast(foreground: Color, background: Color): number {
  const [lighter, darker] = [luminance(foreground), luminance(background)].sort((a, b) => b - a);
  return ((lighter ?? 0) + 0.05) / ((darker ?? 0) + 0.05);
}

function sourceFiles(directory = ''): string[] {
  const base = directory ? resolve(process.cwd(), 'src', directory) : resolve(process.cwd(), 'src');
  return readdirSync(base, { withFileTypes: true }).flatMap(entry => {
    const path = directory ? `${directory}/${entry.name}` : entry.name;
    return entry.isDirectory() ? sourceFiles(path) : entry.isFile() ? [path] : [];
  });
}

describe('System Monitor theme contract', () => {
  it('paints the selected appearance before app code and loads typography locally', () => {
    expect(html).toContain("root.dataset.theme = theme");
    expect(html).toContain("root.dataset.resolvedTheme = theme");
    expect(html).toContain("root.style.colorScheme = theme");
    expect(html).not.toContain("matchMedia('(prefers-color-scheme: light)')");
    const dark = themeTokens('dark');
    const light = themeTokens('light');
    expect(html).toContain(`        background: ${dark['color-background'] ?? 'missing'};`);
    expect(html).toContain(`        color: ${dark['color-foreground'] ?? 'missing'};`);
    expect(html).toContain(`[data-theme="light"] body { background: ${light['color-background'] ?? 'missing'}; color: ${light['color-foreground'] ?? 'missing'}; }`);
    expect(html).not.toMatch(/fonts\.(?:googleapis|gstatic)\.com/);
    expect(tokensCss).toContain("font-family: Archivo;");
    expect(tokensCss).toContain("url('../assets/fonts/Archivo-latin.woff2')");
    expect(tokensCss).toContain('--font-mono: ui-monospace');
  });
  for (const theme of ['dark', 'light'] as const) {
    const tokens = themeTokens(theme);
    const surfaces = ['color-background', 'color-surface-muted', 'color-surface', 'color-surface-raised', 'color-surface-hover'];

    it(`${theme} text and status colors meet WCAG contrast on their actual surfaces`, () => {
      for (const foreground of ['color-foreground', 'color-text-heading', 'color-text-secondary', 'color-text-muted']) {
        for (const background of surfaces) {
          expect(contrast(color(tokens, foreground), color(tokens, background)), `${foreground} on ${background}`).toBeGreaterThanOrEqual(4.5);
        }
      }

      for (const [status, tintToken, textToken] of [
        ['success', 'color-success-muted', 'color-success-foreground'],
        ['warning', 'color-warning-subtle', 'color-warning-foreground'],
        ['danger', 'color-danger-subtle', 'color-danger-foreground'],
        ['info', 'color-info-muted', 'color-info-foreground'],
      ] as const) {
        const tint = composite(color(tokens, tintToken), color(tokens, 'color-surface'));
        expect(contrast(color(tokens, textToken), tint), `${status} text on its tinted surface`).toBeGreaterThanOrEqual(4.5);
      }

      for (const accent of ['primary', 'primary-hover', 'success', 'warning', 'danger', 'info']) {
        expect(contrast(color(tokens, `color-${accent}`), color(tokens, 'color-surface')), `${accent} signal on surface`).toBeGreaterThanOrEqual(3);
      }
      for (const surface of ['color-primary', 'color-primary-hover']) {
        expect(contrast(color(tokens, 'color-primary-text'), color(tokens, surface)), `primary text on ${surface}`).toBeGreaterThanOrEqual(4.5);
      }
    });
  }

  it('keeps palette values semantic and lets the RCL shape token own corner treatment', () => {
    const sourceFilesToCheck = sourceFiles().filter(path => /\.(?:css|tsx)$/.test(path)
      && path !== 'styles/tokens.css'
      && !/\.test\.tsx?$/.test(path));
    for (const path of sourceFilesToCheck) {
      const styles = source(path);
      expect(styles, `${path} uses semantic color tokens`).not.toMatch(/#[\da-f]{3,8}\b|\b(?:rgb|rgba|hsl|hsla)\(/i);
      for (const [, token] of styles.matchAll(/var\(\s*(--color-[\w-]+)/g)) {
        expect(definedColorTokens.has(token ?? ''), `${path} references defined token ${token}`).toBe(true);
      }
    }
    expect(tokensCss).toMatch(/html:root\s*\{\s*--corner-shape:\s*round\s*;\s*\}/);
    expect(tokensCss).not.toContain('--vega-corner-shape');
    expect(baseCss).not.toContain('--vega-corner-shape');
    expect(baseCss).not.toMatch(/^\s*corner-shape:/m);
    expect(source('main.tsx')).toContain('@vrooli/react-component-library/BaseStyles/1');
    expect(rclBaseStyles).toMatch(/:where\(\*\)\s*\{\s*corner-shape:\s*var\(--corner-shape,\s*round\)/);
  });

  it('leaves focus styling with RCL controls and native browser defaults', () => {
    expect(baseCss).not.toMatch(/(?:button|a|\[role=['"]button['"]\]):focus-visible\s*\{[^}]*\b(?:outline|box-shadow)\s*:/);
    expect(rclBaseStyles).toMatch(/:focus-visible\s*\{[^}]*outline:/);
  });

  it('uses the shared reduced-motion contract without an app-wide override', () => {
    expect(baseCss).not.toMatch(/prefers-reduced-motion/);
    expect(rclBaseStyles).toMatch(/@media\s*\(prefers-reduced-motion:\s*reduce\)[^}]*\.01ms\s*!important/s);
  });

  it('keeps popover elevation below modal elevation in both appearances', () => {
    for (const theme of ['dark', 'light'] as const) {
      const tokens = themeTokens(theme);
      expect(tokens['elev-overlay']).toBeTruthy();
      expect(tokens['elev-modal']).toBeTruthy();
      expect(tokens['elev-overlay']).not.toBe(tokens['elev-modal']);
    }
    expect(tokensCss).not.toMatch(/--elev-overlay:\s*var\(--elev-modal\)/);
  });

  it('keeps feature surface recipes beside their owning features', () => {
    const investigationsStyles = source('features/investigations/components/InvestigationsSection.css');
    const settingsStyles = source('features/settings/components/SystemSettingsModal.css');
    const scriptsStyles = source('features/investigations/pages/InvestigationScriptsPage.css');
    expect(baseCss).not.toMatch(/^\.panel-accent(?:\s|\{|,)/m);
    expect(investigationsStyles).toMatch(/\.investigations-section\s*\{/);
    expect(source('features/investigations/components/InvestigationsSection.tsx'))
      .toMatch(/<section className="investigations-section" aria-labelledby="investigations-heading">/);
    expect(source('features/investigations/components/InvestigationsSection.tsx'))
      .not.toMatch(/<SurfaceCard className="investigations-section"/);
    expect(baseCss).not.toContain('.success-banner');
    expect(settingsStyles).toContain('.settings-success');
    expect(baseCss).not.toContain('.script-viewer-pane');
    expect(scriptsStyles).toContain('.scripts-page__list');
  });

  it('keeps machine identity spacing and type on the shared design scale', () => {
    for (const path of [
      'features/machines/components/MachinePicker.css',
      'features/machines/components/machine-presence.css',
    ]) {
      expect(source(path), path).not.toMatch(/(?:gap|padding|margin|font-size):\s*[^;{}]*\b\d+(?:\.\d+)?(?:px|rem|em)\b/);
    }
  });

  it('keeps the script source editor visibly focused for keyboard users', () => {
    expect(source('features/investigations/modals/ScriptModal.css'))
      .toMatch(/\.script-editor__source:focus-visible\s*\{\s*outline:\s*var\(--border-strong\)\s+solid\s+var\(--color-focus\)/);
  });

});
