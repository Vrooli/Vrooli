import { useEffect, useRef, useState } from "react";
import { chromeTheme } from "@vrooli/react-component-library/ChromeTheme/1";
import {
  BannerRegion,
  renderedBackgroundOf,
  type BannerAction,
  type BannerDescriptor,
  type BannerRegionProps,
} from "./Banner";

/** A notice as plain data: callbacks cannot travel in args, so the specimen supplies them. */
type FixtureBanner = Omit<BannerDescriptor, "actions" | "icon" | "onDismiss"> & {
  actions?: readonly Omit<BannerAction, "icon" | "onSelect">[];
};
type StoryProps = { args: Omit<BannerRegionProps, "banners"> & { banners: FixtureBanner[] } };

const noop = () => undefined;

/** The region, with every action wired to a no-op selection handler. */
export function Region({ args }: StoryProps) {
  const banners = args.banners.map((banner) => ({
    ...banner,
    actions: banner.actions?.map((action) => ({ ...action, onSelect: noop })),
  }));
  return <BannerRegion {...args} banners={banners} />;
}

/**
 * The invariant that matters on a phone: the colour handed to the OS status bar
 * is the colour the notice actually rendered as. An earlier release kept a
 * hand-written colour table beside a token-derived `color-mix` palette, the two
 * drifted, and the notch showed a different blue from the banner under it.
 *
 * It asserts the value the region publishes, read straight from the service,
 * rather than the painted strip: the strip's colour propagates differently
 * inside the composite review sheet's iframes.
 */
export function ChromeMatch({ args }: StoryProps) {
  const [verdict, setVerdict] = useState("PENDING");
  // Scoped to this subtree: several stories can share a page on the review sheet.
  const scopeRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    let settled = false;
    const readings = () => {
      const scope = scopeRef.current;
      return {
        banner: scope?.querySelector("[data-rcl-banner]") ?? null,
        measured:
          scope
            ?.querySelector("[data-rcl-banner-region]")
            ?.getAttribute("data-rcl-banner-chrome") ?? null,
      };
    };
    const check = () => {
      if (settled) return true;
      const { banner, measured } = readings();
      // The region publishes a fallback first and replaces it once the rendered
      // colour resolves; latching on the first value would call a correct
      // component broken, so wait for all three readings to agree.
      if (!banner || !measured || measured === "unmeasured") return false;
      const published = chromeTheme.current()?.statusColor ?? null;
      if (published !== measured) return false;
      const rendered = renderedBackgroundOf(banner);
      if (!rendered) return false;
      settled = true;
      setVerdict(
        published === rendered
          ? "CHROME-MATCH"
          : `CHROME-MISMATCH published ${published} vs rendered ${rendered}`,
      );
      return true;
    };

    if (check()) return;
    const unsubscribe = chromeTheme.subscribe(() => {
      check();
    });
    // Timeouts, not animation frames: a tile below the fold may never be given any.
    const retries = [50, 150, 400, 800, 1600].map((delay) => window.setTimeout(check, delay));
    // A bounded last word, so a genuine failure reports what it saw.
    const deadline = window.setTimeout(() => {
      if (settled) return;
      settled = true;
      const { banner, measured } = readings();
      setVerdict(
        `CHROME-MISMATCH published ${chromeTheme.current()?.statusColor ?? "none"} vs measured ${measured ?? "?"} vs rendered ${banner ? renderedBackgroundOf(banner) : "?"}`,
      );
    }, 6000);
    return () => {
      unsubscribe();
      retries.forEach((timer) => {
        window.clearTimeout(timer);
      });
      window.clearTimeout(deadline);
    };
  }, []);

  return (
    <div ref={scopeRef} data-chrome-verdict={verdict}>
      <Region args={args} />
    </div>
  );
}
