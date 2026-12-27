import type { WorldChoice } from "@vrooli/house-world";
import { type ReactNode, useEffect, useState } from "react";
import { useNotice } from "../../hooks/useNotice";
import { type HousePackage, usePicture } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { Press } from "../pieces/controls";

const POSTCARD = { width: 1200, height: 800 };

/** "Castle, rolling hills" */
export const worldName = ({ houses, places }: HousePackage, world: WorldChoice): string => t("world.named", {
  house: houses.find((one) => one.id === world.house)?.name ?? "",
  place: (places.find((one) => one.id === world.place)?.name ?? "").toLowerCase(),
});

/** A still of the house as it stands, without anybody's names on it. */
export function Postcard({ world: look, main, children }: { world: WorldChoice; /** The one yellow button of its page. */ main?: boolean; /** What stands beside it. */ children?: ReactNode }) {
  const { world, house } = usePicture();
  const say = useNotice();
  const [card, setCard] = useState("");
  const name = house ? worldName(house, look) : "";
  useEffect(() => { setCard(""); }, [name]);
  if (!world) return null;
  const make = async (): Promise<void> => {
    try {
      const still = await world.picture(POSTCARD.width, POSTCARD.height);
      if (typeof still === "string") {
        setCard(still);
        return;
      }
      const canvas = document.createElement("canvas");
      canvas.width = still.width;
      canvas.height = still.height;
      canvas.getContext("2d")?.drawImage(still, 0, 0);
      setCard(canvas.toDataURL("image/jpeg", 0.92));
    } catch {
      say({ text: t("world.noPostcard") });
    }
  };
  if (!card) return <div className="acts"><Press look={main ? "main" : "plain"} onClick={() => { void make(); }}>{t("world.postcard")}</Press>{children}</div>;
  return (
    <div className="acts">
      <img className="postcard" src={card} alt={t("world.postcardOf", { name })} />
      <a className="textbutton" href={card} download={`${name}.${card.startsWith("data:image/svg") ? "svg" : "jpg"}`}>{t("world.savePostcard")}</a>
      <Press look="quiet" onClick={() => { setCard(""); }}>{t("act.close")}</Press>
      {children}
    </div>
  );
}
