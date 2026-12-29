import { SetupReport } from "../pieces/SetupReport";
import { type Change } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import type { GetSetupResponse, Piece, Want } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useState } from "react";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useScene } from "../../hooks/usePicture";
import { useOpenApp } from "../../hooks/useOpenApp";
import { useReading } from "../../hooks/useReading";
import { useSetup, useSetupPlan, useWants } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { downloadOf, usesExistingData } from "../../lib/plan";
import { go, useHere } from "../../lib/router";
import { and, sentence, size } from "../../lib/words";
import { PackageCosts } from "../change/PackageCosts";
import { ChangedMeanwhile, Yes } from "../change/Yes";
import { Act, Go, Press, Slot } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { sentencesOf } from "../../lib/paragraph";
import { Marked, Pieces, Told } from "../pieces/Paragraph";
import { Awaiting, Back, Loaded, Note, Title, Words } from "../pieces/words";
import { isRecord, isStrings } from "../../lib/values";
import { houseOf } from "../../lib/house";

/** The rule that what was picked answers. The title says it in its own words. */
const STAYS_ON = "stays-on";

/** The paragraph in two: what the first day asks about, and what stays as it is. */
function firstDay({ paragraph, rules, moreRules }: GetSetupResponse): { asked: Piece[][]; rest: Piece[][] } {
  const first = [...rules, ...moreRules].filter((rule) => rule.firstDay || rule.id === STAYS_ON);
  // A rule nobody can change has no mark. Its own words stand in the sentence.
  const about = (pieces: Piece[]): string | undefined => first.find(({ id, label }) => pieces.some(({ piece }) => piece.case === "ruleId" ? piece.value === id : label && piece.value?.includes(label)))?.id;
  const all = sentencesOf(paragraph).map((pieces) => ({ pieces, id: about(pieces) })).filter(({ id }) => id !== STAYS_ON);
  return { asked: all.filter(({ id }) => id).map(({ pieces }) => pieces), rest: all.filter(({ id }) => !id).map(({ pieces }) => pieces) };
}

/** The whole setup as one paragraph and one yes. Nothing is changed before that yes. */
export function FirstPlan() {
  const { data } = useHere();
  const ids = isRecord(data) && isStrings(data.wants) ? data.wants : [];
  const wants = useWants();
  const setup = useSetup();
  if (!ids.length) return <><Title sub={t("want.none")}>{t("firstPlan.nothing")}</Title><div className="acts"><Go to="/welcome/want" className="mainlink">{t("look.choose")}</Go></div></>;
  return <Loaded query={wants}>{(all) => {
    const picked = all.filter((want) => ids.includes(want.id));
    const lost = picked.filter((want) => !want.available);
    if (picked.length !== ids.length || lost.length) return (
      <>
        <Title>{t("firstPlan.unavailable")}</Title>
        {lost.map((want) => <Note key={want.id} icon="mind">{want.sentence}. {sentence(want.whyNot) || t("want.unavailable")}</Note>)}
        <div className="acts"><Go to="/welcome/want" className="mainlink">{t("look.task")}</Go></div>
      </>
    );
    return <Loaded query={setup}>{(now) => <OneParagraph setup={now} picked={picked} />}</Loaded>;
  }}</Loaded>;
}

function downloadNote(changes: Change[]): string {
  if (!changes.length) return t("firstPlan.already");
  const { bytes, complete } = downloadOf(changes);
  if (!complete) return bytes ? t("firstPlan.partialDownload", { size: size(bytes) }) : t("firstPlan.unknownDownload");
  return bytes ? t("firstPlan.download", { size: size(bytes) }) : t("firstPlan.noDownload");
}

