import { timestampFromDate, timestampMs } from "@bufbuild/protobuf/wkt";
import { AskState, type JoinInvitation, type JoinState, JoinState as State, type JoinUse, Level, type Nearby, type ReviewJoinResponse, type StartJoinResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useEffect, useRef, useState } from "react";
import { useAsked, useComputers, useComputerWork, useJoin, useNearby } from "../../hooks/useComputers";
import { useScene } from "../../hooks/usePicture";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import { levelWord, USES } from "../../lib/computers";
import { controllerName, parseInvitation } from "../../lib/invitations";
import { reason } from "../../lib/refusal";
import { go, useHere } from "../../lib/router";
import { plainMomentOf } from "../../lib/words";
import { ShapePicture } from "../house/Pictures";
import { Go, Press, Slot } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title, Words } from "../pieces/words";
import { Connect } from "./Connect";
import { ThreeWords } from "./Knock";
import { isRecord, isStrings } from "../../lib/values";

/** What the page with the words needs. They are said once, and survive a reload. */
interface Asked {
  words: string[];
  name: string;
  use: JoinUse;
  expiresAt?: number;
}

const isJoinRequest = (data: unknown): data is Asked =>
  isRecord(data) && isStrings(data.words) && typeof data.name === "string" &&
  (data.expiresAt === undefined || typeof data.expiresAt === "number") && USES.some(({ use }) => use === data.use);

const PREREQUISITE_REASONS = [/not running the signed release/i, /invitation is for vrooli/i, /bridge agent is not installed/i];

const expiredAt = (invitation?: JoinInvitation, review?: ReviewJoinResponse, at = Date.now()): boolean =>
  Boolean(invitation?.expiresAt && timestampMs(invitation.expiresAt) <= at) ||
  Boolean(review?.expiresAt && timestampMs(review.expiresAt) <= at);

/** Offers the guided managed bundle only when an install can address the refusal on this machine. */
const canConnectManaged = (invitation?: JoinInvitation, review?: ReviewJoinResponse, at = Date.now()): boolean => {
  if (!invitation || !review || review.ready || review.alreadyConnected || !review.controllerMatches) return false;
  if (expiredAt(invitation, review, at)) return false;
  return PREREQUISITE_REASONS.some((pattern) => pattern.test(review.reason));
};

/** This computer joins another one. The only time that the kind of computer is a question. */
export function Join() {
  const { data: local } = useComputers();
  const nearby = useNearby();
  const invitation = <InvitationJoin />;
  return (
    <>
      <Back to="/computers">{t("nav.computers")}</Back>
      {local && (!local.canDiscover || local.unavailable)
        ? <><Title sub={local.unavailable || t("join.invitationHint")}>{t("join.invitation")}</Title>{invitation}</>
        : <><Loaded query={nearby}>{(found) => (found[0] ? <Uses nearby={found} first={found[0]} /> : <Title sub={t("join.noneHint")}>{t("join.none")}</Title>)}</Loaded>{invitation}</>}
    </>
  );
}

