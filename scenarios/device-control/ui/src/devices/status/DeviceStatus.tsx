import { useId, useState } from "react";
import type { ParseKeys } from "i18next";
import { ChevronDown, Info } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@vrooli/react-component-library/Popover/1";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { StatusArt } from "./StatusArt";
import { StatusGlyph } from "./StatusGlyph";
import { WirelessPairing } from "./WirelessPairing";
import type { Situation, SituationId } from "./situation";
import "./status.css";

type Copy = { state: ParseKeys; title: ParseKeys; summary: ParseKeys; why?: ParseKeys; steps: ParseKeys[] };

// Copy lives here as i18n keys; the situation module stays language-free so the
// classification can be unit-tested without translations.
const COPY: Record<SituationId, Copy> = {
  ready: {
    state: strings.status.ready.state,
    title: strings.status.ready.title,
    summary: strings.status.ready.summary,
    steps: [],
  },
  pair: {
    state: strings.pair.title,
    title: strings.pair.title,
    summary: strings.pair.intro,
    steps: [],
  },
  wirelessOff: {
    state: strings.status.wirelessOff.state,
    title: strings.status.wirelessOff.title,
    summary: strings.status.wirelessOff.summary,
    why: strings.status.wirelessOff.why,
    steps: [
      strings.status.wirelessOff.step1,
      strings.status.wirelessOff.step2,
      strings.status.wirelessOff.step3,
      strings.status.wirelessOff.step4,
    ],
  },
  phoneSetup: {
    state: strings.status.phoneSetup.state,
    title: strings.status.phoneSetup.title,
    summary: strings.status.phoneSetup.summary,
    why: strings.status.phoneSetup.why,
    steps: [
      strings.status.phoneSetup.step1,
      strings.status.phoneSetup.step2,
      strings.status.phoneSetup.step3,
      strings.status.phoneSetup.step4,
      strings.status.phoneSetup.step5,
    ],
  },
  cable: {
    state: strings.status.cable.state,
    title: strings.status.cable.title,
    summary: strings.status.cable.summary,
    why: strings.status.cable.why,
    steps: [strings.status.cable.step1, strings.status.cable.step2, strings.status.cable.step3],
  },
  tools: {
    state: strings.status.tools.state,
    title: strings.status.tools.title,
    summary: strings.status.tools.summary,
    why: strings.status.tools.why,
    steps: [strings.status.tools.step1, strings.status.tools.step2],
  },
  replug: {
    state: strings.status.replug.state,
    title: strings.status.replug.title,
    summary: strings.status.replug.summary,
    why: strings.status.replug.why,
    steps: [strings.status.replug.step1, strings.status.replug.step2, strings.status.replug.step3],
  },
  reconnect: {
    state: strings.status.reconnect.state,
    title: strings.status.reconnect.title,
    summary: strings.status.reconnect.summary,
    why: strings.status.reconnect.why,
    steps: [strings.status.reconnect.step1, strings.status.reconnect.step2, strings.status.reconnect.step3],
  },
  offline: {
    state: strings.status.offline.state,
    title: strings.status.offline.title,
    summary: strings.status.offline.summary,
    steps: [],
  },
};

function StatusPanel({
  situation,
  onAction,
  action,
}: {
  situation: Situation;
  onAction?: () => void;
  action: "check" | "reconnect";
}) {
  const { t } = useTranslation();
  const copy = COPY[situation.id];
  return (
    <div className="status-panel" data-tone={situation.tone}>
      <StatusArt kind={situation.art} tone={situation.tone} />
      <span className="status-state">{t(copy.state)}</span>
      <h3 className="status-title">{t(copy.title)}</h3>
      <p className="status-summary">{t(copy.summary)}</p>
      {copy.why && (
        <p className="status-why">
          <Info size={15} aria-hidden />
          <span>{t(copy.why)}</span>
        </p>
      )}
      {copy.steps.length > 0 && (
        <div className="status-steps">
          <span className="status-steps-label">{t(strings.status.steps)}</span>
          <ol>
            {copy.steps.map((step, index) => (
              <li key={step}>
                <span className="status-step-n" aria-hidden>
                  {index + 1}
                </span>
                <span>{t(step)}</span>
              </li>
            ))}
          </ol>
        </div>
      )}
      {situation.rungs.length > 0 && (
        <details className="status-tech">
          <summary>{t(strings.status.technical)}</summary>
          {situation.rungs.map((rung) => (
            <div className="status-tech-row" key={rung.id}>
              <strong>{rung.id}</strong>
              <span className="status-tech-status" data-status={rung.status}>
                {rung.status}
              </span>
              {rung.next_action && <p>{rung.next_action}</p>}
            </div>
          ))}
        </details>
      )}
      {onAction && (
        <button type="button" className="status-action" onClick={onAction}>
          {t(action === "reconnect" ? strings.status.action.reconnect : strings.status.action.check)}
        </button>
      )}
    </div>
  );
}

export function DeviceStatus({
  situation,
  onAction,
  onPaired,
  onDismiss,
  action = "check",
  compact = false,
  floating = false,
  defaultOpen = false,
  subject,
}: {
  situation: Situation;
  onAction?: () => void;
  onPaired?: () => void;
  onDismiss?: () => void;
  action?: "check" | "reconnect";
  compact?: boolean;
  floating?: boolean;
  defaultOpen?: boolean;
  subject?: string;
}) {
  const { t } = useTranslation();
  const copy = COPY[situation.id];
  const [open, setOpen] = useState(defaultOpen);
  const panelId = "status-" + useId().replace(/:/g, "");
  // The pairing situation carries an interactive form, so it owns its panel.
  if (situation.id === "pair") {
    return <WirelessPairing defaultOpen={defaultOpen} onPaired={onPaired} onDismiss={onDismiss} />;
  }
  const label = subject
    ? `${subject}. ${t(strings.status.label, { state: t(copy.state) })}`
    : t(strings.status.label, { state: t(copy.state) });

  const trigger = (
    <button
      type="button"
      className="status-trigger"
      data-tone={situation.tone}
      data-compact={compact || undefined}
      data-open={open || undefined}
      aria-label={label}
      aria-expanded={floating ? undefined : open}
      aria-controls={floating ? undefined : panelId}
      onClick={floating ? undefined : () => setOpen((value) => !value)}
    >
      <StatusGlyph tone={situation.tone} />
      {!compact && <span className="status-trigger-state">{t(copy.state)}</span>}
      {!compact && <ChevronDown className="status-trigger-chevron" size={15} aria-hidden />}
    </button>
  );

  if (floating) {
    return (
      <Popover placement="bottom-end" responsive="auto">
        <PopoverTrigger asChild>{trigger}</PopoverTrigger>
        <PopoverContent className="status-popover">
          <StatusPanel situation={situation} onAction={onAction} action={action} />
        </PopoverContent>
      </Popover>
    );
  }

  return (
    <div className="status-inline" data-tone={situation.tone} data-open={open || undefined}>
      {trigger}
      {open && (
        <div className="status-inline-panel" id={panelId}>
          <StatusPanel situation={situation} onAction={onAction} action={action} />
        </div>
      )}
    </div>
  );
}
