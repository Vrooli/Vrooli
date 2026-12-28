import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type HTMLAttributes, type ReactNode } from 'react';
import { prefersCalm } from './browser';
import { changeWorld, followScroll, lookStyle, type World } from './theme';
import './styles/base.css';

interface NightRootProps extends HTMLAttributes<HTMLDivElement> {
  world: World;
  /** Which page this is; its stylesheet is scoped to `.nx-<page>`. */
  page: string;
  /** Let the sections on the page choose the world as they scroll past. */
  scroll?: boolean;
  children: ReactNode;
}

/** The ground every night page stands on: one element that carries the world's theme. */
export function NightRoot({ world, page, scroll = false, className = '', children, ...rest }: NightRootProps) {
  const root = useRef<HTMLDivElement>(null);
  // The theme is painted on the element itself, so React sets only the first one.
  const [first] = useState(() => ({ world, style: lookStyle(world) as CSSProperties, moves: !prefersCalm() }));
  useEffect(() => scroll && root.current ? followScroll(root.current) : undefined, [scroll]);
  useLayoutEffect(() => !scroll && root.current ? changeWorld(root.current, world) : undefined, [scroll, world]);
  return <div {...rest} ref={root} className={`nx nx-${page} ${first.moves ? 'moves' : ''} ${className}`.trim().replace(/\s+/g, ' ')} data-world={first.world} style={first.style}>{children}</div>;
}
