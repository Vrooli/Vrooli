import { useNearby } from "../../hooks/useComputers";
import { useScene } from "../../hooks/usePicture";
import { useSetup, useWants } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { offlineTask } from "../../lib/catalog";
import { Go } from "../pieces/controls";
import { Facts, Title } from "../pieces/words";

/** The first thing anybody sees. One button. */
export function Door() {
  const near = useNearby().data?.[0];
  // Entry already read setup. A direct link may arrive without a result.
  const { data } = useSetup(false);
  const desktop = data?.site?.desktop;
  useScene({ closed: true, stars: true });
  return (
    <>
      {desktop ? <DesktopDoor /> : (
        <>
          <Title sub={t("door.hint")}>{t("door.title")}</Title>
          <div className="acts"><Go to="/welcome/look" className="mainlink big">{t("door.look")}</Go></div>
        </>
      )}
      {near ? <Go to="/computers/join" className="textbutton">{t("door.near", { name: near.name })}</Go> : null}
      <details className="more">
        <summary>{t("door.what")}</summary>
        <Facts facts={[
          [t("door.machine"), t("door.machineWhy")],
          [t("door.catalog"), t("door.catalogWhy")],
          data && !desktop && [t("door.helpers"), t("door.helpersWhy")],
          data && !desktop && [t("door.projects"), t("door.projectsWhy")],
          [t("door.never"), t("door.neverWhy")],
        ]} />
      </details>
      <div className="acts"><Go to="/welcome/ways" className="textbutton">{t("door.ways")}</Go></div>
    </>
  );
}

/** Skip the hardware detour for a verified task. No application is selected
 * until the person explicitly chooses one on the next screen. */
function DesktopDoor() {
  const { data, site } = useWants();
  const local = offlineTask(data);
  return (
    <>
      <Title sub={local ? t("door.example", { task: local.sentence, name: local.appName }) : t(site?.viewOnly ? "door.viewOnly" : "door.desktopHint")}>{t(site?.viewOnly ? "door.preview" : "door.title")}</Title>
      <div className="acts">
        <Go to="/welcome/want" className="mainlink big">{t("door.explore")}</Go>
        <Go to="/welcome/look" className="textbutton">{t("door.look")}</Go>
      </div>
    </>
  );
}