/** The receiving app validates typed details from the issuing screen. It never runs command text. */
function InvitationJoin() {
  const [raw, setRaw] = useState("");
  const [invitation, setInvitation] = useState<JoinInvitation>();
  const [review, setReview] = useState<ReviewJoinResponse>();
  const [started, setStarted] = useState<StartJoinResponse>();
  const [problem, setProblem] = useState("");
  const [joinId, setJoinId] = useState("");
  const [now, setNow] = useState(() => Date.now());
  const request = useRef(0);
  const { off, during } = useComputerWork();
  const followed = useJoin(joinId);
  const state = followed.data?.state ?? started?.state;
  const waiting = state === State.WAITING;
  const lost = started && followed.error ? `${reason(followed.error)} ${t("join.lost")}` : "";
  const expires = Math.min(
    invitation?.expiresAt ? timestampMs(invitation.expiresAt) : Infinity,
    review?.expiresAt ? timestampMs(review.expiresAt) : Infinity,
  );
  useEffect(() => {
    if (started || !review || !Number.isFinite(expires) || expires <= now) return;
    const timer = window.setTimeout(() => setNow(Date.now()), Math.min(expires - Date.now(), 2_147_483_647));
    return () => window.clearTimeout(timer);
  }, [expires, now, review, started]);

  const clearChoice = () => {
    setReview(undefined);
    setStarted(undefined);
    setJoinId("");
    setProblem("");
  };
  const edit = (value: string) => {
    request.current++;
    setRaw(value);
    setInvitation(undefined);
    clearChoice();
  };
  // Edits invalidate replies already in flight. Rechecking after installing
  // Bridge leaves its progress visible until the new review has arrived.
  const reviewDetails = async (value: JoinInvitation, keepProgress = false): Promise<boolean> => {
    const token = ++request.current;
    if (!keepProgress) clearChoice();
    setInvitation(value);
    const answer = await during((api) => api.reviewJoin(value));
    if (token !== request.current || !answer) return false;
    setNow(Date.now());
    setReview(answer);
    return true;
  };
  const check = () => {
    const parsed = parseInvitation(raw);
    if (parsed.error || !parsed.invitation) {
      edit(raw);
      setProblem(parsed.error ?? t("join.notDetails"));
      return;
    }
    void reviewDetails(parsed.invitation);
  };
  const start = () => {
    if (!invitation || !review?.ready) return;
    const at = Date.now();
    if (expiredAt(invitation, review, at)) {
      setNow(at);
      return;
    }
    const token = ++request.current;
    void during((api) => api.startJoin(invitation)).then((answer) => {
      if (!answer) return;
      if (token !== request.current) {
        if (answer.state === State.WAITING && answer.joinId) void during((api) => api.cancelJoin(answer.joinId));
        return;
      }
      setStarted(answer);
      setJoinId(answer.joinId);
    });
  };
  const stop = () => { if (joinId) void during((api) => api.cancelJoin(joinId)); };
  const recheck = async (keepProgress = true): Promise<boolean> => {
    if (!invitation || expiredAt(invitation, review)) {
      clearChoice();
      setProblem(t("join.expiredReview"));
      return false;
    }
    return reviewDetails(invitation, keepProgress);
  };
  const restart = () => { void recheck(false); };
  const name = controllerName(invitation);
  const expired = expiredAt(invitation, review, now);
  return (
    <section className="invitation" aria-label={t("join.review")}>
      <h2>{t("join.details")}</h2>
      <p className="fine">{t("join.detailsHint")}</p>
      <label htmlFor="join-invitation-details"><span className="fine">{t("join.details")}</span></label>
      <textarea id="join-invitation-details" className="line" rows={5} value={raw} disabled={off || waiting} onChange={(event) => { edit(event.target.value); }} />
      {problem ? <Note tone="bad" icon="mind">{problem}</Note> : null}
      <div className="acts">
        <Press look="main" disabled={off || waiting || raw.trim() === ""} onClick={check}>{t("join.review")}</Press>
      </div>
      {review ? (
        <>
          <Facts facts={[
            [t("join.controller"), <bdi dir="ltr">{name}</bdi>],
            review.controllerFingerprint && [t("join.controllerIdentity"), review.controllerFingerprint],
            review.target && [t("join.target"), review.target],
            review.releaseVersion && [t("join.release"), review.releaseVersion],
            invitation?.limit ? [t("join.limit"), invitation.limit] : undefined,
            invitation && invitation.scopes.length > 0 ? [t("join.scopes"), invitation.scopes.join(", ")] : undefined,
            review.components.length > 0 ? [t("invite.components"), review.components.join(", ")] : undefined,
          ]} />
          {review.alreadyConnected ? <Note icon="mind">{t("join.already", { name })}</Note> : null}
          {!review.ready && !expired ? <Note tone="bad" icon="mind">{review.reason || t("join.unavailable")}</Note> : null}
          {!review.ready && invitation && canConnectManaged(invitation, review, now)
            ? <Connect invitation={invitation} onRecheck={recheck} /> : null}
          {!started && expired ? <Note tone="bad" icon="mind">{t("join.expiredReview")}</Note> : null}
          {review.ready && !started && !expired ? (
            <div className="acts"><Press look="main" disabled={off} onClick={start}>{t("join.start")}</Press></div>
          ) : null}
        </>
      ) : null}
      {started && lost ? (
        <>
          <Note tone="bad" icon="mind">{lost}</Note>
          <div className="acts"><Press look="main" disabled={off} onClick={restart}>{t("act.tryAgain")}</Press></div>
        </>
      ) : started ? (
        <JoinProgress state={state} started={started} detail={followed.data?.detail ?? ""} words={followed.data && followed.data.words.length > 0 ? followed.data.words : started.words}
          keyFingerprint={followed.data?.keyFingerprint || started.keyFingerprint} expiry={started.expiresAt ? plainMomentOf(started.expiresAt) : ""}
          name={name} off={off} onStop={stop} onAgain={restart} />
      ) : null}
    </section>
  );
}

