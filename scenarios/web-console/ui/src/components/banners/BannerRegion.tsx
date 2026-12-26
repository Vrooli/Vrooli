import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { BannerRegion as LibraryBannerRegion } from "@vrooli/react-component-library/Banner/1";
import type { BannerDamping } from "@vrooli/react-component-library/Banner";
import { strings } from "../../consts/strings";
import type { BannerDescriptor, MaybeBanner } from "./types";

export interface BannerRegionProps {
  /** Every possible notice; falsy entries are inactive conditions. */
  readonly banners: readonly MaybeBanner[];
  /**
   * Region-wide appearance/disappearance timing, merged over the per-tone
   * defaults. A single noisy condition should carry its own override instead.
   */
  readonly damping?: Partial<BannerDamping>;
}

/**
 * web-console's top-chrome notice region.
 *
 * Arbitration, damping, collapse/expand, and status-bar tinting are the
 * library's — this file is only the app's configuration of them: its locale
 * bridge and its stable test ids.
 *
 * The region is the one owner of the notch tint, and it derives that from the
 * *presented* set rather than from the raw conditions. That distinction is
 * load-bearing: a condition outlives the reader dismissing its notice, so a
 * second reader computing the tint from conditions leaves the status bar
 * coloured for a banner that is no longer on screen.
 */
export default function BannerRegion({ banners, damping }: BannerRegionProps) {
  const { t } = useTranslation();

  // The region is one compact notice surface. Closing it dismisses every
  // notice that was active at that moment, rather than revealing the next
  // condition behind it. New conditions still appear, and a dismissed
  // condition becomes eligible again after it has cleared.
  const activeIds = banners.flatMap((banner) => banner ? [banner.id] : []);
  const activeIdsKey = [...activeIds].sort().join("\u0000");
  const [dismissedIds, setDismissedIds] = useState<ReadonlySet<string>>(() => new Set());

  useEffect(() => {
    const current = new Set(activeIdsKey ? activeIdsKey.split("\u0000") : []);
    setDismissedIds((previous) => {
      const next = new Set([...previous].filter((id) => current.has(id)));
      return next.size === previous.size ? previous : next;
    });
  }, [activeIdsKey]);

  const visibleBanners: MaybeBanner[] = banners.map((banner) => {
    if (!banner || dismissedIds.has(banner.id)) return null;
    const descriptor = banner as BannerDescriptor;
    return {
      ...descriptor,
      onDismiss: () => {
        descriptor.onDismiss?.();
        setDismissedIds((previous) => new Set([...previous, ...activeIds]));
      },
    };
  });

  return (
    <LibraryBannerRegion
      banners={visibleBanners}
      damping={damping}
      ariaLabel={t(strings.banners.regionLabel)}
      // The library's default concatenates the count with an English phrase.
      // This app has real pluralisation, so it renders the label itself.
      overflowLabel={(count, expanded) =>
        expanded ? t(strings.banners.showLess) : t(strings.banners.moreNotices, { count })
      }
      testId="banner-region"
      // No safe-area padding here: the region always sits inside `TopSafeArea`,
      // whose `StatusBarFill` already reserves the notch. Padding it again
      // pushed the banner a full status-bar height below the strip.
      className="wc-stable-theme relative z-[var(--layer-banner)] w-full"
    />
  );
}
