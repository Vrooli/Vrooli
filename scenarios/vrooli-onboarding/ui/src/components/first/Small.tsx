import type { App } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { useNearby } from "../../hooks/useComputers";
import { useOpenApp } from "../../hooks/useOpenApp";
import { canOpen, modesFor } from "../../lib/apps";
import { appRefusal } from "../../lib/catalog";
import { t } from "../../i18n";
import { AppRow } from "../pieces/apps";
import { Act, Go } from "../pieces/controls";
import { Note, Title, Words } from "../pieces/words";

/** One app that sleeps when nobody uses it. It needs no house, only a way to grow. */
export function Small({ app }: { app: App }) {
  const { ask, mayChange, busy } = useChange();
  const { opening, open, desktop } = useOpenApp();
  const mayStay = modesFor(app).some(({ mode }) => mode === Mode.ALWAYS_ON);
  const refused = appRefusal(app);
  const openHere = Boolean(app.eligibility && canOpen(app) && desktop);
  const hint = !app.eligibility ? t("small.hint") : openHere ? t("small.onDemand") : undefined;
  const near = useNearby().data?.[0];
  return (
    <>
      <Title sub={hint}>{t("small.title", { name: app.name })}</Title>
      <ul className="list tight"><AppRow app={app} /></ul>
      {refused ? <Note icon="mind">{refused}</Note> : null}
      {app.eligibility && canOpen(app) && !desktop ? <Note icon="mind">{t("open.desktop")}</Note> : null}
      {openHere ? (
        <div className="acts">
          <Act look="main" disabled={opening || busy} onPress={() => { void open(app); }}>
            {opening ? t("open.waking") : t("open.named", { name: app.name })}
          </Act>
        </div>
      ) : null}
      <div className="list">
        {mayStay ? <button type="button" className="row" disabled={!mayChange || busy} onClick={() => { void ask([wish.mode(app.id, Mode.ALWAYS_ON)], t("done.alwaysOn", { name: app.name })); }}>
          <Words name={t("small.stay")} note={t("small.stayNote")} /><span className="side">{t("small.grow")}</span>
        </button> : null}
        <Go to="/apps/more" className="row"><Words name={t("small.second")} note={t("small.secondNote")} /><span className="side">{t("act.add")}</span></Go>
        {near ? <Go to="/computers/join" className="row"><Words name={t("small.join", { name: near.name })} note={t("small.joinNote")} /><span className="side">{t("small.joinSide")}</span></Go> : null}
      </div>
    </>
  );
}
