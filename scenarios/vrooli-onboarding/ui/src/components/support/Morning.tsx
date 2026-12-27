import type { WorldChoice } from "@vrooli/house-world";
import { useEffect, useRef } from "react";
import { usePicture } from "../../hooks/usePicture";
import { useSupport } from "../../hooks/useSupport";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import type { Wanted } from "../../lib/support";
import { WorldPicture } from "../house/Pictures";
import { Go, Press } from "../pieces/controls";
import { Title } from "../pieces/words";

const NOON = 12;

/** A look that stayed for a night went home. Said once: the next day nobody mentions it. */
export function Morning({ night, onShown, onEnd }: { night: WorldChoice; onShown: () => void; onEnd: () => void }) {
  const { house } = usePicture();
  const { keep } = useWorld();
  const { data: support } = useSupport();
  const shown = useRef(onShown);
  useEffect(() => { shown.current(); }, []);
  const name = house?.houses.find((one) => one.id === night.house)?.name.toLowerCase();
  return (
    <>
      <Title sub={name ? t("morning.hint", { name }) : t("morning.hintPlain")}>{t(new Date().getHours() < NOON ? "morning.title" : "morning.later")}</Title>
      <div className="night"><WorldPicture world={night} width={600} height={420} /></div>
      <div className="acts stick">
        {support?.supporter ? <Press look="main" onClick={() => { keep(night); onEnd(); }}>{t("morning.keep")}</Press>
          : support?.amounts.length ? <Go to="/support" data={{ world: night } satisfies Wanted} className="mainlink">{t("morning.keep")}</Go> : null}
        <Press look={support?.supporter || support?.amounts.length ? "quiet" : "main"} onClick={onEnd}>{t("morning.nice")}</Press>
      </div>
    </>
  );
}
