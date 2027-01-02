// Remove this adapter and import useButtonLabelFit from Button/2 after 2.2.18 ships.
import { useCallback, useLayoutEffect, useState } from "react";
import { useResizeObserver } from "@vrooli/react-component-library/useResizeObserver/1";

export function useButtonLabelFit(content: string) {
  const { ref: observe, rect } = useResizeObserver<HTMLElement>();
  const [text, setText] = useState<HTMLElement | null>(null);
  const ref = useCallback((button: HTMLButtonElement | null) => {
    const node = button?.querySelector<HTMLElement>('[data-control-slot="label"]') ?? null;
    observe(node);
    setText(node);
  }, [observe]);
  const [clipped, setClipped] = useState(false);
  const isClipped = useCallback(() => !!text && text.scrollWidth > text.clientWidth, [text]);
  useLayoutEffect(() => setClipped(isClipped()), [content, rect, isClipped]);
  return { ref, clipped, isClipped };
}
