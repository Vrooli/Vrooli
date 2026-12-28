import { useEffect, useState, type ComponentType } from 'react';
import { NightPage } from '../night/NightPage';
import type { NightPageProps } from '../night/nightModel';
import type { Design } from './types';

/** How one design is drawn, and the typefaces that must be ready before the page counts as shown. */
export interface PageDesign { Page: ComponentType<NightPageProps>; fontFamilies: ReadonlySet<string> }

const night: PageDesign = { Page: NightPage, fontFamilies: new Set(['NightPark', 'NightJakarta', 'NightArchivo', 'NightBaloo', 'NightNunito']) };
let studio: PageDesign | undefined;

/** The signal and studio designs still draw older revisions and private drafts, so they load only for those. */
async function loadStudio(): Promise<PageDesign> {
  const { PresentationPage } = await import('./PresentationPage');
  return studio ??= { Page: PresentationPage, fontFamilies: new Set(['PresentationArchivo', 'PresentationSans', 'Presentation Mono']) };
}

export function usePageDesign(variant: Design | undefined): PageDesign | 'loading' | 'failed' {
  const [, arrived] = useState(false), [failed, setFailed] = useState(false);
  const known = variant === 'night' ? night : studio;
  const wanted = variant !== undefined && !known;
  useEffect(() => {
    if (!wanted) return;
    let live = true;
    loadStudio().then(() => { if (live) arrived(true); }, () => { if (live) setFailed(true); });
    return () => { live = false; };
  }, [wanted]);
  return known ?? (failed ? 'failed' : 'loading');
}
