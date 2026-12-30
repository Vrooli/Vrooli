import { useMemo } from 'react';
import { AquilaPage, VegaPage, WorldsPage, type AppPageProps } from './AppPages';
import type { NightApp } from './apps';
import { HomePage } from './HomePage';
import { buildNightModel, type NightPageProps } from './nightModel';

const APP_PAGES: Record<NightApp['world'], (props: AppPageProps) => JSX.Element> = { aquila: AquilaPage, vega: VegaPage, worlds: WorldsPage };

/** Draws a page published with `theme.variant: night`. */
export function NightPage(props: NightPageProps) {
  const { presentation, resolvedActions, authHref, siteLinks, catalog, downloads, base } = props;
  const model = useMemo(() => buildNightModel({ presentation, resolvedActions, authHref, siteLinks, catalog, downloads, base }), [presentation, resolvedActions, authHref, siteLinks, catalog, downloads, base]);
  if (presentation.scope === 'bundle') return <HomePage presentation={presentation} model={model} />;
  const product = model.products.find(app => app.key === presentation.app_key);
  if (!product) throw new Error(`No night page is drawn for ${presentation.app_key ?? 'this app'}`);
  const Page = APP_PAGES[product.world];
  return <Page presentation={presentation} model={model} product={product} onArtifactSelect={props.onArtifactSelect} />;
}
