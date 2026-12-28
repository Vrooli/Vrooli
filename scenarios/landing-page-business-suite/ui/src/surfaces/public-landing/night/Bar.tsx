import { useEffect, useRef } from 'react';
import type { NightApp } from './apps';
import { Rabbit } from './Marks';
import { Morph } from './Type';
import { siteCopy } from '../site/siteCopy';

export interface BarLink { label: string; href: string; accessibleLabel?: string; app?: NightApp; current?: boolean }
export interface BarProps {
  brand: { name: string; href: string };
  label: string; menuLabel: string;
  links: readonly BarLink[];
  action?: BarLink;
  /** The page moves between worlds, so labels are set in all of their faces. */
  morph?: boolean;
}

function Label({ morph, children }: { morph?: boolean; children: string }) {
  return morph ? <Morph>{children}</Morph> : <span className="own">{children}</span>;
}

/** The brand bar. It belongs to whichever world is on screen. */
export function Bar({ brand, label, menuLabel, links, action, morph }: BarProps) {
  const menu = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    const close = (event: Event) => {
      const node = menu.current;
      if (!node?.open) return;
      if (event instanceof KeyboardEvent) {
        if (event.key !== 'Escape') return;
        node.open = false;
        node.querySelector('summary')?.focus();
      } else if (event.target instanceof Node && !node.contains(event.target)) node.open = false;
    };
    document.addEventListener('click', close);
    document.addEventListener('keydown', close);
    return () => { document.removeEventListener('click', close); document.removeEventListener('keydown', close); };
  }, []);
  const link = (item: BarLink, inMenu: boolean) => <a key={item.href + item.label} href={item.href} aria-label={item.accessibleLabel === item.label ? undefined : item.accessibleLabel}
    aria-current={item.current ? 'page' : undefined} data-for={item.app?.world}>
    {inMenu ? <>{item.app && <img src={item.app.icon} alt="" width={26} height={26} />}{item.label}</> : <Label morph={morph}>{item.label}</Label>}
  </a>;
  return <header className="bar">
    {/* Before the name has loaded the link is only a drawing, and still needs one. */}
    <a className="brand" href={brand.href} aria-label={brand.name ? undefined : siteCopy.home}><Rabbit /><Label morph={morph}>{brand.name}</Label></a>
    {links.length > 0 && <nav aria-label={label}>{links.map(item => link(item, false))}</nav>}
    {action && <a className="get" href={action.href} aria-label={action.accessibleLabel === action.label ? undefined : action.accessibleLabel}><Label morph={morph}>{action.label}</Label></a>}
    {links.length > 0 && <details ref={menu}><summary aria-label={menuLabel}><i /></summary>
      <nav aria-label={menuLabel} onClick={() => { if (menu.current) menu.current.open = false; }}>{links.map(item => link(item, true))}{action && link(action, true)}</nav></details>}
  </header>;
}

export function Foot({ label, links }: { label: string; links: readonly BarLink[] }) {
  return <nav className="foot" aria-label={label}>{links.map(item => <a key={item.href + item.label} href={item.href}>{item.label}</a>)}</nav>;
}
