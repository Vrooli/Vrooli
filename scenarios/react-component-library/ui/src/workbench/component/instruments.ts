/**
 * Instrument maths for the in-context page.
 *
 * Colour parsing for the page surface, and horizontal overflow at the reference
 * widths. Component-fit verdicts and their thresholds belong to the preview
 * harness; nothing here judges a component. Nothing in this module knows React.
 */

export interface Rgb {
  r: number;
  g: number;
  b: number;
  a: number;
}

const HEX = /^#([0-9a-f]{3,8})$/i;
const RGB = /^rgba?\(([^)]+)\)$/i;

function clampChannel(value: number): number {
  return Math.max(0, Math.min(255, Math.round(value)));
}

function parseAlpha(raw: string | undefined): number {
  if (raw === undefined) return 1;
  const trimmed = raw.trim();
  if (trimmed.endsWith("%")) {
    const percent = Number.parseFloat(trimmed);
    return Number.isFinite(percent) ? Math.max(0, Math.min(1, percent / 100)) : 1;
  }
  const parsed = Number.parseFloat(trimmed);
  return Number.isFinite(parsed) ? Math.max(0, Math.min(1, parsed)) : 1;
}

function parseChannel(raw: string): number {
  const trimmed = raw.trim();
  if (trimmed.endsWith("%")) {
    const percent = Number.parseFloat(trimmed);
    return Number.isFinite(percent) ? clampChannel((percent / 100) * 255) : 0;
  }
  const parsed = Number.parseFloat(trimmed);
  return Number.isFinite(parsed) ? clampChannel(parsed) : 0;
}

/** Parses the colour formats a computed style can return. Null means "unknown". */
export function parseCssColor(value: string | undefined | null): Rgb | null {
  if (!value) return null;
  const input = value.trim();
  if (!input || input === "transparent") return { r: 0, g: 0, b: 0, a: 0 };

  const hex = HEX.exec(input);
  if (hex?.[1]) {
    const digits = hex[1];
    if (digits.length === 3 || digits.length === 4) {
      const [r, g, b, a] = digits.split("");
      return {
        r: Number.parseInt(`${r}${r}`, 16),
        g: Number.parseInt(`${g}${g}`, 16),
        b: Number.parseInt(`${b}${b}`, 16),
        a: a ? Number.parseInt(`${a}${a}`, 16) / 255 : 1,
      };
    }
    if (digits.length === 6 || digits.length === 8) {
      return {
        r: Number.parseInt(digits.slice(0, 2), 16),
        g: Number.parseInt(digits.slice(2, 4), 16),
        b: Number.parseInt(digits.slice(4, 6), 16),
        a: digits.length === 8 ? Number.parseInt(digits.slice(6, 8), 16) / 255 : 1,
      };
    }
    return null;
  }

  const rgb = RGB.exec(input);
  if (!rgb?.[1]) return null;
  const parts = rgb[1]
    .split(/[/,]/)
    .map((part) => part.trim())
    .filter(Boolean);
  if (parts.length < 3) return null;
  const [red = "0", green = "0", blue = "0", alpha] = parts;
  return {
    r: parseChannel(red),
    g: parseChannel(green),
    b: parseChannel(blue),
    a: parseAlpha(alpha),
  };
}

/** WCAG 2.1 relative luminance. */
export function relativeLuminance(color: Rgb): number {
  const channel = (value: number) => {
    const srgb = value / 255;
    return srgb <= 0.03928 ? srgb / 12.92 : ((srgb + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(color.r) + 0.7152 * channel(color.g) + 0.0722 * channel(color.b);
}

/**
 * Overflow is read from `scrollWidth` against the page's logical width, never
 * from a scaled rect. Invalid input returns false; the check layer treats such
 * a row as unmeasured rather than trusting the default.
 */
export function overflowAt(width: number, scrollWidth: number, tolerance = 1): boolean {
  if (!Number.isFinite(width) || !Number.isFinite(scrollWidth) || width <= 0) return false;
  return scrollWidth > width + tolerance;
}
