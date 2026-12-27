import { LiftKind, type PlanChangeResponse, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useMemo } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { packWishes, subjectOf, unpackWishes, wishesIn } from "../../api/wishes";
import { type AskedFor, useChange } from "../../hooks/useChange";
import { useOverview, usePlan } from "../../hooks/useLibrary";
import { useReading } from "../../hooks/useReading";
import { t } from "../../i18n";
import { downloadOf, silentNoCopy } from "../../lib/plan";
import { go, goBack, useHere } from "../../lib/router";
import { sentence, size } from "../../lib/words";
import { Go, Press } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { Facts, Loaded, Note, Title, Words } from "../pieces/words";
import { Allow } from "./Allow";
import { Made } from "./Made";
import { ChangedMeanwhile, Yes } from "./Yes";

/**
 * What will happen, what it costs, and one yes. Shown when something is lost or in the way, and when an app or
 * an agent sends a person here with its wishes in the address. The plan is always a new one from the library.
 */
export function PlanScreen() {
  const { data, wishes: address } = useHere();
  const asked = data as AskedFor | undefined;
  const wishes = useMemo(() => (asked ? unpackWishes(asked.wishes) : wishesIn(address ?? "")), [asked, address]);
  const query = usePlan(wishes);
  const reading = useReading(query.data);
  const { approve, busy, mayChange } = useChange();
  const { target } = useApi();
  const { data: overview } = useOverview();
  if (!wishes.length) {
    return (
      <>
        <Title sub={t(address ? "plan.badLinkHint" : "plan.nothingHint")}>{t(address ? "plan.badLink" : "plan.nothing")}</Title>
        <div className="acts"><Go to="/" className="mainlink">{t("act.home")}</Go></div>
      </>
    );
  }
  const done = asked?.done ?? t("done.changed");
  const askInstead = (other: Wish[]): void => { go("/plan", { data: { wishes: packWishes(other), done } satisfies AskedFor, replace: true, quiet: true }); };
  // Who came by a link has no page of ours to go back to.
  const leave = asked ? goBack : () => { go("/"); };
  const there = target === LOCAL ? undefined : overview?.computer?.name;
  const title = (blocked: boolean): string => t(blocked ? (there ? "plan.blockedOn" : "plan.blocked") : there ? "plan.titleOn" : "plan.title", { name: there });
  return (
    <Loaded query={query}>
      {(plan) => {
        const blocked = plan.blockers.length > 0;
        const needsRoom = plan.lifts.some((lift) => lift.kind === LiftKind.WITHOUT_COPY);
        return (
          <>
            <Title sub={asked?.moved ? t("plan.changedMeanwhile") : asked ? undefined : t("plan.sentHere")}>{title(blocked)}</Title>
            <ChangedMeanwhile reading={reading} />
            {plan.blockers.map((line) => <Note key={line} tone="bad" icon="mind">{sentence(line)}</Note>)}
            {plan.lifts.map((lift) => <Allow key={`${lift.appId} ${lift.kind}`} lift={lift} wishes={wishes} onAllow={askInstead} />)}
            {plan.warnings.map((line) => <Note key={line} icon="mind">{sentence(line)}</Note>)}
            {blocked ? null : <Happens plan={plan} wishes={wishes} onWishes={askInstead} />}
            <div className="acts stick">
              {blocked ? null : <Yes reading={reading} look="main" disabled={busy || !mayChange} onPress={() => { void approve(plan, wishes, done, { watch: true }); }}>{t(plan.warnings.length ? "plan.yesAnyway" : "plan.yes")}</Yes>}
              {blocked && needsRoom ? <Go to="/apps" className="mainlink">{t("plan.makeRoom")}</Go> : null}
              <Press look={blocked && !needsRoom ? "main" : "quiet"} onClick={leave}>{t(!blocked ? "plan.no" : asked ? "act.back" : "act.home")}</Press>
            </div>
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
      {download ? <Facts facts={[[t("add.download"), size(download)]]} /> : null}
    </>
  );
}
