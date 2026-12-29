import { AskState, type ComputerCard, Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { type ReactNode, useState } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { useAsked, useComputers, useComputerWork, useLimit, useWaiting } from "../../hooks/useComputers";
import { useKept } from "../../hooks/useKept";
import { useOverview } from "../../hooks/useLibrary";
import { useQuestions } from "../../hooks/useQuestions";
import { useNotice } from "../../hooks/useNotice";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isAsleep, isHereCard, isLimited, LEVELS, levelWord, scopeOf } from "../../lib/computers";
import { go } from "../../lib/router";
import { atMoment, momentOf, plainMomentOf, sentence, size } from "../../lib/words";
import { Go, Press, Slot } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { Back, Facts, Loaded, Note, Title, Words } from "../pieces/words";
import { Questions } from "./Questions";

/** What concerns a whole computer: what it is, what you may do there, what it costs, and the way out. */
export function AboutComputer({ id: named }: { /** Nothing: the one whose house we are in. */ id?: string }) {
  const { target: there } = useApi();
  const id = named ?? there;
  // Its own house, when we are there. From anywhere else, the street it stands in.
  useScene(there === id ? {} : { view: { at: "street" } });
  return (
    <>
      <Back to="/computers">{t("nav.computers")}</Back>
      <Loaded query={useComputers()}>
        {({ computers }) => {
          const card = computers.find((one) => one.target === id);
          return card ? <About card={card} /> : <Title>{t("computers.unknown")}</Title>;
        }}
      </Loaded>
    </>
  );
}

function About({ card }: { card: ComputerCard }) {
  const { target, name, os, vrooli, rental, level, hasHouse, appCount, lastHeardAt } = card;
  const here = isHereCard(card);
  // Only the computer itself says how much it has, and only while we are there.
  const { target: there } = useApi();
  const { data: overview } = useOverview();
  const memory = there === target ? overview?.memory?.totalBytes : undefined;
  // An answer comes first: nothing lies over it, and no other button is as loud.
  const asks = Boolean(useQuestions(card).data?.length);
  const joined = here || level !== Level.UNSPECIFIED;
  return (
    <>
      <Title sub={here ? sentence(t("computers.here")) : isAsleep(card) ? t(lastHeardAt ? "computers.asleepSinceLong" : "computers.awayLong", { moment: lastHeardAt ? plainMomentOf(lastHeardAt) : "" }) : undefined}>{name}.</Title>
      <Questions card={card} />
      <Facts
        facts={[
          os && [t("computers.system"), os],
          memory ? [t("computers.memory"), size(memory)] : undefined,
          vrooli && [t("computers.vrooli"), vrooli],
          appCount !== undefined && [t("nav.apps"), String(appCount)],
          !here && (!rental || isLimited(card)) && [t("computers.youMay"), joined && !card.limitedThere ? <MayDo key="may" card={card} /> : levelWord(level)],
          !here && joined && [t("computers.scope"), scopeOf(level)],
          rental?.costSoFar && [t("computers.soFar"), rental.costPerHour ? t("computers.soFarAt", { sum: rental.costSoFar, cost: rental.costPerHour }) : rental.costSoFar],
          rental?.switchesOffAt && [t("computers.switchesOff"), momentOf(rental.switchesOffAt)],
        ]}
      />
      {rental?.stillCostsWhenOff ? <Note icon="mind">{t("computers.stillCosts")}</Note> : null}
      {here ? null : <Waits target={target} name={name} />}
      <div className="list">
        {isLimited(card) && !card.limitedThere ? <Lift card={card} /> : null}
        {isLimited(card) && card.limitedThere && !isAsleep(card) ? <MoreLevel card={card} /> : null}
        {card.canRestart ? <Restart card={card} /> : null}
        {rental ? <GiveBack card={card} /> : here || !joined ? null : <Forget card={card} />}
      </div>
      {hasHouse ? (
        <div className="acts">
          <Go to="/" target={target} className={asks ? "chiplink" : "mainlink"}>{t(here ? "needs.home" : "computers.open")}</Go>
          {here || level === Level.ANYTHING ? <Go to="/world" target={target} className="chiplink">{t("computers.look")}</Go> : null}
        </div>
      ) : null}
    </>
  );
}

