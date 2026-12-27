import { useNearby } from "../../hooks/useComputers";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { Go } from "../pieces/controls";
import { Facts, Title } from "../pieces/words";

/** The first thing anybody sees. One button. */
export function Door() {
  const near = useNearby().data?.[0];
  useScene({ closed: true, stars: true });
  return (
    <>
      <Title sub={t("door.hint")}>{t("door.title")}</Title>
      <div className="acts"><Go to="/welcome/look" className="mainlink big">{t("door.look")}</Go></div>
      {near ? <Go to="/computers/join" className="textbutton">{t("door.near", { name: near.name })}</Go> : null}
      <details className="more">
        <summary>{t("door.what")}</summary>
        <Facts facts={[[t("door.machine"), t("door.machineWhy")], [t("door.helpers"), t("door.helpersWhy")], [t("door.projects"), t("door.projectsWhy")], [t("door.never"), t("door.neverWhy")]]} />
      </details>
    </>
  );
}
