import { useEffect, useState } from 'react';

const narrower = (width: number) => typeof window.matchMedia === 'function' ? window.matchMedia(`(max-width:${String(width - 1)}px)`) : undefined;

/** True below `width`. The products' components take a height, so the page has to choose one. */
export function useNarrow(width = 861): boolean {
  const [narrow, setNarrow] = useState(() => narrower(width)?.matches ?? false);
  useEffect(() => {
    const query = narrower(width);
    if (!query) return;
    const change = () => { setNarrow(query.matches); };
    change();
    query.addEventListener('change', change);
    return () => { query.removeEventListener('change', change); };
  }, [width]);
  return narrow;
}

/** The first screen's height. A phone's address bar must not resize a scene halfway through. */
export function useScreenHeight(): number {
  const [height] = useState(() => window.innerHeight);
  return height;
}
