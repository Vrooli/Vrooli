import { CatalogExit, OfferRecovery } from "../pieces/Catalog";
import { SetupReport } from "../pieces/SetupReport";
import { type App, type AppDetail, ChangeKind, Origin, type PlanChangeResponse, UpdateState, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useMemo } from "react";
import { useApi } from "../../api/context";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { useCards } from "../../hooks/useComputers";
import { useOverview, useParts, usePast, usePlan } from "../../hooks/useLibrary";
import { useReading } from "../../hooks/useReading";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { mayWorkOn } from "../../lib/computers";
import { cameFrom, pathOf } from "../../lib/apps";
import { appRefusal } from "../../lib/catalog";
import { roomSpec } from "../../lib/house";
import { broughtAlong, downloadOf, usesExistingData } from "../../lib/plan";
import { few, sentence, size } from "../../lib/words";
import { PackageCosts } from "../change/PackageCosts";
import { Allow } from "../change/Allow";
import { ChangedMeanwhile, Yes } from "../change/Yes";
import { Act, Go, Press } from "../pieces/controls";
import { Awaiting, Back, Facts, Note, Title, Words } from "../pieces/words";
import { KeptCopies } from "./KeptCopies";

/** What an app is, what it brings, and what is in the way, before anything happens. */
export function BeforeYouAdd({ app, detail }: { app: App; detail: AppDetail }) {
  const { ask, approve, busy, mayChange } = useChange();
  const past = usePast();
  const wishes = useMemo(() => [wish.add(app.id)], [app.id]);
  const refused = appRefusal(app);
  const { data: plan, error, isFetching, refetch } = usePlan(wishes, mayChange && !past && !refused);
  const reading = useReading(plan);
  const { data: overview } = useOverview();
  useScene(refused ? {} : { preview: roomSpec(app) });

  const { name } = app;
  const own = app.origin === Origin.OWN;
  const wasHere = detail.retainedBytes !== undefined || detail.keptData.length > 0;
  const word = wasHere ? t("act.bringBack") : own ? t("add.addIt") : t("add.addNamed", { name });
  const changes = plan?.changes ?? [];
  const along = broughtAlong(changes);
  const estimate = downloadOf(changes);
  const download = plan ? estimate.complete ? estimate.bytes : undefined : app.downloadBytes;
  const blocked = (plan?.blockers.length ?? 0) > 0;
  const retained = detail.retainedBytes;
  const restoring = Boolean(app.eligibility || plan?.desktop) && retained !== undefined;

  if (refused) return (
    <>
      <Back to="/apps/more">{t("nav.apps")}</Back>
      <Title sub={sentence(app.line)}>{app.update === UpdateState.WITHDRAWN ? t("fit.withdrawn") : t(app.eligibility ? "fit.desktop" : "fit.notYet", { name })}</Title>
      <Note icon="mind" tone={app.update === UpdateState.WITHDRAWN ? "bad" : undefined}>{refused}</Note>
      <OfferRecovery eligibility={app.eligibility} />
      <KeptCopies detail={detail} open />
    </>
  );
  if (plan && blocked) return <DoesNotFit retrying={isFetching} retry={() => { void refetch(); }} app={app} detail={detail} plan={plan} wishes={wishes} onAllow={(allowed) => { void ask(allowed, t("done.added", { name })); }} />;
  if (error && mayChange && !past) return (
    <>
      <Back to="/apps/more">{t("nav.apps")}</Back>
      <Title>{name}</Title>
      <Awaiting inside query={{ error, refetch }} />
    </>
  );
  return (
    <>
      <Back to="/apps/more">{t("nav.apps")}</Back>
      <Title sub={restoring ? t("kept.saved", { size: size(retained) }) : own ? t("add.foundHere") : sentence(app.line)}>
        {restoring ? t("kept.return", { name }) : own ? t("add.newHere", { name }) : name}
      </Title>
      <ChangedMeanwhile reading={reading} />
      {changes.filter((one) => one.kind === ChangeKind.CHANGE_COMPUTER || (plan?.desktop && (one.lasting || usesExistingData(one)))).map((one) =>
        one.kind === ChangeKind.ADD_APP && one.data?.copyFirst && !one.lasting && !one.keptReleases.length
          ? <p key={one.id}>{sentence(one.sentence)}</p>
          : <Note key={one.id} icon="mind">{sentence(one.sentence)}</Note>)}
      {[...detail.warnings, ...(plan?.warnings ?? [])].map((warning) => <Note key={warning} icon="mind">{sentence(warning)}</Note>)}
      <Facts
        facts={[
          own ? [t("app.madeBy"), t("add.you")] : cameFrom(app) && [t("app.from"), cameFrom(app)],
          own && [t("add.checked"), t("add.no")],
          own && app.line && [t("add.itSays"), app.line],
          plan && (!plan.desktop || along.length > 0) && [t("add.brings"), few(along) || t("add.bringsNothing")],
          !app.eligibility && !plan?.desktop && (download === undefined || download > 0n) && [t("add.download"), download === undefined ? t("cost.unknown") : size(download)],
          app.memoryBytes !== undefined && [t("add.memory"), t("add.memoryWhenOn", { size: size(app.memoryBytes) })],
          (!app.eligibility || detail.keys.length > 0) && [t("add.asksFor"), detail.keys.length ? t("add.keys", { count: detail.keys.length }) : t("add.nothingKnown")],
          detail.platforms.length > 0 && [t("app.runsOn"), few(detail.platforms)],
          !plan?.desktop && Boolean(overview?.computer?.name) && [t("add.goesOn"), overview?.computer?.name],
        ]}
      />
      {plan ? <PackageCosts plan={plan} /> : null}
      <div className="acts">
        {past ? <Act look="main" disabled={busy} onPress={() => { void ask(wishes, t("done.added", { name })); }}>{word}</Act>
          : <Yes reading={reading} look="main" disabled={busy || !mayChange || isFetching} onPress={() => { if (plan) void approve(plan, wishes, t("done.added", { name }), { watch: true }); }}>{word}</Yes>}
        {own ? <Go to="/apps/more" className="textbutton">{t("act.notNow")}</Go> : null}
      </div>
      <KeptCopies detail={detail} open showCurrent={!restoring} />
    </>
  );
}

