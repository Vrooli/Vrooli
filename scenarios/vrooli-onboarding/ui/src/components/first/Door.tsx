import type { KeptApp } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { SetupStanding } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { useNearby } from "../../hooks/useComputers";
import { useOverview, useRetainedHere } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { useSetup, useWants } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { offlineTask } from "../../lib/catalog";
import { KeptAppRow } from "../pieces/apps";
import { Go } from "../pieces/controls";
import { Facts, Title } from "../pieces/words";

/** A returning owner can review saved work before choosing something new. */
export function Door() {
  const near = useNearby().data?.[0];
  const { target } = useApi();
  const { data } = useSetup();
  const desktop = data?.site?.desktop;
  const overview = useOverview().data;
  // Only this installation's live, changeable inventory can offer its own
  // retained work. Interrupted setup and an existing house already say what
  // this computer is, so they never cause another list read.
  const retainedPossible = target === LOCAL && overview?.computer?.target === LOCAL && !overview.computer.viaTunnel &&
    overview.computer.canChange && overview.seenAt === undefined && overview.rooms.length === 0 && data?.standing === SetupStanding.NEW;
  const retained = useRetainedHere(retainedPossible);
  const kept = retainedPossible && retained.isSuccess ? retained.data : [];
  useScene({ closed: true, stars: true });
  return (
    <>
      {kept.length ? <Returning kept={kept} desktop={!!desktop} /> : desktop ? <DesktopDoor /> : (
        <>
          <Title sub={t("door.hint")}>{t("door.title")}</Title>
          <div className="acts"><Go to="/welcome/look" className="mainlink big">{t("door.look")}</Go></div>
        </>
      )}
      {near && !kept.length ? <Go to="/computers/join" className="textbutton">{t("door.near", { name: near.name })}</Go> : null}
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

/** Removed apps whose local work was kept, with the existing review as the way back. */
function Returning({ kept, desktop }: { kept: KeptApp[]; desktop: boolean }) {
  return (
    <>
      <Title sub={t("door.keptHint", { count: kept.length })}>{t("door.keptTitle")}</Title>
      <ul className="list tight">
        {kept.map((app) => <KeptAppRow key={app.id} app={app} action={t("act.bringBack")} />)}
      </ul>
      <div className="acts">
        <Go to={desktop ? "/welcome/want" : "/welcome/look"} className="textbutton">{t(desktop ? "door.explore" : "door.look")}</Go>
      </div>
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
