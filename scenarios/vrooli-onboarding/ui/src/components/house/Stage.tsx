import type { HouseSpec, Pick } from "@vrooli/house-world";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { Component, type DragEvent, type ReactNode, useMemo } from "react";
import { useApi } from "../../api/context";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { useCards, useTravel } from "../../hooks/useComputers";
import { useOverview } from "../../hooks/useLibrary";
import { type Scene, usePicture } from "../../hooks/usePicture";
import { useBalloon } from "../../hooks/useSupport";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import { MANY, pathOf } from "../../lib/apps";
import { islandsOf } from "../../lib/computers";
import { DRAGGED, houseSpec } from "../../lib/house";
import { go } from "../../lib/router";

/** The picture may fail on a computer without a graphics chip. The screens must not. */
class Safely extends Component<{ children: ReactNode }, { broken: boolean }> {
  state = { broken: false };
  static getDerivedStateFromError() { return { broken: true }; }
  render() { return this.state.broken ? null : this.props.children; }
}

export interface Covered {
  left: number;
  bottom: number;
}

/** The house as the screen wants it seen. */
const dressed = (spec: HouseSpec, { preview, closed, stars, annex, notes, balloon, dark, house }: Scene): HouseSpec => ({
  ...spec, ...(house && { ...house, size: undefined, parts: [] }), preview, closed, stars, annex, notes, balloon,
  ...(dark && { rooms: spec.rooms.map((room) => ({ ...room, glow: "stopped" })) }),
});

/** The house itself. Everything it can do is also a row on the card, so it is hidden from screen readers. */
export function Stage({ covered, near, onNear }: { covered: Covered; near: string; onNear: (id: string) => void }) {
  const { house, scene, setWorld } = usePicture();
  const { data: overview } = useOverview();
  const { data, shown } = useWorld();
  const { target } = useApi();
  const cards = useCards();
  const { ask } = useChange();
  const still = useMediaQuery("(prefers-reduced-motion: reduce)");

  const spec = useMemo(() => overview && dressed({ ...houseSpec(overview, data, shown), name: overview.computer?.name, islands: scene.view?.at === "street" ? islandsOf(cards, target) : undefined }, scene), [overview, data, shown, scene, cards, target]);
  const travel = useTravel();
  const { ride } = useBalloon();
  const crowded = (overview?.rooms.length ?? 0) > MANY;

  const pick = ({ kind, id }: Pick): void => {
    if (kind === "home") go("/");
    else if (kind === "balloon") ride();
    else if (kind === "part") go(`/apps/parts/${encodeURIComponent(id)}`);
    else if (kind === "island") void travel(id).then(() => { go("/", { target: id }); });
    else {
      // In a big house the first press comes closer, and the second goes in.
      if (crowded && near !== id && !scene.view) onNear(id);
      else go(pathOf(id));
    }
  };

  const over = (event: DragEvent): void => { if (event.dataTransfer.types.includes(DRAGGED)) event.preventDefault(); };
  const drop = (event: DragEvent): void => {
    const dropped = event.dataTransfer.getData(DRAGGED);
    if (!dropped) return;
    event.preventDefault();
    const { id, name } = JSON.parse(dropped) as { id: string; name: string };
    void ask([wish.add(id)], t("done.added", { name }));
  };

  if (!house || !spec) return <div className="stage" />;
  return (
    <div className="stage" aria-hidden="true" onDragOver={over} onDrop={drop}>
      <Safely>
        <house.HouseWorld
          style={{ height: "100%" }}
          house={spec}
          view={scene.view ?? (near ? { at: "near", id: near } : undefined)}
          highlight={scene.spot ?? (near ? [near] : [])}
          dimOthers={scene.only}
          panel={covered}
          reducedMotion={still}
          labels={{ keys: t("nav.keys"), tools: t("parts.toolbox") }}
          onPick={pick}
          onWorld={setWorld}
        />
      </Safely>
    </div>
  );
}
