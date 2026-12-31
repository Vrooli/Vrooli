import type { DownloadApp, DownloadAsset, PricingOverview } from '../../../shared/api/types';
import type { PresentationPageProps } from '../presentation/PresentationPage';
import { publicHref } from '../presentation/publicIntegration';
import { safeHref } from '../presentation/links';
import { actionKey, type Action, type Block } from '../presentation/types';
import type { BlockDisplay } from '../presentation/resources';
import { nightApp, type NightApp } from './apps';
import type { BarLink, BarProps } from './Bar';
import { EXHIBITS, isExhibit, type Exhibit, type ExhibitName } from './exhibits';
import { readOffers, type Offers } from './offers';

export type LiveBlock = Extract<Block, { kind: 'product-demo' }>;
export interface NightProduct extends NightApp { key: string; slug: string; name: string; tagline: string; href: string; detailLabel: string }

export interface NightPageProps extends PresentationPageProps {
  /** What the owner sells today. The page asks for everything on show, not for price IDs. */
  catalog?: PricingOverview;
  downloads?: readonly DownloadApp[];
  base?: string;
}

/** Everything a night page shows, joined once from the published content and its owners. */
export interface NightModel {
  bar: BarProps; foot: { label: string; links: BarLink[] };
  products: NightProduct[]; offers: Offers;
  locale: string; downloadHref: string; pricesHref: string; accountHref?: string;
  /** Products with at least one installer to give out. */
  released: ReadonlyMap<string, InstallerAccess>;
  display: (id: string) => BlockDisplay;
  link: (path: string) => string;
}

/**
 * The releases of an app that can be fetched. A row without a usable delivery
 * ID, or one that shares its ID with another, cannot be asked for safely.
 */
export function installersOf(app: DownloadApp | undefined): DownloadAsset[] {
  const rows = app?.platforms.filter(asset => asset.app_key === app.app_key && asset.bundle_key === app.bundle_key) ?? [];
  return rows.filter(asset => asset.platform && asset.release_version && Number.isSafeInteger(asset.id) && (asset.id ?? 0) > 0 && rows.filter(other => other.id === asset.id).length === 1);
}

type InstallerAccess = 'open' | 'plan' | 'mixed';

/** Use the same deliverable rows as the chooser. A price alone cannot establish access. */
export function releasedApps(downloads: readonly DownloadApp[]): ReadonlyMap<string, InstallerAccess> {
  const released = new Map<string, InstallerAccess>();
  for (const app of downloads) {
    const rows = installersOf(app);
    if (!rows.length) continue;
    const gated = rows.filter(row => row.requires_entitlement).length;
    released.set(app.app_key, gated === 0 ? 'open' : gated === rows.length ? 'plan' : 'mixed');
  }
  return released;
}

/** A published bundle can outlive its free installers. Only promise access for the apps on this page. */
export function bundleAccess(model: NightModel): InstallerAccess | 'waitlist' {
  const access = model.products.map(app => model.released.get(app.key));
  if (access.length && access.every(value => value === 'open')) return 'open';
  if (access.some(value => value === 'mixed' || value === 'open')) return 'mixed';
  return access.includes('plan') ? 'plan' : 'waitlist';
}

export function exhibitOf(block: LiveBlock): { name: ExhibitName; exhibit: Exhibit } {
  const name = block.content.renderer_ref;
  if (!isExhibit(name)) throw new Error(`Unknown live demo: ${name}`);
  return { name, exhibit: EXHIBITS[name] };
}

export function buildNightModel({ presentation, resolvedActions, authHref, siteLinks, catalog, downloads = [], base = '' }: NightPageProps): NightModel {
  const { page } = presentation, { shell } = page.display;
  const link = (path: string) => publicHref(path, base);
  const products = (presentation.spotlights ?? []).flatMap(app => {
    const look = nightApp(app.app_key);
    return look ? [{ ...look, key: app.app_key, slug: app.slug, name: app.name, tagline: app.tagline, href: safeHref(app.detail_route) ?? '#', detailLabel: page.display.apps[app.app_key]?.detail_label ?? app.name }] : [];
  });
  const actionHref = (action: Action | undefined) => {
    const owner = action ? resolvedActions?.[actionKey(action)] : undefined;
    return owner?.status === 'ready' ? owner.href : undefined;
  };
  const links: BarLink[] = page.navigation.items.map(item => {
    const product = products.find(app => app.href === item.target);
    return { label: item.label, accessibleLabel: item.accessible_label, href: safeHref(item.target) ?? '#', app: product, current: Boolean(product && product.key === presentation.app_key && presentation.scope === 'app') };
  });
  const foot: BarLink[] = page.footer.links.map(item => ({ label: item.label, href: safeHref(item.target) ?? '#' }));
  if (authHref) links.push({ label: 'Sign in', href: authHref });
  if (siteLinks) foot.push({ label: 'Contact', href: siteLinks.contactHref }, { label: 'Privacy', href: siteLinks.privacyHref }, { label: 'Terms', href: siteLinks.termsHref });
  const header = shell.header_action, headerHref = actionHref(header);
  return {
    bar: {
      brand: { name: shell.brand_name, href: safeHref(shell.brand_target) ?? '/' }, label: page.navigation.label, menuLabel: shell.menu_label, links,
      action: header && headerHref ? { label: header.label, accessibleLabel: header.accessible_label, href: headerHref } : undefined,
    },
    foot: { label: page.footer.label, links: foot },
    products, offers: readOffers(catalog, link), locale: page.locale, link,
    downloadHref: link('/download'), pricesHref: link('/#plans'), accountHref: authHref,
    released: releasedApps(downloads), display: id => page.display.blocks[id] ?? {},
  };
}
