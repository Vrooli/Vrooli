import type { WorldChoice } from "@vrooli/house-world";
import { useEffect, useRef } from "react";
import { useKept } from "../../hooks/useKept";
import { useMayChange } from "../../hooks/useLibrary";
import { usePicture } from "../../hooks/usePicture";
import { useSupport } from "../../hooks/useSupport";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import { type LightName, worldName } from "../../lib/house";
import type { Wanted } from "../../lib/support";
import { WorldPicture } from "../house/Pictures";
import { Chip, Chips, Go, Press } from "../pieces/controls";
import { Star } from "../pieces/icons";
import { Title } from "../pieces/words";
import { Postcard } from "./Postcard";

const LIGHTS: LightName[] = ["night", "dusk", "day"];

/** A house and a place, in any mix. No world changes how an app works. */
export function WorldScreen() {
  const [tab, setTab] = useKept<"house" | "place">("tab", "house", ["house", "place"]);
  const { house, missing } = usePicture();
  const { own, shown, overnight, hold, keep } = useWorld();
  const mayChange = useMayChange();
  const { data: support } = useSupport();
  const asks = support?.amounts.length ? !support.supporter : false;
  const tray = useRef<HTMLDivElement>(null);
  const showTray = useRef(false);
  useEffect(() => {
    if (showTray.current) tray.current?.scrollIntoView({ block: "nearest" });
    showTray.current = false;
  }, [shown]);
  // A look that was only held up goes down again when you leave.
  useEffect(() => () => { hold(undefined); }, [hold]);

  if (!house && !missing) return <Title>{t("wait.looking")}</Title>;
  if (!house) return <Title sub={t("world.noPictureHint")}>{t("world.noPicture")}</Title>;
  const open = support?.supporter ?? false;
  const free = (world: WorldChoice): boolean =>
    open || ((house.houses.find((one) => one.id === world.house)?.free ?? false) && (house.places.find((one) => one.id === world.place)?.free ?? false));
  const choose = (part: Partial<WorldChoice>): void => {
    const next = { ...shown, ...part };
    if (free(next) && mayChange) keep(next);
    else if (overnight && "light" in part && mayChange) keep(next, true);
    else {
      showTray.current = true;
      hold(next);
    }
  };
  const choices: { id: string; name: string; say: string; free: boolean; world: WorldChoice }[] = tab === "house"
    ? house.houses.map((one) => ({ ...one, world: { ...shown, house: one.id } }))
    : house.places.map((one) => ({ ...one, world: { ...shown, place: one.id } }));
  const trying = !free(shown);

  return (
    <>
      <Title>{t(tab === "house" ? "world.whichHouse" : "world.whichPlace")}</Title>
      <Chips label={t("world.what")}>
        <Chip on={tab === "house"} onPress={() => { setTab("house"); }}>{t("world.house")}</Chip>
        <Chip on={tab === "place"} onPress={() => { setTab("place"); }}>{t("world.place")}</Chip>
        <span className="gap" />
        {LIGHTS.map((light) => <Chip key={light} on={shown.light === light} onPress={() => { choose({ light }); }}>{t(`world.${light}`)}</Chip>)}
      </Chips>
      <div className="worlds">
        {choices.map((one) => (
          <button key={one.id} type="button" className="worldcard" title={one.say} aria-pressed={shown[tab] === one.id} onClick={() => { choose({ [tab]: one.id }); }}>
            <WorldPicture world={one.world} />
            {one.free || open ? null : <i><Star /><span className="unseen">{t("world.supporters")}</span></i>}
            <b>{one.name}</b>
          </button>
        ))}
      </div>
      {trying ? (
        <div className="tray" ref={tray} aria-live="polite">
          <p><b>{t("world.sentence", { name: worldName(house, shown) })}</b> {t(overnight ? "world.untilMorning" : "world.withSupport")}</p>
          <div className="acts">
            {asks ? <Go to="/support" data={{ world: shown } satisfies Wanted} className="mainlink">{t("support.name")}</Go> : null}
            {overnight || !mayChange ? null : <Press look={asks ? "plain" : "main"} onClick={() => { keep(shown, true); }}>{t("world.stay")}</Press>}
            <Press look={overnight && !asks ? "main" : "quiet"} disabled={overnight && !mayChange} onClick={() => { if (overnight) keep(own); else hold(undefined); }}>{t(overnight ? "world.sendHome" : "world.backToMine")}</Press>
          </div>
        </div>
      ) : null}
      <Postcard world={shown} />
      <p className="fine">{open ? t("support.isOpen") : <><Star /> {t("world.starNote")}</>}</p>
    </>
  );
}