function JoinProgress({ state, started, detail, words, keyFingerprint, expiry, name, off, onStop, onAgain }: {
  state?: JoinState; started: StartJoinResponse; detail: string; words: string[]; keyFingerprint: string; expiry: string; name: string; off: boolean; onStop: () => void; onAgain: () => void;
}) {
  if (state === State.APPROVED) return <><Title>{t("join.in")}</Title><Note>{t("join.connected", { name })}</Note><div className="acts"><Go to="/computers" className="mainlink">{t("computers.see")}</Go></div></>;
  if (state === State.REFUSED) return <><Note tone="bad" icon="mind">{detail || t("join.refused")}</Note><div className="acts"><Press look="main" disabled={off} onClick={onAgain}>{t("act.tryAgain")}</Press></div></>;
  if (state === State.EXPIRED) return <><Note tone="bad" icon="mind">{detail || t("join.expired")}</Note><div className="acts"><Press look="main" disabled={off} onClick={onAgain}>{t("act.tryAgain")}</Press></div></>;
  if (state === State.CANCELLED) return <><Note>{detail || t("join.stopped")}</Note><div className="acts"><Press look="main" disabled={off} onClick={onAgain}>{t("act.tryAgain")}</Press></div></>;
  if (state === State.FAILED) return <><Note tone="bad" icon="mind">{detail || t("join.failed")}</Note><JoinSteps /><div className="acts"><Press look="main" disabled={off} onClick={onAgain}>{t("act.tryAgain")}</Press></div></>;
  return (
    <>
      <Title sub={t("join.check")}>{t("join.sayYes", { name })}</Title>
      <ThreeWords words={words} />
      <Facts facts={[
        started.requestId && [t("knock.request"), started.requestId],
        keyFingerprint && [t("knock.fingerprint"), keyFingerprint],
        expiry && [t("join.untilLabel"), expiry],
      ]} />
      <Note>{t("join.waits")}</Note>
      <div className="acts"><Press look="quiet" disabled={off} onClick={onStop}>{t("join.stop")}</Press></div>
    </>
  );
}

/** Safe next steps after a failed join. They name places they already know, never a new destination. */
function JoinSteps() {
  return (
    <section className="fine" aria-label={t("join.stepsTitle")}>
      <p><b>{t("join.stepsTitle")}</b></p>
      <ul>
        <li>{t("join.stepsNetwork")}</li>
        <li>{t("join.stepsEndpoint")}</li>
        <li>{t("join.stepsRelease")}</li>
        <li>{t("join.stepsRetry")}</li>
      </ul>
    </section>
  );
}

function Uses({ nearby, first }: { nearby: Nearby[]; first: Nearby }) {
  const [id, setId] = useState(first.id);
  const [use, setUse] = useState<(typeof USES)[number]>();
  const { off, during } = useComputerWork();
  const { shown } = useWorld();
  const { name } = nearby.find((one) => one.id === id) ?? first;
  useScene({ house: { shape: use?.shape ?? "door", rooms: [] }, closed: true });
  const ask = (chosen: JoinUse): void => {
    void during((api) => api.askToJoin(id, chosen)).then((asked) => {
      if (asked) go(`/computers/join/${encodeURIComponent(asked.askId)}`, {
        data: { words: asked.words, name, use: chosen, expiresAt: asked.expiresAt ? timestampMs(asked.expiresAt) : undefined } satisfies Asked,
      });
    });
  };
  return (
    <>
      <Title long={nearby.length > 1} sub={t("join.what")}>
        {nearby.length > 1 ? <><Slot question={t("join.which")} value={id} options={nearby.map((one) => ({ id: one.id, name: one.name }))} onChoose={setId} /> {t("join.isNearby")}</> : t("join.near", { name })}
      </Title>
      <p className="fine">{t("join.full", { name })}</p>
      <ul className="list">
        {USES.map((one) => (
          <li key={one.use}>
            <button type="button" className="row" disabled={off} onPointerEnter={() => { setUse(one); }} onFocus={() => { setUse(one); }} onClick={() => { ask(one.use); }}>
              <ShapePicture shape={one.shape} world={shown} /><Words name={t(one.name, { name })} note={t(one.note, { name })} />
            </button>
          </li>
        ))}
      </ul>
    </>
  );
}

/** Three words here, the same three there, and a yes at the other computer. */
export function JoinWords({ id }: { id: string }) {
  const { data } = useHere();
  const asked = isJoinRequest(data) ? data : undefined;
  const name = asked?.name ?? t("join.theOther");
  useScene({ house: { shape: USES.find((one) => one.use === asked?.use)?.shape ?? "door", rooms: [] }, closed: true });
  return (
    <>
      <Back to="/computers/join">{t("act.back")}</Back>
      <Loaded query={useAsked(id)}>
        {({ state, level }) => {
          if (state === AskState.YES) return <><Title sub={level === Level.ANYTHING ? t("join.fullNow", { name }) : t("join.mayNow", { name, level: levelWord(level) })}>{t("join.in")}</Title><div className="acts"><Go to="/computers" className="mainlink">{t("computers.see")}</Go></div></>;
          if (state !== AskState.WAITING) return <><Title>{t(state === AskState.NO ? "join.no" : "join.late", { name })}</Title><div className="acts"><Go to="/computers/join" className="mainlink">{t("act.tryAgain")}</Go></div></>;
          const late = asked?.expiresAt !== undefined && asked.expiresAt <= Date.now();
          return <>
            <Title sub={asked ? t("join.check") : undefined}>{t("join.sayYes", { name })}</Title>
            {asked ? <ThreeWords words={asked.words} /> : null}
            {late ? <Note tone="bad" icon="mind">{t("join.late", { name })}</Note>
              : asked?.expiresAt !== undefined ? <p className="fine">{t("join.until", { moment: plainMomentOf(timestampFromDate(new Date(asked.expiresAt))) })}</p> : null}
            <Note>{t("join.waits")}</Note>
          </>;
        }}
      </Loaded>
    </>
  );
}