/** Something is in the way. The free way out comes first. */
function DoesNotFit({ app, detail, plan, wishes, onAllow, retrying, retry }: { retrying: boolean; retry: () => void; app: App; detail: AppDetail; plan: PlanChangeResponse; wishes: Wish[]; onAllow: (wishes: Wish[]) => void }) {
  const { target } = useApi();
  const { data: overview } = useOverview();
  const { data: parts } = useParts();
  const { blockers, lifts, desktop } = plan;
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
      ) : <Title sub={sentence(app.line)}>{t(desktop ? "fit.desktop" : "fit.notYet", { name: app.name })}</Title>}
      {giant ? null : blockers.map((blocker) => <Note key={blocker} icon="mind">{sentence(blocker)}</Note>)}
      {desktop ? <div className="acts"><Press look="main" disabled={retrying} onClick={retry}>{t(retrying ? "wait.looking" : "fit.retry")}</Press></div> : null}
      {lifts.map((lift) => <Allow key={`${lift.appId} ${lift.kind}`} lift={lift} wishes={wishes} onAllow={onAllow} />)}
      <div className="list">
        {others.map((one) => <Go key={one.target} to={pathOf(app.id)} target={one.target} className="row"><Words name={t("fit.elsewhere", { name: one.name })} note={t("fit.elsewhereNote")} /></Go>)}
        {desktop ? <CatalogExit /> : <Go to="/apps/more" className="row"><Words name={t("fit.other")} /></Go>}
      </div>
      {desktop ? <SetupReport issue={{ stage: "review", plan }} /> : null}
      <KeptCopies detail={detail} open />
    </>
  );
}