function OneParagraph({ setup, picked }: { setup: GetSetupResponse; picked: Want[] }) {
  const api = useApi();
  const [rules, setRules] = useState<Record<string, string>>({});
  const wants = picked.map((want) => want.id);
  const query = useSetupPlan(wants, rules);
  const { approve, busy, mayChange } = useChange();
  const { opening, open, desktop } = useOpenApp();
  const plan = query.data;
  const reading = useReading(plan);
  useScene({ house: houseOf(picked) });
  const names = picked.map((want) => want.appName);
  const awake = picked.filter((want) => want.needsToStayOn).map((want) => want.appName);
  const { asked, rest } = firstDay(setup);
  // A plan buys and rents nothing. Only a coding agent that can work here may add to a bill later.
  const free = !setup.helpers.some((helper) => helper.costsExtra && !helper.missing);
  const change = (id: string, value: string): void => { setRules({ ...rules, [id]: value }); };
  if (query.error) return <><Back to="/welcome/want">{t("cost.choose")}</Back><Awaiting query={query} /></>;
  if (plan?.desktop) {
    const blocked = plan.blockers.length > 0;
    const installed = !blocked && plan.changes.length === 0;
    return (
      <>
        <Back to="/welcome/want">{t(blocked ? "act.back" : "cost.choose")}</Back>
        <Title>{t(blocked ? "cost.blocked" : installed ? "cost.ready" : "cost.add", { names: and(names) })}</Title>
        <ChangedMeanwhile reading={reading} />
        {plan.blockers.map((line) => <Note key={line} icon="mind" tone="bad">{sentence(line)}</Note>)}
        {plan.warnings.map((line) => <Note key={line} icon="mind">{sentence(line)}</Note>)}
        {plan.changes.filter((one) => one.lasting || usesExistingData(one)).map((one) => (
          <Note key={one.id} icon="mind">{sentence(one.sentence)}</Note>
        ))}
        <PackageCosts plan={plan} />
        {!blocked && !installed && !plan.changes.some((one) => one.space.length) ? <Note>{t("cost.onDemand")}</Note> : null}
        <div className="acts">
          {!blocked && !installed ? (
            <Yes reading={reading} look="main" big disabled={busy || !mayChange || query.isFetching} onPress={() => {
              void approve(plan, [], t("firstPlan.done"), { watch: true, data: { moving: true },
                again: () => api.setup.plan(wants, rules), onOld: () => { void query.refetch(); } });
            }}>{t("cost.confirm", { names: and(names) })}</Yes>
          ) : null}
          {installed && !desktop ? <Note icon="mind">{t("open.desktop")}</Note> : null}
          {installed && desktop ? picked.map(({ appId, appName }) => (
            <Act key={appId} look="main" disabled={opening} onPress={() => { void open({ id: appId, name: appName }, true); }}>
              {t("open.named", { name: appName })}
            </Act>
          )) : null}
          {blocked ? <>
            <Press look="main" disabled={query.isFetching} onClick={() => { void query.refetch(); }}>{t(query.isFetching ? "wait.looking" : "fit.retry")}</Press>
            <Go to="/welcome/want" className="textbutton">{t("cost.choose")}</Go>
          </> : null}
        </div>
        {blocked ? <SetupReport issue={{ stage: "review", plan }} /> : null}
      </>
    );
  }
  return (
    <>
      <Back to="/welcome/want">{t("act.back")}</Back>
      <Title long>
        {t("firstPlan.moveIn", { count: names.length, names: and(names) })}{" "}
        {awake.length ? <>{t("firstPlan.vrooli")}{" "}<span className="keep"><StaysOn names={awake} />.</span></> : t("firstPlan.rests")}
        {asked.map((pieces, at) => <span key={at}>{" "}<Pieces pieces={pieces} rules={setup.rules}>{(rule) => <Marked rule={rule} value={rules[rule.id]} onChoose={(value) => { change(rule.id, value); }} />}</Pieces></span>)}
      </Title>
      <ChangedMeanwhile reading={reading} />
      {plan?.blockers.map((line) => <Note key={line} tone="bad" icon="mind">{sentence(line)}</Note>)}
      {plan?.warnings.map((line) => <Note key={line} icon="mind">{sentence(line)}</Note>)}
      {plan && !plan.blockers.length ? <Note>{downloadNote(plan.changes)}{plan.changes.length && free ? ` ${t("firstPlan.free")}` : ""}</Note> : null}
      {plan ? null : <Loaded query={query} inside>{() => null}</Loaded>}
      <div className="acts">
        <Yes reading={reading} look="main" big disabled={busy || !mayChange || query.isFetching || !plan?.changes.length || plan.blockers.length > 0} onPress={() => {
          if (plan) void approve(plan, [], t("firstPlan.done"), { watch: true, data: { moving: true }, again: () => api.setup.plan(wants, rules), onOld: () => { void query.refetch(); } });
        }}>{t("firstPlan.yes")}</Yes>
      </div>
      <details className="more">
        <summary>{t("firstPlan.whatChanges")}</summary>
        {plan?.changes.length ? <Dozen name="first changes" className="changes" items={plan.changes} render={(one) => <li key={one.id}><Words name={one.subjectName} note={sentence(one.sentence)} /></li>} /> : null}
        {rest.length ? <p className="fine">{t("firstPlan.asItIs")}{rest.map((pieces, at) => <span key={at}>{" "}<Pieces pieces={pieces} rules={setup.rules}>{(rule) => <Told>{rule.label}</Told>}</Pieces></span>)}</p> : null}
      </details>
    </>
  );
}

/** What was picked decides this, so the mark says which app it is for, and leads back to the choice. */
function StaysOn({ names }: { names: string[] }) {
  return (
    <Slot
      question={t("firstPlan.staysOnAsk")}
      value="on"
      shown={t("firstPlan.staysOn")}
      options={[
        { id: "on", name: t("firstPlan.staysOnName"), hint: t("firstPlan.staysOnNote", { count: names.length, names: and(names) }) },
        { id: "off", name: t("firstPlan.sleeps"), hint: t("firstPlan.sleepsNote", { names: and(names) }) },
      ]}
      onChoose={(id) => { if (id === "off") go("/welcome/want"); }}
    />
  );
}
