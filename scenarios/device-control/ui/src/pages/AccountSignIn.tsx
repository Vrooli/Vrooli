import { useEffect, useRef, useState, type FormEvent } from "react";
import { Mail } from "lucide-react";
import { requestCode, SignInError, verifyCode, type Challenge } from "../api/studioAccount";
import { Sheet } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const labels = strings.account;

export function AccountSignIn({
  close,
  signedIn,
}: {
  close: () => void;
  signedIn: (confirmed: boolean) => void;
}) {
  const { t } = useTranslation();
  // Keep one-time input out of mutation stores, URLs, local storage and logs.
  const email = useRef<HTMLInputElement>(null);
  const code = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController>();
  const [busy, setBusy] = useState(false);
  const [challenge, setChallenge] = useState<Challenge>();
  const [error, setError] = useState<SignInError["kind"]>();
  const [delay, setDelay] = useState(0);
  const expired = error === "expiredCode";
  const uncertain = error === "verifyFailed";
  useEffect(() => {
    if (delay === 0) return;
    const timer = window.setTimeout(() => setDelay((seconds) => Math.max(0, seconds - 1)), 1000);
    return () => window.clearTimeout(timer);
  }, [delay]);
  useEffect(() => () => pending.current?.abort(), []);
  useEffect(() => {
    if (uncertain) return;
    if (!challenge) {
      email.current?.focus();
      return;
    }
    code.current?.focus();
    const timer = window.setTimeout(
      () => setError("expiredCode"),
      Math.max(0, challenge.expires - Date.now()),
    );
    return () => window.clearTimeout(timer);
  }, [challenge, uncertain]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending.current || expired || uncertain || delay) return;
    const request = new AbortController();
    pending.current = request;
    setBusy(true);
    setError(undefined);
    try {
      if (!challenge && email.current) {
        const result = await requestCode(email.current.value.trim(), request.signal);
        if (!request.signal.aborted) setChallenge(result);
      } else if (challenge && code.current) {
        const input = code.current;
        const value = input.value;
        input.value = "";
        await verifyCode(challenge, value, request.signal);
        if (!request.signal.aborted) signedIn(true);
      }
    } catch (reason) {
      if (!request.signal.aborted) {
        if (reason instanceof SignInError && reason.kind === "connected") {
          signedIn(false);
          return;
        }
        if (reason instanceof SignInError && reason.retryAfter) setDelay(reason.retryAfter);
        setError(reason instanceof SignInError ? reason.kind : "sendFailed");
        code.current?.focus();
      }
    } finally {
      pending.current = undefined;
      setBusy(false);
    }
  }
  function reset() {
    setError(undefined);
    setChallenge(undefined);
  }
  return (
    <Sheet title={t(challenge ? labels.checkEmail : labels.signInTitle)} close={close}>
      <form className="stack" onSubmit={(event) => void submit(event)}>
        <p>{t(labels.signInHint)}</p>
        {challenge ? (
          <>
            <div className="item row">
              <Mail size={18} aria-hidden />
              <bdi>{challenge.email}</bdi>
            </div>
            {!expired && !uncertain && (
              <label className="field">
                {t(labels.code)}
                <input
                  ref={code}
                  dir="ltr"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  pattern="[0-9]{6}"
                  maxLength={6}
                  className="account-code"
                  required
                  readOnly={busy}
                />
              </label>
            )}
          </>
        ) : (
          <label className="field">
            {t(labels.email)}
            <input
              type="email"
              dir="ltr"
              autoComplete="email"
              ref={email}
              required
              readOnly={busy}
              maxLength={320}
            />
          </label>
        )}
        {error && (
          <p role="alert" className="failure">
            {t(labels[error])}
          </p>
        )}
        {delay > 0 && <small>{t(labels.retryDelay, { seconds: delay })}</small>}
        {!expired && !uncertain && (
          <button type="submit" className="primary" disabled={busy || delay > 0}>
            {t(busy ? labels.pending : challenge ? labels.verify : labels.send)}
          </button>
        )}
        {uncertain && (
          <button type="button" onClick={() => signedIn(false)}>
            {t(labels.reload)}
          </button>
        )}
        {challenge && !uncertain && (
          <button type="button" onClick={reset} disabled={busy}>
            {t(expired ? labels.newCode : labels.changeEmail)}
          </button>
        )}
      </form>
    </Sheet>
  );
}
