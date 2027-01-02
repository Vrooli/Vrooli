import { Check } from "lucide-react";
import type { ReactNode } from "react";

import { StatusIndicator } from "@vrooli/react-component-library/StatusIndicator/1";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { STEP_ILLUSTRATIONS } from "./illustrationRegistry";
import type { ChannelStep, ResolvedStepState } from "./steps";

export interface ChannelSetupStepCardProps {
  readonly step: ChannelStep;
  readonly number: number;
  readonly resolved: ResolvedStepState;
  readonly current: boolean;
  /** Extra, step-specific content (the pairing-code note, the webhook address). */
  readonly extras?: ReactNode;
}

/**
 * One numbered step: what to do, why it is needed, the exact route when there
 * is one, an illustration, and the live state.
 *
 * The state is never colour alone — every step carries a worded chip, and the
 * number badge becomes a check when the step is confirmed. A `blocked` report
 * from the service is shown verbatim: it is the one thing the UI cannot infer.
 */
export function ChannelSetupStepCard({
  step,
  number,
  resolved,
  current,
  extras,
}: ChannelSetupStepCardProps) {
  const { t } = useTranslation();
  const Illustration = STEP_ILLUSTRATIONS[step.id];
  const done = resolved.state === "done";
  const blocked = resolved.state === "blocked";

  const stateModifier = done ? "done" : blocked ? "blocked" : current ? "current" : "todo";
  const chip = done
    ? { status: "success" as const, label: t(strings.channels.phone.step.done) }
    : blocked
      ? { status: "error" as const, label: t(strings.channels.phone.step.blocked) }
      : current
        ? { status: "pending" as const, label: t(strings.channels.phone.step.current) }
        : { status: "idle" as const, label: t(strings.channels.phone.step.todo) };

  return (
    <li
      className={`csp-step csp-step--${stateModifier}`}
      data-testid={selectors.channels.step({ id: step.id })}
      data-state={resolved.state}
      data-current={current ? "true" : "false"}
    >
      <span className="csp-step__number" aria-hidden="true">
        {done ? <Check size={18} strokeWidth={3} /> : number}
      </span>
      <div className="csp-step__body">
        <div className="csp-step__top">
          <h4 className="csp-step__title">
            <span className="sr-only">
              {t(strings.channels.phone.step.number, { number })}:{" "}
            </span>
            {t(step.titleKey)}
          </h4>
          <span data-testid={selectors.channels.stepState({ id: step.id })}>
            <StatusIndicator status={chip.status} label={chip.label} urgency="ambient" />
          </span>
        </div>
        <p className="csp-step__why">{t(step.whyKey)}</p>
        {step.detailKey ? (
          <p className="csp-step__detail" data-testid={selectors.channels.stepDetail({ id: step.id })}>
            {t(step.detailKey)}
          </p>
        ) : null}
        {blocked && resolved.detail ? (
          <p className="csp-step__blocked">
            <span className="csp-step__blocked-label">{t(strings.channels.phone.step.blocked)}</span>
            {resolved.detail}
          </p>
        ) : null}
        {extras}
      </div>
      <div className="csp-step__aside">
        <Illustration />
      </div>
    </li>
  );
}
