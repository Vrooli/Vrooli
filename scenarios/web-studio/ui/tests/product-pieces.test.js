import { describe, expect, it } from 'vitest';
import { scopeSelectors, splitFonts } from '../../tools/product-pieces/scope-css.mjs';

const flat = (css) => scopeSelectors(css).replace(/\s+/g, ' ').trim();

describe('product piece styles', () => {
  it('turns page-level selectors into the piece and leaves the rest alone', () => {
    expect(flat(':root{--a:1}')).toBe('.piece-page{--a:1}');
    expect(flat('html.dark body .card{color:red}')).toBe('.piece-page.dark .card{color:red}');
    expect(flat('.body-text,.root{color:red}')).toBe('.body-text,.root{color:red}');
  });

  it('keeps commas inside :is() together', () => {
    expect(flat(':is(.a,.b) p,body{margin:0}')).toBe(':is(.a,.b) p,.piece-page{margin:0}');
  });

  it('makes width rules follow the piece and keeps device rules on the device', () => {
    expect(flat('@media (max-width:640px){.a{color:red}}')).toContain('@container piece (max-width:640px)');
    expect(flat('@media (prefers-reduced-motion:reduce){.a{color:red}}')).toContain('@media (prefers-reduced-motion:reduce)');
  });

  it('does not rewrite animation steps', () => {
    expect(flat('@keyframes x{from{opacity:0}50%{opacity:.5}to{opacity:1}}')).toBe('@keyframes x{from{opacity:0}50%{opacity:.5}to{opacity:1}}');
  });

  it('separates fonts, which only load from the page itself', () => {
    const { fonts, rest } = splitFonts('@font-face{font-family:A;src:url(a.woff2)}.a{color:red}');
    expect(fonts).toContain('font-family:A');
    expect(rest).toBe('.a{color:red}');
  });
});
