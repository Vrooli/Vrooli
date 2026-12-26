import { useId, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { KeyRound, X } from "lucide-react";
import { pairWireless } from "../../api/deviceControl";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { StatusGlyph } from "./StatusGlyph";
import "./status.css";

// Android's native wireless debugging needs a one-time pairing before this
// computer may connect without a cable. This card carries that step in the UI:
// the person opens the pairing screen on the phone, types the six-digit code,
// and Device Control pairs and adopts the phone — no adb or address required.
export function WirelessPairing({
  onPaired,
  onDismiss,
  defaultOpen = false,
}: {
  onPaired?: () => void;
  onDismiss?: () => void;
  defaultOpen?: boolean;
}) {
  const { t } = useTranslation();
  const { pair } = strings;
  const [open, setOpen] = useState(defaultOpen);
  const [code, setCode] = useState("");
  const inputId = "pair-" + useId().replace(/:/g, "");
  const submit = useMutation({
    mutationFn: () => pairWireless(code.trim()),
    onSuccess: () => onPaired?.(),
  });
  const valid = /^\d{6}$/.test(code.trim());

  if (!open) {
    return (
      <button type="button" className="status-trigger" data-tone="attention" onClick={() => setOpen(true)}>
        <StatusGlyph tone="attention" />
        <span className="status-trigger-state">{t(pair.title)}</span>
      </button>
    );
  }

  return (
    <div className="status-panel pair-panel" data-tone="attention">
      <div className="pair-head">
        <span className="pair-head-icon">
          <KeyRound size={19} aria-hidden />
        </span>
        <h3 className="status-title grow">{t(pair.title)}</h3>
        {onDismiss && (
          <button type="button" className="ghost icon" aria-label={t(pair.dismiss)} onClick={onDismiss}>
            <X size={18} aria-hidden />
          </button>
        )}
      </div>
      <p className="status-summary">{t(pair.intro)}</p>
      <div className="status-steps">
        <span className="status-steps-label">{t(strings.status.steps)}</span>
        <ol>
          <li>
            <span className="status-step-n" aria-hidden>
              1
            </span>
            <span>{t(pair.where)}</span>
          </li>
          <li>
            <span className="status-step-n" aria-hidden>
              2
            </span>
            <span>{t(pair.keep)}</span>
          </li>
        </ol>
      </div>
      <form
        className="pair-form"
        onSubmit={(event) => {
          event.preventDefault();
          if (valid && !submit.isPending) submit.mutate();
        }}
      >
        <label className="field" htmlFor={inputId}>
          {t(pair.code)}
          <input
            id={inputId}
            dir="ltr"
            name="code"
            inputMode="numeric"
            autoComplete="one-time-code"
            maxLength={6}
            placeholder={t(pair.placeholder)}
            value={code}
            disabled={submit.isPending}
            onChange={(event) => {
              setCode(event.target.value.replace(/\D/g, "").slice(0, 6));
              if (submit.isError) submit.reset();
            }}
          />
        </label>
        <button type="submit" className="status-action" disabled={!valid || submit.isPending}>
          {t(submit.isPending ? pair.pairing : pair.submit)}
        </button>
      </form>
      {submit.isError && (
        <p role="alert" className="pair-error">
          {t(pair.failed)}
        </p>
      )}
    </div>
  );
}
