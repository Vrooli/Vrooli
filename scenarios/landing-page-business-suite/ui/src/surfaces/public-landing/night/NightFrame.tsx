import { useId, type ReactNode } from 'react';
import type { Presentation } from '../presentation/types';
import { Bar, Foot } from './Bar';
import { sectionHref } from './browser';
import type { NightModel } from './nightModel';
import { NightRoot } from './NightRoot';
import type { World } from './theme';

/** What every published night page has in common: its world, the bar, one main and the foot. */
export function NightFrame({ presentation, model, page, world, scroll = false, scenery, children, end }: {
  presentation: Presentation; model: NightModel; page: string; world: World; scroll?: boolean;
  scenery?: ReactNode; children: ReactNode;
  /** The closing scene, when it carries the foot itself. */
  end?: ReactNode;
}) {
  const main = `${useId()}-main`, { preview, fallback } = presentation.diagnostics;
  // An embedded private preview belongs to the editor's landmark, not a second main.
  const Content = preview ? 'div' : 'main';
  return <NightRoot world={world} page={page} scroll={scroll} lang={presentation.page.locale} data-presentation-mode={presentation.mode}
    data-presentation-preview={preview} data-presentation-fallback={fallback ?? false}>
    <a className="skip-link" href={sectionHref(main)}>{presentation.page.display.shell.skip_label}</a>
    {preview && <div className="private-notice">{presentation.page.display.shell.preview_label}</div>}
    {scenery}
    <Bar {...model.bar} morph={scroll} />
    <Content id={main} tabIndex={-1}>{children}</Content>
    {end ?? <footer><Foot {...model.foot} /></footer>}
  </NightRoot>;
}
