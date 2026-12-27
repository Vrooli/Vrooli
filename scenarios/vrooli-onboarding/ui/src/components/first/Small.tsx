import type { App } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { useNearby } from "../../hooks/useComputers";
import { t } from "../../i18n";
import { AppRow } from "../pieces/apps";
import { Go } from "../pieces/controls";
import { Title, Words } from "../pieces/words";

/** One app that sleeps when nobody uses it. It needs no house, only a way to grow. */
export function Small({ app }: { app: App }) {
  const { ask, mayChange, busy } = useChange();
  const near = useNearby().data?.[0];
  return (
    <>
      <Title sub={t("small.hint")}>{t("small.title", { name: app.name })}</Title>
      <ul className="list tight"><AppRow app={app} /></ul>
      <div className="list">
        <button type="button" className="row" disabled={!mayChange || busy} onClick={() => { void ask([wish.mode(app.id, Mode.ALWAYS_ON)], t("done.alwaysOn", { name: app.name })); }}>
          <Words name={t("small.stay")} note={t("small.stayNote")} /><span className="side">{t("small.grow")}</span>
        </button>
        <Go to="/apps/more" className="row"><Words name={t("small.second")} note={t("small.secondNote")} /><span className="side">{t("act.add")}</span></Go>
        {near ? <Go to="/computers/join" className="row"><Words name={t("small.join", { name: near.name })} note={t("small.joinNote")} /><span className="side">{t("small.joinSide")}</span></Go> : null}
      </div>
    </>
  );
}
