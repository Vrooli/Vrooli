import type { ReactNode } from "react";
import type { Ask } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";
import { Heading } from "@vrooli/react-component-library/Heading/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { History } from "lucide-react";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { offersOptionalSteering, safeContextUrl, senderLabel, urgencyLabel } from "../asks/askView";
import { useNow } from "../../hooks/useNow";
import { formatDueIn, formatExact } from "../../lib/ago";
import { Chip } from "./Chip";
import { DecisionPushStatus } from "./DecisionPushStatus";
import { DecisionText } from "./DecisionText";
import { isLocalFileReference, type TextLinks } from "./decisionLinks";
import { FollowthroughBanner, PacketEvidence, RelatedDecisions } from "./PacketEvidence";
import { Recommendation } from "./Recommendation";
import { findAttachmentByPath, type AttachmentTarget } from "./viewer/attachments";

interface PacketCoverProps {
  /** The enclosing application already supplies navigation and page chrome. */
  embeddedDocument?: boolean;
  ask: Ask;
  links: TextLinks;
  onOpenAttachment: (target: AttachmentTarget) => void;
  /** How a closed decision ended, shown straight under the question so the outcome is the first thing read. */
  outcome?: ReactNode;
  /** What belongs right under the question: the requester's page, and any open questions to it. */
  afterQuestion?: ReactNode;
  navigation?: ReactNode;
  /** The way back, drawn at the start of the title row. */
  back?: ReactNode;
}

/**
 * The cover of a decision packet: what is being asked, why it matters, what the
 * requester recommends. A cold reader should have the whole decision from this
 * alone; technical details stay one tap away.
 */
