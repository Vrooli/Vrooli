import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { Tabs } from "@vrooli/react-component-library/Tabs/1";

import type { ChannelSetupStatus } from "../../api/channelSetup";
import { resolveWebhookUrl } from "../../api/channelSetup";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { ChannelSetupStatusPanel } from "./ChannelSetupStatusPanel";
import { ChannelSetupStepCard } from "./ChannelSetupStepCard";
import { SignalPathIllustration } from "./illustrations";
import { HERO_DEVICE_KINDS } from "./illustrationRegistry";
import type { NodeKind } from "./illustrations";
import {
  CHANNEL_PATHS,
  CHANNEL_PATHS_BY_ID,
  type ChannelPathId,
  type ChannelStep,
  groupStepsByDevice,
  resolveProgress,
  resolveStepState,
} from "./steps";
import { useChannelSetupStatus } from "./useChannelSetupStatus";
import "./channel-setup.css";

/**
 * The reusable "connect a channel" surface, applied to the phone (messages)
 * channel.
 *
 * Composition, per medium:
 *
 *   - **Desktop** puts the path and the steps in the main column and pins the
 *     live status beside them, so "what is left to do" and "what the service
 *     sees" are readable together.
 *   - **Phone** leads with the platform decision, then the numbered steps in
 *     order, with the status summary following. One thing at a time; nothing is
 *     hidden that the desktop shows.
 *
 * The surface never invents progress. Every state comes from the status
 * provider, and a step the service does not report falls back to its own
 * signal. When the service cannot be reached the steps still render, so the
 * page is a usable guide before the endpoint exists.
 */
export function ChannelSetupWizard() {
  const { t } = useTranslation();
  const [pathId, setPathId] = useState<ChannelPathId>("ios");
  const path = CHANNEL_PATHS_BY_ID[pathId];
  const { status, phase, checkedAt, refreshing, refresh } = useChannelSetupStatus(path.platform);

  const progress = useMemo(() => resolveProgress(path.steps, status), [path.steps, status]);
  const groups = useMemo(() => groupStepsByDevice(path.steps), [path.steps]);

  const tabItems = CHANNEL_PATHS.map((entry) => ({
    id: entry.id,
    label: t(entry.labelKey),
  }));

  const heroNodes: { kind: NodeKind; label: string }[] = [
    ...groups.map((group) => ({
      kind: HERO_DEVICE_KINDS[group.device],
      label: t(group.labelKey),
    })),
    { kind: "app", label: t(strings.channels.phone.device.app) },
  ];
  const heroDone = [
    ...groups.map((group) =>
      group.steps.every((step) => resolveStepState(step, status).state === "done"),
    ),
    progress.total > 0 && progress.done === progress.total,
  ];

  const announcement = useStepAnnouncements(path.steps, status, progress.done, progress.total);

  return (
    <div className="csp-surface" data-testid={selectors.channels.surface}>
      <p className="csp-panel__note">{t(strings.channels.phone.intro)}</p>

      <div className="csp-layout">
        <div className="csp-layout__main csp-main">
          <div className="csp-platforms">
            <h2 className="csp-platforms__heading" id="csp-platform-heading">
              {t(strings.channels.phone.platformHeading)}
            </h2>
            <Tabs
              items={tabItems}
              mode="controlled"
              active={pathId}
              onChange={(next) => {
                if (next === "ios" || next === "android" || next === "ios_only") setPathId(next);
              }}
              ariaLabel={t(strings.channels.phone.platformHeading)}
              variant="segmented"
              density="comfortable"
              testId={selectors.channels.platform}
              itemTestId={(item) => selectors.channels.platformTab({ platform: item as ChannelPathId })}
            />
            <p className="csp-platform-note" data-testid={selectors.channels.pathSummary}>
              {path.recommended ? (
                <span className="csp-recommended" data-testid={selectors.channels.recommended}>
                  {t(strings.channels.phone.recommended)}
                </span>
              ) : null}
              <span>{t(path.summaryKey)}</span>
            </p>
          </div>

          <section className="csp-hero" aria-labelledby="csp-hero-heading">
            <h2 className="csp-hero__heading" id="csp-hero-heading">
              {t(strings.channels.phone.hero.heading)}
              <span className="csp-hero__count" data-testid={selectors.channels.progressInline}>
                {t(strings.channels.phone.progress.count, {
                  done: progress.done,
                  total: progress.total,
                })}
              </span>
            </h2>
            <figure className="csp-hero__figure">
              <SignalPathIllustration
                nodes={heroNodes}
                done={heroDone}
                label={t(strings.channels.phone.hero.ariaLabel)}
                testId={selectors.channels.hero}
              />
            </figure>
          </section>

          {groups.map((group) => (
            <section className="csp-group" key={`${group.device}-${group.firstNumber}`}>
              <h3 className="csp-group__label">
                {t(group.labelKey)}
                <span className="csp-group__rule" aria-hidden="true" />
              </h3>
              <ol className="csp-steps">
                {group.steps.map((step, offset) => {
                  const number = group.firstNumber + offset;
                  const resolved = resolveStepState(step, status);
                  return (
                    <ChannelSetupStepCard
                      key={step.id}
                      step={step}
                      number={number}
                      resolved={resolved}
                      current={number - 1 === progress.currentIndex}
                      extras={
                        <StepExtras step={step} status={status} webhook={resolveWebhookUrl(status)} />
                      }
                    />
                  );
                })}
              </ol>
            </section>
          ))}

          {pathId === "android" ? (
            <details className="csp-disclosure" data-testid={selectors.channels.androidAlternative}>
              <summary className="csp-disclosure__summary">
                {t(strings.channels.phone.androidAlt.heading)}
              </summary>
              <div className="csp-disclosure__body">
                <p>{t(strings.channels.phone.androidAlt.body)}</p>
                <WebhookAddress value={resolveWebhookUrl(status)} />
              </div>
            </details>
          ) : null}

          <p className="csp-panel__note">{t(strings.channels.phone.privacyNote)}</p>
        </div>

        <div className="csp-layout__rail">
          <ChannelSetupStatusPanel
            path={path}
            status={status}
            phase={phase}
            checkedAt={checkedAt}
            refreshing={refreshing}
            progress={progress}
            onRefresh={refresh}
          />
        </div>
      </div>

      {/* One polite live region for the whole surface, so a step transition is
          announced once instead of once per step card. It exists before any
          message is set, which is what makes the announcement fire. */}
      <p
        className="sr-only"
        role="status"
        aria-live="polite"
        data-testid={selectors.channels.announcement}
      >
        {announcement}
      </p>
    </div>
  );
}

