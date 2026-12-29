import { SetupReport } from "../pieces/SetupReport";
import { ChangeKind, type Lift, LiftKind, type PlanChangeResponse, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useMemo, useState } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { packWishes, subjectOf, unpackWishes, wishesIn } from "../../api/wishes";
import { type AskedFor, useChange } from "../../hooks/useChange";
import { useApp, useOverview, usePlan, usePlanReview } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { roomSpec } from "../../lib/house";
import { useReading } from "../../hooks/useReading";
import { t } from "../../i18n";
import { downloadOf, ordinaryAddition, silentNoCopy } from "../../lib/plan";
import { reason } from "../../lib/refusal";
import { go, goBack, useHere } from "../../lib/router";
import { sentence, size } from "../../lib/words";
import { Go, Press } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { Facts, Loaded, Note, Title, Words } from "../pieces/words";
import { Allow } from "./Allow";
import { PackageCosts } from "./PackageCosts";
import { Made } from "./Made";
import { ChangedMeanwhile, Yes } from "./Yes";
import { isRecord } from "../../lib/values";

const isPlanRequest = (data: unknown): data is AskedFor =>
  isRecord(data) && "wishes" in data && typeof data.done === "string" && (data.moved === undefined || typeof data.moved === "boolean");

/**
 * What will happen, what it costs, and one yes. Shown when something is lost or in the way, and when an app or
 * an agent sends a person here with its wishes in the address. The plan is always a new one from the library.
 */
export function PlanScreen() {
  const { data, wishes: address, review } = useHere();
  const asked = isPlanRequest(data) ? data : undefined;
  const reviewHandle = review?.trim() ?? "";
  const wishes = useMemo(() => (reviewHandle ? [] : asked ? unpackWishes(asked.wishes) : wishesIn(address ?? "")), [asked, address, reviewHandle]);
  const byWishes = usePlan(wishes, !reviewHandle);
  const byReview = usePlanReview(reviewHandle, Boolean(reviewHandle));
  const query = reviewHandle ? byReview : byWishes;
  const reading = useReading(query.data);
  const api = useApi();
  const { approve, busy, mayChange } = useChange();
  const { target } = api;
  const { data: overview } = useOverview();
  const [liftError, setLiftError] = useState("");
  const liftReview = async (lift: Lift): Promise<void> => {
    if (!reviewHandle) return;
    setLiftError("");
    try {
      await api.planReview(reviewHandle, [lift]);
      await query.refetch();
    } catch (error) {
      setLiftError(reason(error) || t("plan.liftFailed"));
    }
  };
  if (!reviewHandle && !wishes.length) {
    return (
      <>
        <Title sub={t(address ? "plan.badLinkHint" : "plan.nothingHint")}>{t(address ? "plan.badLink" : "plan.nothing")}</Title>
        <div className="acts"><Go to="/" className="mainlink">{t("act.home")}</Go></div>
      </>
    );
  }
  const done = asked?.done ?? (isRecord(data) && typeof data.done === "string" ? data.done : t("done.changed"));
  const askInstead = (other: Wish[]): void => { go("/plan", { data: { wishes: packWishes(other), done } satisfies AskedFor, replace: true, quiet: true }); };
  // Who came by a link has no page of ours to go back to.
  const leave = asked || reviewHandle ? goBack : () => { go("/"); };
  const there = target === LOCAL ? undefined : overview?.computer?.name;
  const title = (blocked: boolean): string => t(blocked ? (there ? "plan.blockedOn" : "plan.blocked") : there ? "plan.titleOn" : "plan.title", { name: there });
  return (
    <Loaded query={query}>
      {(plan) => {
        const blocked = plan.blockers.length > 0;
        const adding = there ? undefined : ordinaryAddition(plan, wishes);
        const wish = wishes.length === 1 ? wishes[0]?.wish : undefined;
        const keeping = plan.desktop && !there && wish?.case === "removeApp" && !wish.value.release && !wish.value.deleteData && !wish.value.deleteCopy && !wish.value.dataCopy
          ? plan.changes.find((change) => change.kind === ChangeKind.REMOVE_APP && change.subjectId === wish.value.appId)
          : undefined;
        const needsRoom = plan.lifts.some((lift) => lift.kind === LiftKind.WITHOUT_COPY);
        return (
          <>
            <Title sub={asked?.moved ? t("plan.changedMeanwhile") : asked ? undefined : t("plan.sentHere")}>{adding ? t("cost.add", { names: adding.subjectName }) : keeping && !blocked ? t("plan.remove", { name: keeping.subjectName }) : title(blocked)}</Title>
            <ChangedMeanwhile reading={reading} />
            {plan.blockers.map((line) => <Note key={line} tone="bad" icon="mind">{sentence(line)}</Note>)}
            {plan.lifts.map((lift) => <Allow key={`${lift.appId} ${lift.kind}`} lift={lift} wishes={wishes} onAllow={reviewHandle ? () => { void liftReview(lift); } : askInstead} />)}
            {liftError ? <Note tone="bad" icon="mind">{sentence(liftError)}</Note> : null}
            {plan.warnings.map((line) => <Note key={line} icon="mind">{sentence(line)}</Note>)}
            {blocked ? null : adding ? <><NewRoom id={adding.subjectId} /><PackageCosts plan={plan} /></> : <Happens plan={plan} wishes={wishes} onWishes={askInstead} />}
            <div className="acts">
              {blocked ? null : <Yes reading={reading} look="main" big={Boolean(adding)} disabled={busy || !mayChange || query.isFetching} onPress={() => { void approve(plan, wishes, done, { watch: true, again: reviewHandle ? () => api.planReview(reviewHandle) : undefined, onOld: reviewHandle ? () => { void query.refetch(); } : undefined }); }}>{adding ? t("cost.confirm", { names: adding.subjectName }) : keeping ? t("plan.keep") : t(plan.warnings.length ? "plan.yesAnyway" : "plan.yes")}</Yes>}
              {blocked && plan.desktop ? <Press look="main" disabled={query.isFetching} onClick={() => { void query.refetch(); }}>{t(query.isFetching ? "wait.looking" : "fit.retry")}</Press> : null}
              {blocked && needsRoom ? <Go to="/apps" className="mainlink">{t("plan.makeRoom")}</Go> : null}
              <Press look={blocked && !needsRoom && !plan.desktop ? "main" : "quiet"} onClick={leave}>{t(!blocked ? "plan.no" : asked ? "act.back" : "act.home")}</Press>
            </div>
            {blocked && plan.desktop ? <SetupReport issue={{ stage: "review", plan }} /> : null}
          </>
        );
      }}
    </Loaded>
  );
}

