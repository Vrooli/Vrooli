import { Check, Minus } from "lucide-react";

import { Alert } from "@vrooli/react-component-library/Alert/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ProgressLadder, type ProgressRung } from "@vrooli/react-component-library/ProgressLadder/1";

import type { ChannelSetupStatus } from "../../api/channelSetup";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { ChannelPath, ChannelProgress } from "./steps";
import { resolveStepState } from "./steps";
import type { ChannelSetupPhase } from "./useChannelSetupStatus";

export interface ChannelSetupStatusPanelProps {
  readonly path: ChannelPath;
  readonly status: ChannelSetupStatus | undefined;
  readonly phase: ChannelSetupPhase;
  readonly checkedAt: Date | undefined;
  readonly refreshing: boolean;
  readonly progress: ChannelProgress;
  readonly onRefresh: () => void;
}

interface Signal {
  readonly key: "signedIn" | "forwarding" | "fda";
  readonly label: string;
  /** `undefined` means the service has not told us — never rendered as "no". */
  readonly value: boolean | undefined;
}

function formatMoment(value: string | null | undefined): string | undefined {
  if (!value) return undefined;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? undefined : date.toLocaleString();
}

/**
 * The live half of the surface: what the service can actually see right now.
 *
 * Four raw signals and a rung-per-step ladder, so the operator is never
 * guessing which part of the path is missing. Every value is a word, not just
 * a colour, and "the service did not answer" is a third value rather than a
 * false "no".
 */
export function ChannelSetupStatusPanel({
  path,
  status,
  phase,
  checkedAt,
  refreshing,
  progress,
  onRefresh,
}: ChannelSetupStatusPanelProps) {
  const { t } = useTranslation();
  const unknown = phase !== "live";

  const signals: readonly Signal[] = [
    {
      key: "signedIn",
      label: t(strings.channels.phone.status.signedIn),
      value: unknown ? undefined : status?.messages_signed_in,
    },
    {
      key: "forwarding",
      label: t(strings.channels.phone.status.forwarding),
      value: unknown ? undefined : status?.forwarding_enabled,
    },
    {
      key: "fda",
      label: t(strings.channels.phone.status.fda),
      value: unknown ? undefined : status?.fda_granted,
    },
  ];

  const lastMessage = formatMoment(status?.last_message_at);
  const rungs: ProgressRung[] = path.steps.map((step, index) => {
    const state = resolveStepState(step, status).state;
    return {
      id: step.id,
      label: t(step.titleKey),
      complete: state === "done",
      ...(state === "blocked" ? { state: "failed" as const } : {}),
      ...(index === progress.currentIndex ? { current: true } : {}),
    };
  });

  return (
    <div className="csp-rail">
      <section
        className="csp-panel"
        aria-labelledby="csp-status-heading"
        data-testid={selectors.channels.statusPanel}
      >
        <h3 className="csp-panel__title" id="csp-status-heading">
          {t(strings.channels.phone.status.heading)}
        </h3>
        {phase === "loading" ? (
          <p className="csp-panel__note" role="status" data-testid={selectors.channels.statusLoading}>
            {t(strings.channels.phone.status.loading)}
          </p>
        ) : null}
        {phase === "unavailable" ? (
          <div data-testid={selectors.channels.statusUnavailable}>
            <Alert
              tone="warning"
              title={t(strings.channels.phone.status.unavailableTitle)}
              description={t(strings.channels.phone.status.unavailable)}
            />
          </div>
        ) : null}
        <dl className="csp-signals">
          {signals.map((signal) => (
            <div className="csp-signals__row" key={signal.key}>
              <dt className="csp-signals__term">{signal.label}</dt>
              <dd
                className={`csp-signals__value${signal.value ? " csp-signals__value--yes" : ""}`}
                data-testid={selectors.channels.signal({ key: signal.key })}
              >
                {signal.value === undefined ? (
                  <Minus size={14} aria-hidden="true" />
                ) : signal.value ? (
                  <Check size={14} strokeWidth={3} aria-hidden="true" />
                ) : (
                  <Minus size={14} aria-hidden="true" />
                )}
                {signal.value === undefined
                  ? t(strings.channels.phone.status.unknown)
                  : signal.value
                    ? t(strings.channels.phone.status.yes)
                    : t(strings.channels.phone.status.no)}
              </dd>
            </div>
          ))}
          <div className="csp-signals__row">
            <dt className="csp-signals__term">{t(strings.channels.phone.status.lastMessage)}</dt>
            <dd className="csp-signals__value" data-testid={selectors.channels.lastMessage}>
              {lastMessage ?? t(strings.channels.phone.status.never)}
            </dd>
          </div>
        </dl>
        <div className="csp-rail__foot">
          <span className="csp-rail__checked">
            {checkedAt
              ? t(strings.channels.phone.status.checkedAt, { time: checkedAt.toLocaleTimeString() })
              : ""}
          </span>
          <Button
            type="button"
            variant="secondary"
            size="sm"
            pending={refreshing}
            onClick={onRefresh}
            data-testid={selectors.channels.statusRefresh}
          >
            {refreshing ? t(strings.channels.phone.status.checking) : t(strings.channels.phone.status.refresh)}
          </Button>
        </div>
      </section>

      <section className="csp-panel" aria-labelledby="csp-progress-heading">
        <h3 className="csp-panel__title" id="csp-progress-heading">
          {t(strings.channels.phone.progress.label)}
        </h3>
        <p className="csp-panel__note" data-testid={selectors.channels.progress}>
          {t(strings.channels.phone.progress.count, { done: progress.done, total: progress.total })}
        </p>
        <ProgressLadder className="csp-ladder" rungs={rungs} orientation="vertical" />
      </section>

      {status?.ready ? (
        <section
          className="csp-panel"
          aria-labelledby="csp-ready-heading"
          data-testid={selectors.channels.readyBanner}
        >
          <div className="csp-ready">
            <h3 className="csp-ready__title" id="csp-ready-heading">
              {t(strings.channels.phone.status.readyTitle)}
            </h3>
            <p className="csp-panel__note">{t(strings.channels.phone.status.readyBody)}</p>
          </div>
        </section>
      ) : null}
    </div>
  );
}
