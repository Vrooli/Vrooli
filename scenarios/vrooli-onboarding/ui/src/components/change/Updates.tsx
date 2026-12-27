import { type App, UpdateState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { useAppsHere } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import { hasNews, pathOf } from "../../lib/apps";
import { and, plainMomentOf } from "../../lib/words";
import { AppLine } from "../pieces/apps";
import { Act, Go } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { Back, Loaded, Note, Title } from "../pieces/words";

const NOTE: Partial<Record<UpdateState, string>> = {
  [UpdateState.AVAILABLE]: "updates.ready",
  [UpdateState.CHANGED_HERE]: "updates.changedHere",
  [UpdateState.WITHDRAWN]: "updates.withdrawn",
  [UpdateState.OTHER_PUBLISHER]: "updates.otherPublisher",
};
const MOST_WISHES = 200;

export function Updates() {
  const query = useAppsHere();
  const { askMany } = useChange();
  return (
    <Loaded query={query}>
      {({ apps, site }) => {
        const news = apps.filter(hasNews).sort((a, b) => a.update - b.update);
        const ready = news.filter((app) => app.update === UpdateState.AVAILABLE);
        return (
          <>
            <Back to="/rules">{t("title.rules")}</Back>
            <Title sub={ready.length ? t("updates.oneAtATime") : undefined}>{ready.length ? t("updates.waiting", { count: ready.length }) : t(site?.reachable ? "updates.none" : "updates.noneKnown")}</Title>
            {site && !site.reachable ? <Note icon="lock">{site.listedAt ? t("more.offline", { moment: plainMomentOf(site.listedAt) }) : t("more.offlineNoList")}</Note> : null}
            {news.length ? <Dozen name="news" items={news} render={(app) => <AppLine key={app.id} app={app} note={t(NOTE[app.update] ?? "")}><Side app={app} /></AppLine>} /> : null}
            {ready.length > 1 ? (
              <div className="acts stick"><Act look="main" onPress={() => { void askMany(ready.slice(0, MOST_WISHES).map((app) => wish.update(app.id)), (left) => [t("done.updatedAll", { count: Math.min(ready.length, MOST_WISHES) - left.length }), left.length ? t("done.leftOut", { count: left.length, names: and(ready.filter((app) => left.includes(app.id)).map((app) => app.name)) }) : ""].filter(Boolean).join(" ")); }}>{t("updates.all", { count: ready.length })}</Act></div>
            ) : null}
          </>
        );
      }}
    </Loaded>
  );
}

function Side({ app }: { app: App }) {
  const { ask, working } = useChange();
  if (app.update === UpdateState.AVAILABLE) return <Act small disabled={working(app.id)} aria-label={t("updates.updateNamed", { name: app.name })} onPress={() => { void ask([wish.update(app.id)], t("done.updated", { name: app.name })); }}>{t("act.update")}</Act>;
  if (app.update === UpdateState.CHANGED_HERE) return <Go to={`${pathOf(app.id)}/update`} className="textbutton">{t("act.choose")}</Go>;
  return <span className="side">{t("updates.kept")}</span>;
}
