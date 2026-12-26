import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import postcss from "postcss";
import { expect, it } from "vitest";

const stylesheet = readFileSync(resolve(process.cwd(), "src/styles.css"), "utf8");
const css = postcss.parse(stylesheet);

it("declares one Home hero track whenever the collage is hidden", () => {
  const breakpointDeclarations: Array<{ columns?: string; areas?: string; collageDisplay?: string }> = [];
  css.walkAtRules("media", breakpoint => {
    if (breakpoint.params !== "(max-width: 1180px)") return;
    const declarations: { columns?: string; areas?: string; collageDisplay?: string } = {};
    breakpoint.walkRules(".studio-home-hero", rule => {
      rule.walkDecls("grid-template-columns", declaration => { declarations.columns = declaration.value; });
      rule.walkDecls("grid-template-areas", declaration => { declarations.areas = declaration.value; });
    });
    breakpoint.walkRules(".studio-home-collage", rule => {
      rule.walkDecls("display", declaration => { declarations.collageDisplay = declaration.value; });
    });
    breakpointDeclarations.push(declarations);
  });
  const selectedBreakpoint = breakpointDeclarations[breakpointDeclarations.length - 1];

  expect(selectedBreakpoint?.columns).toBe("minmax(0, 1fr)");
  expect(selectedBreakpoint?.areas).toBe('"copy" "composer"');
  expect(selectedBreakpoint?.collageDisplay).toBe("none");
});

it("retains the compact tablet spacing declarations", () => {
  const breakpoints: Array<{ homeGap?: string; heroPadding?: string; promptHeight?: string; recentHeight?: string }> = [];
  css.walkAtRules("media", breakpoint => {
    if (breakpoint.params !== "(max-width: 960px)") return;
    const declarations: { homeGap?: string; heroPadding?: string; promptHeight?: string; recentHeight?: string } = {};
    breakpoint.walkRules(".studio-home", rule => {
      rule.walkDecls("gap", declaration => { declarations.homeGap = declaration.value; });
    });
    breakpoint.walkRules(".studio-home-hero", rule => {
      rule.walkDecls("padding-block", declaration => { declarations.heroPadding = declaration.value; });
    });
    breakpoint.walkRules(".studio-composer-prompt", rule => {
      rule.walkDecls("min-height", declaration => { declarations.promptHeight = declaration.value; });
    });
    breakpoint.walkRules(".studio-recent-list button", rule => {
      rule.walkDecls("min-height", declaration => { declarations.recentHeight = declaration.value; });
    });
    breakpoints.push(declarations);
  });
  const selectedBreakpoint = breakpoints[breakpoints.length - 1];

  expect(selectedBreakpoint?.homeGap).toBe("1rem");
  expect(selectedBreakpoint?.heroPadding).toBe(".75rem .25rem");
  expect(selectedBreakpoint?.promptHeight).toBe("4rem");
  expect(selectedBreakpoint?.recentHeight).toBe("112px");
});

it("declares a compact phone Home stack and removes the inherited section spacer", () => {
  const breakpoints: Array<{ homeGap?: string; heroPadding?: string; sectionMargin?: string; promptHeight?: string; recentHeight?: string }> = [];
  css.walkAtRules("media", breakpoint => {
    if (breakpoint.params !== "(max-width: 600px)") return;
    const declarations: { homeGap?: string; heroPadding?: string; sectionMargin?: string; promptHeight?: string; recentHeight?: string } = {};
    breakpoint.walkRules(".studio-home", rule => rule.walkDecls("gap", declaration => { declarations.homeGap = declaration.value; }));
    breakpoint.walkRules(".studio-home-hero", rule => rule.walkDecls("padding-block", declaration => { declarations.heroPadding = declaration.value; }));
    breakpoint.walkRules(".studio-home-sections", rule => rule.walkDecls("margin-top", declaration => { declarations.sectionMargin = declaration.value; }));
    breakpoint.walkRules(".studio-composer-prompt", rule => rule.walkDecls("min-height", declaration => { declarations.promptHeight = declaration.value; }));
    breakpoint.walkRules(".studio-recent-list button", rule => rule.walkDecls("min-height", declaration => { declarations.recentHeight = declaration.value; }));
    breakpoints.push(declarations);
  });
  const selectedBreakpoint = breakpoints[breakpoints.length - 1];

  expect(selectedBreakpoint?.homeGap).toBe(".5rem");
  expect(selectedBreakpoint?.heroPadding).toBe(".35rem 0");
  expect(selectedBreakpoint?.sectionMargin).toBe("0");
  expect(selectedBreakpoint?.promptHeight).toBe("60px");
  expect(selectedBreakpoint?.recentHeight).toBe("76px");
});

it("declares 320px spacing budget without shrinking Home action targets", () => {
  const breakpoints: Array<{ homeGap?: string; heroGap?: string; heroPadding?: string; descriptionMargin?: string; composerPadding?: string; statusGap?: string; sectionGap?: string }> = [];
  css.walkAtRules("media", breakpoint => {
    if (breakpoint.params !== "(max-width: 340px)") return;
    const declarations: { homeGap?: string; heroGap?: string; heroPadding?: string; descriptionMargin?: string; composerPadding?: string; statusGap?: string; sectionGap?: string } = {};
    breakpoint.walkRules(".studio-home", rule => rule.walkDecls("gap", declaration => { declarations.homeGap = declaration.value; }));
    breakpoint.walkRules(".studio-home-hero", rule => {
      rule.walkDecls("gap", declaration => { declarations.heroGap = declaration.value; });
      rule.walkDecls("padding-block", declaration => { declarations.heroPadding = declaration.value; });
    });
    breakpoint.walkRules(".studio-home-description", rule => rule.walkDecls("margin-block", declaration => { declarations.descriptionMargin = declaration.value; }));
    breakpoint.walkRules(".studio-home-composer-card", rule => rule.walkDecls("padding", declaration => { declarations.composerPadding = declaration.value; }));
    breakpoint.walkRules(".studio-composer-heading", rule => rule.walkDecls("margin-bottom", declaration => { declarations.statusGap = declaration.value; }));
    breakpoint.walkRules(".studio-home-sections", rule => rule.walkDecls("gap", declaration => { declarations.sectionGap = declaration.value; }));
    breakpoints.push(declarations);
  });
  const selectedBreakpoint = breakpoints[breakpoints.length - 1];

  expect(selectedBreakpoint).toEqual({
    homeGap: "0",
    heroGap: "0",
    heroPadding: "0",
    descriptionMargin: ".1rem .2rem",
    composerPadding: ".5rem",
    statusGap: ".5rem",
    sectionGap: ".5rem",
  });
  let recentMinHeight: string | undefined;
  let starterMinHeight: string | undefined;
  css.walkAtRules("media", breakpoint => {
    if (breakpoint.params !== "(max-width: 600px)") return;
    breakpoint.walkRules(".studio-recent-list button", rule => rule.walkDecls("min-height", declaration => { recentMinHeight = declaration.value; }));
    breakpoint.walkRules(".studio-prompt-chips button", rule => rule.walkDecls("min-height", declaration => { starterMinHeight = declaration.value; }));
  });
  expect(recentMinHeight).toBe("76px");
  expect(starterMinHeight).toBe("44px");
});
