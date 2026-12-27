import { type App, type AppDetail, ChangeKind, Origin, type PlanChangeResponse, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useMemo } from "react";
import { useApi } from "../../api/context";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { reason } from "../../lib/refusal";
import { useCards } from "../../hooks/useComputers";
import { useOverview, useParts, usePast, usePlan } from "../../hooks/useLibrary";
import { useReading } from "../../hooks/useReading";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { mayWorkOn } from "../../lib/computers";
import { cameFrom, pathOf } from "../../lib/apps";
import { roomSpec } from "../../lib/house";
import { broughtAlong, downloadOf } from "../../lib/plan";
import { few, sentence, size } from "../../lib/words";
import { Allow } from "../change/Allow";
import { ChangedMeanwhile, Yes } from "../change/Yes";
import { Act, Go } from "../pieces/controls";
import { Back, Facts, Note, Title, Words } from "../pieces/words";
import { KeptCopies } from "./KeptCopies";

/** What an app is, what it brings, and what is in the way, before anything happens. */
export function BeforeYouAdd({ app, detail }: { app: App; detail: AppDetail }) {
  const { ask, approve, busy, mayChange } = useChange();
  const past = usePast();
  const wishes = useMemo(() => [wish.add(app.id)], [app.id]);
  const { data: plan, error } = usePlan(wishes, mayChange && !past);
  const reading = useReading(plan);
  const { data: overview } = useOverview();
  useScene({ preview: roomSpec(app) });

  const { name } = app;
  const own = app.origin === Origin.OWN;
  const wasHere = detail.keptData.length > 0;
  const word = wasHere ? t("act.bringBack") : own ? t("add.addIt") : t("add.addNamed", { name });
  const changes = plan?.changes ?? [];
  const along = broughtAlong(changes);
  const download = downloadOf(changes) || Number(app.downloadBytes ?? 0);
  const blocked = (plan?.blockers.length ?? 0) > 0;

  if (plan && blocked) return <DoesNotFit app={app} detail={detail} plan={plan} wishes={wishes} onAllow={(allowed) => { void ask(allowed, t("done.added", { name })); }} />;
  return (
    <>
      <Back to="/apps/more">{t("nav.apps")}</Back>
      <Title sub={own ? t("add.foundHere") : sentence(app.line)}>{own ? t("add.newHere", { name }) : name}</Title>
      <ChangedMeanwhile reading={reading} />
      <Facts
        facts={[
          own ? [t("app.madeBy"), t("add.you")] : cameFrom(app) && [t("app.from"), cameFrom(app)],
          own && [t("add.checked"), t("add.no")],
          own && app.line && [t("add.itSays"), app.line],
          plan && [t("add.brings"), few(along) || t("add.bringsNothing")],
          download > 0 && [t("add.download"), size(download)],
          app.memoryBytes !== undefined && [t("add.memory"), t("add.memoryWhenOn", { size: size(app.memoryBytes) })],
          [t("add.asksFor"), detail.keys.length ? t("add.keys", { count: detail.keys.length }) : t("add.nothingKnown")],
          detail.platforms.length > 0 && [t("app.runsOn"), few(detail.platforms)],
          Boolean(overview?.computer?.name) && [t("add.goesOn"), overview?.computer?.name],
        ]}
      />
      {changes.filter((one) => one.kind === ChangeKind.CHANGE_COMPUTER).map((one) => <Note key={one.id} icon="mind">{sentence(one.sentence)}</Note>)}
      {[...detail.warnings, ...(plan?.warnings ?? [])].map((warning) => <Note key={warning} icon="mind">{sentence(warning)}</Note>)}
      {error ? <Note tone="bad" icon="mind">{sentence(reason(error))}</Note> : null}
      <div className="acts stick">
        {past ? <Act look="main" disabled={busy} onPress={() => { void ask(wishes, t("done.added", { name })); }}>{word}</Act>
          : <Yes reading={reading} look="main" disabled={busy} onPress={() => { if (plan) void approve(plan, wishes, t("done.added", { name }), { watch: true }); }}>{word}</Yes>}
        {own ? <Go to="/apps/more" className="textbutton">{t("act.notNow")}</Go> : null}
      </div>
      <KeptCopies detail={detail} open />
    </>
  );
}

/** Something is in the way. The free way out comes first. */
function DoesNotFit({ app, detail, plan: { blockers, lifts }, wishes, onAllow }: { app: App; detail: AppDetail; plan: PlanChangeResponse; wishes: Wish[]; onAllow: (wishes: Wish[]) => void }) {
  const { target } = useApi();
  const { data: overview } = useOverview();
  const { data: parts } = useParts();
  const cards = useCards();
  const total = overview?.memory?.totalBytes ?? 0n;
  const required = detail.usesParts.filter((link) => link.required).map((link) => link.id);
  // One engine larger than the whole computer. Engines take turns, so a full computer is not a reason.
  const giant = total > 0n ? parts?.parts.find((part) => required.includes(part.id) && (part.memoryLimitBytes ?? 0n) > total) : undefined;
  const others = cards.filter((one) => one.target !== target && mayWorkOn(one));
  const computer = overview?.computer?.name || t("fit.thisComputer");
  return (
    <>
      <Back to="/apps/more">{t("nav.apps")}</Back>
      {giant ? (
        <Title sub={t("fit.needs", { part: giant.name, size: size(giant.memoryLimitBytes ?? 0n), computer, total: size(total) })}>{t("fit.tooBig", { name: app.name, computer })}</Title>
      ) : <Title sub={sentence(app.line)}>{t("fit.notYet", { name: app.name })}</Title>}
      {giant ? null : blockers.map((blocker) => <Note key={blocker} icon="mind">{sentence(blocker)}</Note>)}
      {lifts.map((lift) => <Allow key={`${lift.appId} ${lift.kind}`} lift={lift} wishes={wishes} onAllow={onAllow} />)}
      <div className="list">
        {others.map((one) => <Go key={one.target} to={pathOf(app.id)} target={one.target} className="row"><Words name={t("fit.elsewhere", { name: one.name })} note={t("fit.elsewhereNote")} /></Go>)}
        <Go to="/apps/more" className="row"><Words name={t("fit.other")} /></Go>
      </div>
      <KeptCopies detail={detail} open />
    </>
  );
}
