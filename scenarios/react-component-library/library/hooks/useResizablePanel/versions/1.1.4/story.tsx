import { useMemo, useRef } from "react";
import {
  useResizablePanel,
  type ResizeStorage,
  type UseResizablePanelOptions,
} from "./useResizablePanel";

type StoryProps = { args: Omit<UseResizablePanelOptions, "containerRef" | "panelRef" | "storage"> };

/** A stored size the persisted fixture restores; the adapter is a callback pair, so args cannot carry it. */
const SEEDED_SIZE = "150";

/** The smallest host a hook needs: a container, the panel it sizes, and the separator it returns. */
export function Panel({ args }: StoryProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const storage = useMemo<ResizeStorage | undefined>(() => {
    if (!args.storageKey) return undefined;
    const values = new Map([[args.storageKey, SEEDED_SIZE]]);
    return {
      get: (key) => values.get(key) ?? null,
      set: (key, value) => void values.set(key, value),
    };
  }, [args.storageKey]);
  const { separatorProps, panelProps, size } = useResizablePanel({
    ...args,
    containerRef,
    panelRef,
    storage,
  });
  return (
    <div ref={containerRef} style={{ display: "flex", minInlineSize: 0 }}>
      <div
        ref={panelRef}
        {...panelProps}
        style={{
          ...panelProps.style,
          position: "relative",
          flex: "0 0 auto",
          overflowWrap: "anywhere",
        }}
      >
        {`${size} pixels`}
        <div
          {...separatorProps}
          data-testid="hooks.use-resizable-panel"
          style={{
            ...separatorProps.style,
            position: "absolute",
            insetBlock: 0,
            insetInlineEnd: -6,
            inlineSize: 12,
          }}
        />
      </div>
      <div style={{ flex: "1 1 auto", minInlineSize: 0, overflowWrap: "anywhere" }}>Workspace</div>
    </div>
  );
}
