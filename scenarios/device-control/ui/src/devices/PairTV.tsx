import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { AlertCircle } from "lucide-react";
import { cancelPairing, completePairing, startPairing } from "../api/deviceControl";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type Phase =
  | "cancelled"
  | "idle"
  | "starting"
  | "waiting"
  | "sending"
  | "closing"
  | "failed"
  | "uncertain"
  | "paired";
type Attempt = { id?: string; finishing?: boolean };

export function PairTV({
  device,
  done,
  onPairing,
}: {
  device: string;
  done: () => void;
  onPairing?: (id: string) => void;
}) {
  const { t } = useTranslation();
  const hint = useId();
  const [phase, setPhase] = useState<Phase>("idle");
  const [ready, setReady] = useState(false);
  const attempt = useRef<Attempt>();
  const pin = useRef<HTMLInputElement>(null);
  const start = useRef<HTMLButtonElement>(null);

  // Keep the PIN in the form only. The one-use challenge must not survive a
  // closed sheet, a new discovery or a restored page from browser history.
  useEffect(() => {
    function retire() {
      const active = attempt.current;
      if (active) onPairing?.("");
      attempt.current = undefined;
      if (pin.current) pin.current.value = "";
      if (active?.id && !active.finishing) void cancelPairing(device, active.id).catch(() => undefined);
    }
    function suspend() {
      retire();
      setReady(false);
      setPhase("idle");
    }
    window.addEventListener("pagehide", suspend);
    return () => {
      window.removeEventListener("pagehide", suspend);
      retire();
    };
  }, [device, onPairing]);
  useEffect(() => {
    if (phase === "waiting") pin.current?.focus();
    if (phase === "failed" || phase === "uncertain" || phase === "cancelled") start.current?.focus();
  }, [phase]);

  async function begin() {
    if (attempt.current) return;
    onPairing?.(device);
    const active: Attempt = {};
    attempt.current = active;
    setReady(false);
    setPhase("starting");
    try {
      const result = await startPairing(device);
      const id = result.pairing_id;
      if (!result.pairing_started || !id) throw new Error();
      if (attempt.current !== active) {
        // The user may have dismissed the chooser during the network request.
        await cancelPairing(device, id);
        return;
      }
      active.id = id;
      setPhase("waiting");
    } catch {
      if (attempt.current !== active) return;
      attempt.current = undefined;
      onPairing?.("");
      setPhase("failed");
    }
  }

  async function end(active: Attempt, next: "cancelled" | "failed") {
    if (!active.id) return;
    active.finishing = true;
    if (pin.current) pin.current.value = "";
    setReady(false);
    setPhase("closing");
    const closed = await cancelPairing(device, active.id).then(
      () => true,
      () => false,
    );
    if (attempt.current !== active) return;
    attempt.current = undefined;
    onPairing?.("");
    setPhase(closed ? next : "uncertain");
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const field = pin.current;
    const active = attempt.current;
    if (!active?.id || active.finishing || !field || !/^[A-F0-9]{6}$/.test(field.value)) return;
    active.finishing = true;
    setPhase("sending");
    const response = completePairing(device, active.id, field.value);
    field.value = "";
    setReady(false);
    try {
      const result = await response;
      if (!result.paired) throw new Error();
    } catch {
      // Wrong or interrupted attempts cannot safely reuse the same challenge.
      if (attempt.current === active) await end(active, "failed");
      else await cancelPairing(device, active.id).catch(() => undefined);
      return;
    }
    if (attempt.current !== active) return;
    attempt.current = undefined;
    onPairing?.("");
    setPhase("paired");
    done();
  }

  if (phase === "paired") return null;
  if (phase === "waiting" || phase === "sending") {
    return (
      <form
        className="stack"
        data-testid={selectors.pages.pairDialog}
        onSubmit={(event) => void submit(event)}
      >
        <p id={hint}>{t(strings.connect.pairingStarted)}</p>
        <label className="field">
          {t(strings.connect.code)}
          <input
            ref={pin}
            aria-describedby={hint}
            className="tv-pin"
            disabled={phase === "sending"}
            data-testid={selectors.pages.pairPin}
            type="password"
            autoComplete="one-time-code"
            autoCapitalize="characters"
            inputMode="text"
            maxLength={6}
            dir="ltr"
            spellCheck={false}
            onChange={(event) => {
              const field = event.currentTarget;
              field.value = field.value.replace(/[^0-9a-f]/gi, "").toUpperCase();
              setReady(field.value.length === 6);
            }}
          />
        </label>
        <div className="row">
          <button disabled={!ready || phase === "sending"} className="primary grow">
            {t(phase === "sending" ? strings.common.loading : strings.connect.pair)}
          </button>
          <button
            type="button"
            disabled={phase === "sending"}
            onClick={() => {
              const active = attempt.current;
              if (active && !active.finishing) void end(active, "cancelled");
            }}
          >
            {t(strings.common.cancel)}
          </button>
        </div>
      </form>
    );
  }
  return (
    <div className="stack tight">
      {(phase === "failed" || phase === "uncertain") && (
        <div role="alert" className="failure row">
          <AlertCircle size={18} aria-hidden />
          <span>
            {t(phase === "failed" ? strings.connect.pairingFailed : strings.connect.cancelUnconfirmed)}
          </span>
        </div>
      )}
      <button
        ref={start}
        className="primary"
        disabled={phase === "starting" || phase === "closing"}
        onClick={() => void begin()}
      >
        {t(
          phase === "starting"
            ? strings.connect.pairingStarting
            : phase === "closing"
              ? strings.common.loading
              : strings.connect.pairTV,
        )}
      </button>
    </div>
  );
}