function Happens({ plan, wishes, onWishes }: { plan: PlanChangeResponse; wishes: Wish[]; onWishes: (wishes: Wish[]) => void }) {
  const download = downloadOf(plan.changes);
  return (
    <>
      <h2>{t("plan.happens")}</h2>
      <Dozen name="changes" className="changes" items={plan.changes} render={(one) => <li key={one.id}><Words name={one.subjectName} note={[sentence(one.sentence), one.lasting ? t("plan.lasting") : ""].filter(Boolean).join(" ")} /></li>} />
      {silentNoCopy(plan).map((one) => <Note key={one.id} tone="bad" icon="mind">{t("made.noCopy", { name: one.subjectName })}</Note>)}
      {plan.changes.map((one) => <Made key={one.id} change={one} asked={wishes.find((wish) => subjectOf(wish) === one.subjectId)} onWish={(wish) => { onWishes(wishes.map((old) => (subjectOf(old) === one.subjectId ? wish : old))); }} />)}
      {plan.desktop ? <PackageCosts plan={plan} /> : !download.complete || download.bytes ? <Facts facts={[[t("add.download"), download.complete ? size(download.bytes) : t("cost.unknown")]]} /> : null}
    </>
  );
}

/** Use the same pending room as the catalog preview until approval. */
function NewRoom({ id }: { id: string }) {
  const { data } = useApp(id);
  const app = data?.detail?.app;
  useScene(app ? { preview: roomSpec(app) } : {});
  return null;
}
