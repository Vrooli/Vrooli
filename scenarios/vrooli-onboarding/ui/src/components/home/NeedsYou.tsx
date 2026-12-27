import type { AttentionAction } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useChange } from "../../hooks/useChange";
import { useOverview } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isPlace } from "../../lib/router";
import { and, few, plainMomentOf, sentence } from "../../lib/words";
import { AppLine } from "../pieces/apps";
import { Go } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { Back, Loaded, Note, Title, Words } from "../pieces/words";

/** This many rooms or more, and the others go quiet so these can be seen. */
const CROWD = 8;

/** One thing that went wrong, whatever number of apps it touches. */
export function NeedsYou({ id }: { id: string }) {
  const query = useOverview();
  const { working } = useChange();
  const need = query.data?.attention.find((one) => one.id === id);
  const touched = need?.appIds ?? [];
  useScene({ spot: touched, only: touched.length > CROWD });
  return (
    <Loaded query={query}>
      {({ rooms }) => {
        if (!need) {
          return (
            <>
              <Title sub={t("needs.goneHint")}>{t("needs.gone")}</Title>
              <div className="list"><Go to="/" className="row"><Words name={t("needs.home")} /></Go></div>
            </>
          );
        }
        const waiting = rooms.filter((app) => touched.includes(app.id));
        const busy = working(need.partId) || touched.some(working);
        return (
          <>
            <Back to="/">{t("nav.home")}</Back>
            <Title sub={[sentence(need.detail), need.since && t("needs.since", { moment: plainMomentOf(need.since) })].filter(Boolean).join(" ")}>{sentence(need.title)}</Title>
            {busy ? <Note>{t("state.working")}</Note> : null}
            <ul className="list">
              {need.actions.map((action) => <li key={action.label}><ActionRow action={action} /></li>)}
              <li><Go to="/" className="row"><Words name={t("needs.later")} note={waiting.length < rooms.length ? t("needs.laterNote") : undefined} /></Go></li>
            </ul>
            {waiting.length > 1 ? (
              <Fold name="waiting" title={t("needs.who")} note={few(waiting.map((app) => app.name), 2)}>
                {() => <Dozen name="waiting" items={waiting} render={(app) => <AppLine key={app.id} app={app} />} />}
              </Fold>
            ) : waiting.length ? <p className="fine">{t("needs.touches", { names: and(waiting.map((app) => app.name)) })}</p> : null}
          </>
        );
      }}
    </Loaded>
  );
}

function ActionRow({ action: { act, label, detail, recommended } }: { action: AttentionAction }) {
  const { ask, mayChange, busy } = useChange();
  const inside = (
    <>
      <Words name={label} note={detail} />
      {recommended ? <span className="side">{t("needs.best")}</span> : null}
    </>
  );
  if (act.case === "wish") {
    const { value } = act;
    return <button type="button" className="row" disabled={!mayChange || busy} onClick={() => { void ask([value], t("done.fixed")); }}>{inside}</button>;
  }
  const href = act.value ?? "";
  if (isPlace(href)) return <Go to={href} className="row">{inside}</Go>;
  if (/^https?:\/\//.test(href)) return <a href={href} target="_blank" rel="noreferrer" className="row">{inside}</a>;
  return <div className="row">{inside}</div>;
}