/** What was asked while it slept, in the order it will be done. */
function Waits({ target, name }: { target: string; name: string }) {
  const { data: waiting = [] } = useWaiting(target);
  const { off, during } = useComputerWork();
  if (!waiting.length) return null;
  return (
    <>
      <h2>{t("waits.title", { name })}</h2>
      <Dozen name="waiting" className="list tight" items={waiting} render={(one) => (
        <li key={one.id} className="row">
          <Words name={sentence(one.sentence)} note={one.trouble ? sentence(one.trouble) : one.dropped ? t("waits.dropped") : [one.queuedAt ? t("waits.since", { moment: atMoment(one.queuedAt) }) : "", one.droppedAt ? t("waits.until", { moment: plainMomentOf(one.droppedAt) }) : ""].filter(Boolean).join(" ")} />
          <Press small disabled={off} aria-label={t("waits.cancelNamed", { what: one.sentence })} onClick={() => { void during((api) => api.cancel(one.id)); }}>{t(one.dropped || one.trouble ? "act.clear" : "waits.cancel")}</Press>
        </li>
      )} />
    </>
  );
}

/** One thing that touches a whole computer. The second press carries its name. */
function Twice({ name, note, side, sure, yes, off, onYes }: { name: string; note: string; side?: string; sure: string; yes: string; off: boolean; onYes: () => void }) {
  const [asked, setAsked] = useState(false);
  return (
    <div className="twice" role="group" aria-label={name}>
      <button type="button" className="row" disabled={off} aria-expanded={asked} onClick={() => { setAsked(!asked); }}><Words name={name} note={note} />{side ? <span className="side">{side}</span> : null}</button>
      {asked ? <><Note icon="mind">{sure}</Note><div className="acts"><Press small disabled={off} onClick={onYes}>{yes}</Press><Press small look="main" onClick={() => { setAsked(false); }}>{t("act.leaveIt")}</Press></div></> : null}
    </div>
  );
}

function Restart({ card: { target, name } }: { card: ComputerCard }) {
  const { off, during } = useComputerWork();
  const say = useNotice();
  return <Twice name={t("restart.name")} note={t("restart.note")} sure={t("restart.sure", { name })} yes={t("restart.yes", { name })} off={off} onYes={() => { void during(async (api) => { await api.restart(target, name); say({ text: t("restart.done", { name }) }); go("/computers", { target: LOCAL }); }); }} />;
}

function Forget({ card: { target, name } }: { card: ComputerCard }) {
  const { off, during } = useComputerWork();
  const say = useNotice();
  return <Twice name={t("forget.name")} note={t("forget.note")} sure={t("forget.sure", { name })} yes={t("forget.yes", { name })} off={off} onYes={() => { void during(async (api) => { await api.forget(target, name); say({ text: t("forget.done", { name }) }); go("/computers", { target: LOCAL }); }); }} />;
}

function GiveBack({ card: { target, name } }: { card: ComputerCard }) {
  const { off, during } = useComputerWork();
  return <Twice name={t("giveBack.name")} note={t("giveBack.note")} side={t("giveBack.side")} sure={t("giveBack.sure", { name })} yes={t("giveBack.yes", { name })} off={off} onYes={() => { void during((api) => api.giveBack(target, name)).then((answer) => { if (answer) go(`/computers/${encodeURIComponent(target)}/gone`, { target: LOCAL }); }); }} />;
}

/** Everything, unless you set a limit here yourself. */
function MayDo({ card }: { card: ComputerCard }) {
  const { off, set } = useLimit(card);
  return <Slot row question={t("limit.question", { name: card.name })} value={String(card.level)} disabled={off} options={LEVELS.map((one) => ({ id: String(one.level), name: t(one.name), hint: t(one.hint) }))} onChoose={(id) => { set(Number(id)); }} />;
}

function Lift({ card }: { card: ComputerCard }) {
  const { off, set } = useLimit(card);
  return <button type="button" className="row" disabled={off} onClick={() => { set(Level.ANYTHING); }}><Words name={t("limit.lift")} note={t("limit.liftNote")} /></button>;
}

/** A person set the limit at that computer itself, so somebody there has to say yes. */
function MoreLevel({ card: { target, name, level } }: { card: ComputerCard }): ReactNode {
  const [askId, setAskId] = useKept(`ask ${target}`, "");
  const { off, during } = useComputerWork();
  const { data } = useAsked(askId);
  const higher = LEVELS.filter((one) => one.level > level);
  const said = !askId ? t("moreLevel.note", { name }) : data?.state === AskState.YES ? t("moreLevel.yes") : data?.state === AskState.NO ? t("join.no", { name }) : data?.state === AskState.EXPIRED ? t("join.late", { name }) : t("moreLevel.waits", { name });
  return (
    <div className="row">
      <Words name={t("moreLevel.name")} note={said} />
      <Slot row question={t("moreLevel.question", { name })} value="" shown={t("act.choose")} disabled={off || (askId !== "" && data?.state === AskState.WAITING)} options={higher.map((one) => ({ id: String(one.level), name: t(one.name) }))}
        onChoose={(id) => { void during((api) => api.askForMore(target, Number(id))).then((asked) => { if (asked) setAskId(asked); }); }} />
    </div>
  );
}
