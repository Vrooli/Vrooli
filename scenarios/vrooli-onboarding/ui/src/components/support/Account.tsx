import type { WayBack } from "@vrooli/api-base/client/way-back";
import { SignInState, type StartSignInResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/support/support_pb";
import { useEffect, useState } from "react";
import { useMayChange } from "../../hooks/useLibrary";
import { useCopy } from "../../hooks/useCopy";
import { useAccount, useAccountWork, useSignIn } from "../../hooks/useSupport";
import { t } from "../../i18n";
import { go, useHere } from "../../lib/router";
import { isBrowserHere, isWebAddress, shortOf } from "../../lib/support";
import { plainMomentOf, sentence } from "../../lib/words";
import { Go, Press } from "../pieces/controls";
import { WayBackTo } from "../pieces/WayBack";
import { Facts, Loaded, Note, Title, Words } from "../pieces/words";

/** Where a person came from: a page of ours that needs the sign-in, or another app. */
function useReturn(): { way?: WayBack; path?: string } {
  const { way, from } = useHere();
  const [first] = useState(from);
  return way ? { way } : { path: first?.startsWith("/support") ? first : undefined };
}

/** One sign-in to vrooli.com for the whole computer. Nothing asks for it before something was paid. */
export function Account() {
  const [attempt, setAttempt] = useState<StartSignInResponse>();
  const query = useAccount();
  if (attempt) return <Attempt key={attempt.attemptId} attempt={attempt} onEnd={() => { setAttempt(undefined); }} />;
  return <Loaded query={query}>{({ signedIn, email, trouble }) => (signedIn ? <SignedIn email={email} trouble={trouble} /> : <SignedOut trouble={trouble} onStart={setAttempt} />)}</Loaded>;
}

function SignedIn({ email, trouble }: { email: string; trouble: string }) {
  const { busy, signOut } = useAccountWork();
  const mayChange = useMayChange();
  const { way, path } = useReturn();
  return (
    <>
      <Title sub={t("account.once")}>{t("account.in")}</Title>
      {trouble ? <Note tone="bad" icon="mind">{sentence(trouble)}</Note> : null}
      <Facts facts={[email && [t("account.as"), email]]} />
      <div className="acts">
        {way ? <WayBackTo way={way} className="mainlink">{t("act.back")}</WayBackTo> : path ? <Go to={path} className="mainlink">{t("account.goOn")}</Go> : null}
        <Press look="quiet" disabled={busy || !mayChange} onClick={() => { void signOut(); }}>{t("account.out")}</Press>
      </div>
    </>
  );
}

function SignedOut({ trouble, onStart }: { trouble: string; onStart: (attempt: StartSignInResponse) => void }) {
  const { busy, start } = useAccountWork();
  const mayChange = useMayChange();
  const { way, path } = useReturn();
  const begin = async (): Promise<void> => {
    const here = isBrowserHere();
    // A window may only be opened by the press itself, so it opens empty and gets its address later.
    const page = here ? window.open("", "_blank") : null;
    const attempt = await start(here);
    if (page && attempt && !attempt.code && isWebAddress(attempt.signInUrl)) {
      page.opener = null;
      page.location.replace(attempt.signInUrl);
    } else page?.close();
    if (attempt) onStart(attempt);
  };
  return (
    <>
      <Title sub={t("account.why")}>{t("account.title")}</Title>
      {trouble ? <Note tone="bad" icon="mind">{sentence(trouble)}</Note> : null}
      <Note icon="lock">{t("account.private")}</Note>
      <div className="acts">
        <Press look="main" disabled={busy || !mayChange} onClick={() => { void begin(); }}>{t("account.signIn")}</Press>
        {way ? <WayBackTo way={way} className="textbutton">{t("act.notNow")}</WayBackTo> : <Go to={path ?? "/rules"} className="textbutton">{t("act.notNow")}</Go>}
      </div>
    </>
  );
}

/** Waits for the answer on the website, with a code when that may be on another device. */
function Attempt({ attempt: { attemptId, code, signInUrl, expiresAt }, onEnd }: { attempt: StartSignInResponse; onEnd: () => void }) {
  const { data: state = SignInState.WAITING } = useSignIn(attemptId);
  const { signedIn } = useAccountWork();
  const { path } = useReturn();
  const copy = useCopy();
  const done = state === SignInState.DONE;
  useEffect(() => {
    if (!done) return;
    void signedIn().then(() => {
      onEnd();
      if (path) go(path, { replace: true });
    });
    // It is over once. The way back does not change while this is open.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [done]);

  if (state === SignInState.REFUSED || state === SignInState.EXPIRED) {
    return (
      <>
        <Title sub={t("account.asBefore")}>{t(state === SignInState.REFUSED ? "account.refused" : "account.expired")}</Title>
        <div className="acts"><Press look="main" onClick={onEnd}>{t("act.tryAgain")}</Press></div>
      </>
    );
  }
  const web = isWebAddress(signInUrl);
  return (
    <>
      <Title sub={t(code ? "account.codeHint" : "account.hereHint")}>{t(code ? "account.code" : "account.here")}</Title>
      {code ? <p className="bigcode">{code}</p> : null}
      {web ? (
        <div className="arow address">
          <Words name={<a className="textlink" href={signInUrl} target="_blank" rel="noreferrer">{shortOf(signInUrl)}</a>} />
          <Press small aria-label={t("copy.address")} onClick={() => { void copy(signInUrl); }}>{t("copy.act")}</Press>
        </div>
      ) : null}
      <ul className="steps" aria-live="polite">
        <li data-state="working"><i aria-hidden="true" /><b>{t(done ? "account.done" : "account.waits")}</b>{expiresAt && !done ? <p>{t("account.until", { moment: plainMomentOf(expiresAt) })}</p> : null}</li>
      </ul>
      <div className="acts"><Press look="quiet" onClick={onEnd}>{t("act.notNow")}</Press></div>
    </>
  );
}
