import { useEffect, useRef, type CSSProperties } from 'react';
import { watchVisible } from './browser';
import manifest from './pieces.json';

/**
 * A product's own component, running on the page with sample data. The
 * component is compiled from the product's source by scripts/product-pieces.mjs
 * and is fetched just before it comes into view.
 */
export type PieceProduct = keyof typeof manifest.products;
interface Mounted { ready: Promise<void>; update: (props: object) => void; unmount: () => void }
interface PieceLibrary { mount: (host: HTMLElement, piece: string, props: object, page: Record<string, string>) => Mounted }
declare global { interface Window { Pieces?: Partial<Record<PieceProduct, PieceLibrary>> } }

const libraries = new Map<PieceProduct, Promise<PieceLibrary>>();
function loadLibrary(product: PieceProduct): Promise<PieceLibrary> {
  const known = libraries.get(product);
  if (known) return known;
  const loading = new Promise<PieceLibrary>((resolve, reject) => {
    const fail = () => { libraries.delete(product); script.remove(); reject(new Error(`The ${product} pieces did not load`)); };
    const script = document.createElement('script');
    script.src = new URL(`pieces/${manifest.products[product].folder}/${product}.js`, document.baseURI).href;
    script.onload = () => { const library = window.Pieces?.[product]; if (library) resolve(library); else fail(); };
    script.onerror = fail;
    document.head.append(script);
  });
  libraries.set(product, loading);
  return loading;
}

const DRESS: Record<PieceProduct, Record<string, string>> = {
  aquila: { class: 'dark', 'data-theme': 'dark' }, vega: {}, worlds: { 'data-world': 'meadow' },
};

export interface PieceProps {
  product: PieceProduct; name: string;
  /** What the visitor would see, in words. Read out, and shown if the piece cannot load. */
  label: string;
  /** Sample data and callbacks. Memoize it: a new object is a new update. */
  props?: object;
  /** What the product keeps on its own page element, such as its theme. */
  dress?: Record<string, string>;
  className?: string; style?: CSSProperties;
  /** Scenery that should stop while it is off screen. */
  pausable?: boolean;
}

export function Piece({ product, name, label, props, dress, className = '', style, pausable = false }: PieceProps) {
  const host = useRef<HTMLDivElement>(null);
  const live = useRef<Mounted>();
  const latest = useRef(props ?? {});
  latest.current = props ?? {};
  const look = useRef(dress);
  useEffect(() => {
    const node = host.current;
    if (!node) return;
    let gone = false, paused = false, stopPausing: (() => void) | undefined;
    const start = () => {
      void loadLibrary(product).then(library => {
        if (gone) return;
        const mounted = library.mount(node, name, latest.current, { ...DRESS[product], ...look.current });
        live.current = mounted;
        if (pausable) stopPausing = watchVisible(node, ({ visible }) => { if (paused === visible) { paused = !visible; mounted.update({ paused }); } });
      }).catch((error: unknown) => { if (!gone) { node.dataset.pieceFailed = 'load'; console.error('[landing-page-business-suite] a product piece did not load', error); } });
    };
    let near: (() => void) | undefined;
    if (typeof IntersectionObserver !== 'undefined') near = watchVisible(node, ({ visible }) => { if (visible) { near?.(); start(); } }, { rootMargin: '1100px 0px' });
    else start();
    return () => { gone = true; near?.(); stopPausing?.(); live.current?.unmount(); live.current = undefined; };
  }, [product, name, pausable]);
  useEffect(() => { live.current?.update(props ?? {}); }, [props]);
  return <div className={`piece-at ${className}`.trim()} role="group" aria-label={label} style={style}>
    <div ref={host} data-piece={name}><p className="piece-words">{label}</p></div>
  </div>;
}