export function PacketCover({ embeddedDocument = false, ask, links, onOpenAttachment, outcome, afterQuestion, navigation, back }: PacketCoverProps) {
  const { t } = useTranslation();
  const now = useNow();
  const deadlinePassed = Date.parse(ask.deadline) <= now;
  const openPastDeadline = deadlinePassed && (ask.state === "pending" || ask.state === "escalated");
  const defaultHeld = openPastDeadline && ask.reversible && Boolean(ask.defaultAnswer) && !ask.firstDeliveredAt;
  const contextRef = ask.contextUrl;
  const attachedContext = contextRef ? findAttachmentByPath(ask.attachments, contextRef) : null;
  const linkedContext = contextRef && !attachedContext && isLocalFileReference(contextRef) ? contextRef : "";
  const contextHref = contextRef && !attachedContext ? safeContextUrl(contextRef) : null;
  const sharedBrief = `Packet: ${ask.packet}`;
  const briefIsShared = ask.packet.startsWith("/") && ask.technicalDetails.split("\n").some((line) => {
    const text = line.trim();
    return text === sharedBrief || text.startsWith(`${sharedBrief} (`);
  });
  const packetRef = briefIsShared && ask.packet !== contextRef ? ask.packet : "";
  const attachedPacket = packetRef ? findAttachmentByPath(ask.attachments, packetRef) : null;
  const urgency = urgencyLabel(ask.urgency);
  const sender = senderLabel(ask);
  const generatedSubject = ask.title.startsWith("Decision needed: ")
    ? ask.title.slice("Decision needed: ".length)
    : "";
  const repeatedQuestion = generatedSubject === ask.question
    || (generatedSubject.endsWith("…") && ask.question.startsWith(generatedSubject.slice(0, -1).trimEnd()));
  const genericTitle = ask.title === "Decision needed" || ask.title === "Decision required";
  const heading = repeatedQuestion || genericTitle ? ask.question : ask.title || ask.question;

  const questionId = heading === ask.question ? selectors.asks.question : undefined;
  const title = <DecisionText value={heading} inheritText dense links={links} />;
  return (
    <>
      <Stack gap="xs" className={embeddedDocument ? undefined : "rounded-panel border border-app-border bg-app-surface p-4 shadow-sm sm:p-6"}>
        <Inline fullWidth align={embeddedDocument ? "center" : "flex-start"} justify="space-between" gap="2xs">
          {back}
          <div className="min-w-0 flex-1">
            {embeddedDocument ? (
              <Heading level={1} id="ask-heading" dir="auto" data-testid={questionId}>{title}</Heading>
            ) : (
              <h1 id="ask-heading" dir="auto" data-testid={questionId} className="pt-1.5 break-words text-xl font-semibold leading-tight tracking-tight sm:text-2xl md:text-3xl">{title}</h1>
            )}
            {(!embeddedDocument || sender || urgency || ask.deadline) && (
              <p className={`flex flex-wrap items-center gap-2 text-sm text-app-muted-foreground ${embeddedDocument ? "" : "mt-3"}`}>
                {!embeddedDocument && <span>{ask.kind === "status" ? t(strings.packet.cover.statusUpdate) : t(strings.packet.cover.decision)}</span>}
                {sender && <>{!embeddedDocument && <span aria-hidden="true">·</span>}<span className="[overflow-wrap:anywhere]">{sender}</span></>}
                {urgency && <Chip tone="attention">{t(urgency)}</Chip>}
                {ask.deadline && (
                  <Chip>
                    <time dateTime={ask.deadline} title={formatExact(ask.deadline) ?? undefined}>
                      {openPastDeadline ? t(strings.packet.cover.stillOpen) : `${t(strings.packet.cover.due)} ${formatDueIn(ask.deadline, now) ?? ask.deadline}`}
                    </time>
                  </Chip>
                )}
              </p>
            )}
            {defaultHeld && <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.packet.cover.defaultHeld)}</p>}
          </div>
          <details className="relative flex-none">
            <summary aria-label={t(strings.packet.cover.history)} title={t(strings.packet.cover.history)} className="flex min-h-11 min-w-11 cursor-pointer list-none items-center justify-center rounded-control text-app-muted-foreground hover:bg-app-surface-muted hover:text-app-foreground"><History size={19} aria-hidden="true" /></summary>
            <div className="absolute end-0 z-10 w-72 max-w-[calc(100vw-3rem)] rounded-panel border border-app-border bg-app-surface p-4 shadow-lg">
              <h2 className="font-semibold">{t(strings.packet.cover.history)}</h2>
              {ask.recurrence?.dates.length ? <ul className="mt-2 space-y-1 text-sm text-app-muted-foreground">{ask.recurrence.dates.map((date, index) => <li key={`${date}-${index}`}>{date}</li>)}</ul> : <p className="mt-2 text-sm text-app-muted-foreground">{t(strings.packet.cover.historyEmpty)}</p>}
              <p className="mt-3 border-t border-app-border pt-2 text-xs text-app-muted-foreground">{t(strings.packet.status.requestId)} <bdi dir="ltr" className="select-all break-all font-mono">{ask.id}</bdi></p>
            </div>
          </details>
          {navigation && <div className="hidden flex-none lg:block">{navigation}</div>}
        </Inline>
        {heading !== ask.question && !offersOptionalSteering(ask) && <p dir="auto" data-testid={selectors.asks.question} className="border-t border-app-border pt-4 break-words text-base leading-relaxed text-app-muted-foreground"><DecisionText value={ask.question} inheritText dense links={links} /></p>}
        {outcome}
        {attachedContext && (
          <button type="button" onClick={() => onOpenAttachment(attachedContext)} className="inline-flex min-h-11 items-center self-start text-sm underline">
            {t(strings.packet.cover.more)}
          </button>
        )}
        {linkedContext && links.onOpenLinkedArtifact && (
          <button type="button" onClick={() => links.onOpenLinkedArtifact?.(linkedContext)} className="inline-flex min-h-11 items-center self-start text-sm underline">
            {t(strings.packet.cover.more)}
          </button>
        )}
        {contextHref && (
          <a href={contextHref} className="inline-flex min-h-11 items-center self-start text-sm underline" rel="noopener noreferrer" target="_blank">
            {t(strings.packet.cover.more)}
          </a>
        )}
      </Stack>
      <DecisionPushStatus ask={ask} />
      {ask.followthrough && <FollowthroughBanner ask={ask} />}
      {afterQuestion}
      {ask.decisionCause.trim() && <RelatedDecisions familyCause={ask.decisionCause.trim()} related={ask.related.filter((item) => item.basis === "family")} />}
      {packetRef && (attachedPacket || links.onOpenLinkedArtifact) && (
        <button type="button" onClick={() => attachedPacket ? onOpenAttachment(attachedPacket) : links.onOpenLinkedArtifact?.(packetRef)} className="inline-flex min-h-11 items-center self-start text-sm underline">
          {t(strings.packet.cover.openBrief)}
        </button>
      )}
      {!ask.followthrough && <FollowthroughBanner ask={ask} />}
      {ask.bigPicture && (
        <details open className="rounded-panel border border-app-border bg-app-surface px-3 open:pb-3">
          <summary className="min-h-11 cursor-pointer py-2.5 font-medium">{t(strings.packet.cover.bigPicture)}</summary>
          <DecisionText value={ask.bigPicture} links={links} className="block text-base leading-relaxed text-app-muted-foreground" />
        </details>
      )}
      <Recommendation ask={ask} links={links} />
      <PacketEvidence ask={ask} />
      {ask.technicalDetails && (
        <details className="rounded-panel border border-app-border bg-app-surface px-3 open:pb-3">
          <summary className="min-h-11 cursor-pointer py-2.5 font-medium">{t(strings.packet.cover.technicalDetails)}</summary>
          <DecisionText value={ask.technicalDetails} links={links} className="block text-app-muted-foreground" />
        </details>
      )}
    </>
  );
}
