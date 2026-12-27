import type { Want } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import type { HouseSpec, KindId } from "@vrooli/house-world";
import { useState } from "react";
import { selectors } from "../../consts/selectors";
import { useKept } from "../../hooks/useKept";
import { useScene } from "../../hooks/usePicture";
import { useWants } from "../../hooks/useSetup";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import { go } from "../../lib/router";
import { sentence } from "../../lib/words";
import { ShapePicture, WantPicture } from "../house/Pictures";
import { Go, Press } from "../pieces/controls";
import { Tick } from "../pieces/icons";
import { Loaded, Note, Title, Words } from "../pieces/words";

/** What the step after this one gets. It survives a reload. */
export interface Picked {
  wants: string[];
}

/** The building sizes itself: something that works while nobody looks makes it a house. */
export const houseOf = (picked: Want[]): Pick<HouseSpec, "shape" | "rooms"> => ({
  shape: picked.length && !picked.some((want) => want.needsToStayOn) ? "cabin" : "house",
  rooms: picked.map((want) => ({ id: want.appId, name: want.appName, kind: (want.room?.kind || "study") as KindId, glow: "on" })),
});

export function Wants() {
  return <Loaded query={useWants()}>{(wants) => <Choose wants={wants} />}</Loaded>;
}

function Choose({ wants }: { wants: Want[] }) {
  const [ids, setIds] = useKept<string[]>("wants", []);
  const { shown } = useWorld();
  const picked = wants.filter((want) => ids.includes(want.id));
  const house = houseOf(picked);
  useScene({ house });
  const works = picked.find((want) => want.needsToStayOn);
  const [refused, setRefused] = useState<Want>();
  const press = (id: string): void => { setIds(ids.includes(id) ? ids.filter((one) => one !== id) : [...ids, id]); };
  return (
    <>
      <Title>{t("want.title")}</Title>
      <div className="tiles" role="group" aria-label={t("want.title")}>
        {wants.map((want) => (
          <button key={want.id} type="button" className="tile" aria-pressed={want.available ? ids.includes(want.id) : undefined} aria-disabled={!want.available} onClick={() => { setRefused(want.available ? undefined : want); if (want.available) press(want.id); }}>
            <WantPicture want={want} />
            <i aria-hidden="true"><Tick /></i>
            <Words name={want.sentence} note={want.available ? want.appName : <><span className="roomy">{sentence(want.whyNot)}</span><span className="brief" aria-hidden="true">{t("want.whyNot")}</span></>} />
          </button>
        ))}
      </div>
      <p className="need" aria-live="polite">
        <ShapePicture shape={house.shape} world={shown} />
        <span>{!picked.length ? t("want.none") : works ? t("want.house", { name: works.appName }) : t("want.cabin")}</span>
      </p>
      <div className="stick">
        <div aria-live="polite">{refused ? <Note icon="mind"><b>{refused.sentence}</b> {sentence(refused.whyNot)}</Note> : null}</div>
        <div className="acts">
        <Press look="main" disabled={!picked.length} data-testid={selectors.first.next} onClick={() => { go("/welcome/plan", { data: { wants: picked.map((want) => want.id) } satisfies Picked }); }}>{t("want.next")}</Press>
        <Go to="/apps/more" className="textbutton">{t("want.all")}</Go>
        </div>
      </div>
    </>
  );
}
