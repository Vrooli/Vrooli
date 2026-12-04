import { createRef, useMemo } from "react";
import { useRovingFocus } from "@vrooli/react-component-library/useRovingFocus/1";

// The desk lays its tab panels outside the toolbar so the editor can scroll independently.
export function useDeskTabs<T extends string>(ids: readonly T[], active: T, select: (id: T) => void, panelId: string) {
  const refs = useMemo(() => ids.map(() => createRef<HTMLButtonElement>()), [ids]);
  const onKeyDown = useRovingFocus(refs, ids.indexOf(active), (index) => {
    const next = ids[index];
    if (next !== undefined) select(next);
  }, { orientation: "horizontal" });
  return {
    onKeyDown,
    tabProps: (id: T) => ({
      id: `${panelId}-tab-${id}`,
      role: "tab",
      ref: refs[ids.indexOf(id)],
      tabIndex: active === id ? 0 : -1,
      "aria-selected": active === id,
      "aria-controls": panelId,
      onClick: () => select(id),
    }),
  };
}
