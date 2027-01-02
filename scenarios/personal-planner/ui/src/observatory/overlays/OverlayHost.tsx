import { YouSheet } from "../shell/Chrome";
import type { PageKey } from "../shell/nav";
import { useOverlays } from "../state/overlays";
import { FocusLayer } from "./FocusScope";
import { CaptureLayer, DrawerLayer, PopLayer, usePreloadOverlays } from "./layers";
import { MiniBar } from "./MiniBar";

/** Mounts whichever layers are open, in their fixed stacking order. */
export function OverlayHost({ page }: { page: PageKey }) {
  const { sheet } = useOverlays();
  usePreloadOverlays();
  return (
    <>
      <div id="mb"><MiniBar page={page} /></div>
      <div id="dr"><DrawerLayer /></div>
      <div id="pal"><CaptureLayer /></div>
      <FocusLayer />
      <div id="pop"><PopLayer /></div>
      <div id="sheet">{sheet === "you" ? <YouSheet /> : null}</div>
    </>
  );
}