/**
 * Announces step transitions: a step confirmed, a step that needs attention,
 * or the whole path becoming ready. The first payload is never announced —
 * that would read the entire checklist aloud on every page load.
 */
function useStepAnnouncements(
  steps: readonly ChannelStep[],
  status: ChannelSetupStatus | undefined,
  done: number,
  total: number,
): string {
  const { t } = useTranslation();
  const [message, setMessage] = useState("");
  const signature = steps.map((step) => resolveStepState(step, status).state).join(",");
  const previous = useRef<string | undefined>(undefined);
  const announcedReady = useRef(false);

  useEffect(() => {
    if (!status) return;
    if (previous.current === undefined) {
      previous.current = signature;
      announcedReady.current = status.ready;
      return;
    }
    if (previous.current === signature) return;
    const before = previous.current.split(",");
    previous.current = signature;

    const states = signature.split(",");
    const blockedAt = states.findIndex((state, index) => state === "blocked" && before[index] !== "blocked");
    const doneAt = states.findIndex((state, index) => state === "done" && before[index] !== "done");

    if (blockedAt >= 0) {
      const step = steps[blockedAt];
      if (step) {
        setMessage(
          t(strings.channels.phone.announce.stepBlocked, {
            number: blockedAt + 1,
            title: t(step.titleKey),
          }),
        );
      }
      return;
    }
    if (done === total && total > 0) {
      setMessage(t(strings.channels.phone.announce.allDone));
      return;
    }
    if (doneAt >= 0) {
      const step = steps[doneAt];
      if (step) {
        setMessage(
          t(strings.channels.phone.announce.stepDone, {
            number: doneAt + 1,
            title: t(step.titleKey),
          }),
        );
      }
    }
  }, [status, signature, done, total, steps, t]);

  useEffect(() => {
    if (!status) return;
    if (status.ready && !announcedReady.current) {
      announcedReady.current = true;
      setMessage(t(strings.channels.phone.announce.ready));
    } else if (!status.ready) {
      announcedReady.current = false;
    }
  }, [status, t]);

  return message;
}

/** Step-specific content: the pairing-code direction, the webhook address. */
function StepExtras({
  step,
  status,
  webhook,
}: {
  step: ChannelStep;
  status: ChannelSetupStatus | undefined;
  webhook: string;
}) {
  const { t } = useTranslation();

  if (step.id === "forwarding_code") {
    return (
      <div className="csp-note" data-testid={selectors.channels.codeNote}>
        <span className="csp-note__label">{t(strings.channels.phone.code.noteLabel)}</span>
        <span>{t(strings.channels.phone.code.note)}</span>
        <span>{t(strings.channels.phone.code.expiry)}</span>
      </div>    );
  }

  if (step.id === "shortcuts_webhook") {
    return (
      <div className="csp-webhook">
        <span className="csp-label">{t(strings.channels.phone.webhook.label)}</span>
        <WebhookAddress value={webhook} />
      </div>
    );
  }

  if (step.id === "code_received" && status?.last_message_at) {
    const seen = new Date(status.last_message_at);
    if (!Number.isNaN(seen.getTime())) {
      return (
        <p className="csp-step__detail">
          {t(strings.channels.phone.status.lastMessage)}: {seen.toLocaleString()}
        </p>
      );
    }
  }

  return null;
}

/**
 * The webhook address, shown as selectable text first and a copy button second
 * — copying is a convenience, never the only way to get the value.
 */
function WebhookAddress({ value }: { value: string }) {
  const { t } = useTranslation();
  const [copyFailed, setCopyFailed] = useState(false);
  const [copied, setCopied] = useState(false);

  const copy = useCallback(() => {
    const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
    if (!clipboard) {
      setCopyFailed(true);
      return;
    }
    clipboard.writeText(value).then(
      () => {
        setCopyFailed(false);
        setCopied(true);
      },
      () => setCopyFailed(true),
    );
  }, [value]);

  return (
    <div className="csp-webhook">
      <code className="csp-webhook__value" data-testid={selectors.channels.webhookValue}>
        {value}
      </code>
      <button
        type="button"
        className="csp-copy"
        onClick={copy}
        data-testid={selectors.channels.webhookCopy}
      >
        {copied ? t(strings.channels.phone.webhook.copied) : t(strings.channels.phone.webhook.copy)}
      </button>
      {copyFailed ? <span role="alert">{t(strings.channels.phone.copyFailed)}</span> : null}
    </div>
  );
}
