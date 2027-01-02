import { packetUrl, useNotificationHubLink } from "../../hooks/useNotificationHubLink";
import { useTranslation } from "react-i18next";
import { ExternalLink } from "lucide-react";
import { DescriptionList } from "@vrooli/react-component-library/DescriptionList/1";
import { Cluster } from "@vrooli/react-component-library/Cluster/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";
import { Link } from "@vrooli/react-component-library/Link/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Text } from "@vrooli/react-component-library/Text/1";
import type { ApprovalDecision } from "../../api/approvals";
import { strings } from "../../consts/strings";
import { safeContextUrl, sourceLabel } from "./approvalsFormat";
import ApprovalLinkedText from "./ApprovalLinkedText";
import type { PreviewSourceContext } from "@vrooli/file-viewer";

/**
 * Pluggable per-source context panel.
 *
 * The decision detail reserves ONE slot; this component chooses its body by the
 * decision's `source`. Every panel is fed from the decision itself (the hub's
 * domain-neutral Ask) plus a read-only `context_url` deep link to the producer's
 * own review surface — it NEVER calls a producer directly, so the inbox's
 * decoupling from agent-manager (and every other source) holds. When a source
 * has no bespoke panel the generic panel renders the event type, any ask-level
 * explanation, and the context link.
 *
 * The decision brief shows the producer's purpose above this evidence slot.
 */
export default function ApprovalContextPanel({
  decision,
  contextUrl,
  onOpenFilePreview,
}: {
  decision: ApprovalDecision;
  contextUrl: string;
  onOpenFilePreview?: (path: string, source: PreviewSourceContext) => void;
}) {
  const { t } = useTranslation();

  const hasPacket = !!decision.hasExplainer || !!decision.questionCount;
  const hub = useNotificationHubLink(hasPacket);
  const packet = hasPacket ? packetUrl(hub.data, decision.id) : null;

  const label =
    decision.source === "deployment-manager"
      ? t(strings.approvals.contextReleaseLabel)
      : decision.source === "agent-manager"
        ? t(strings.approvals.contextRunLabel)
        : t(strings.approvals.contextGenericLabel);

  const rows = [
    { term: t(strings.approvals.metaId), detail: decision.id },
    { term: t(strings.approvals.metaKind), detail: decision.kind },
    { term: t(strings.approvals.metaEvent), detail: decision.sourceEventType },
    { term: t(strings.approvals.metaRaised), detail: decision.createdAt },
    { term: t(strings.approvals.metaDeadline), detail: decision.deadline },
  ].filter(row => row.detail);

  // Defense-in-depth: only link an http(s)/root-relative context_url. A
  // javascript:/data:/protocol-relative payload is rendered as inert text, never
  // an href. (The substrate validates Facts.context_url too; this guard stands
  // on its own so the UI never trusts the string.)
  const linkHref = safeContextUrl(contextUrl);

  if (!hasPacket && !decision.technicalDetails && rows.length === 0 && !contextUrl) return null;

  return (
    <Stack gap="sm" data-testid="approval-context-panel" data-source={decision.source}>
      {packet && (
        <Link href={packet} target="_blank" rel="noreferrer">
          <Inline align="center" gap="2xs">
            <span>{t(strings.approvals.openPacket)}</span>
            <ExternalLink size={14} aria-hidden="true" />
          </Inline>
        </Link>
      )}
      {(contextUrl || decision.technicalDetails) && <Cluster gap="sm">
        <Text as="h4" textStyle="heading">{label}</Text>
        {linkHref ? (
          <Link
            data-testid="approval-context-link"
            href={linkHref}
            target="_blank"
            rel="noreferrer"
          >
            <Inline align="center" gap="2xs">
              <span>{t(strings.approvals.openContext, { source: sourceLabel(decision.source) })}</span>
              <ExternalLink size={14} aria-hidden="true" />
            </Inline>
          </Link>
        ) : contextUrl ? (
          <Text as="p" textStyle="caption" tone="muted" data-testid="approval-context-link-inert">{contextUrl}</Text>
        ) : null}
      </Cluster>}
      {decision.technicalDetails && <ApprovalLinkedText content={decision.technicalDetails} onOpenFilePreview={onOpenFilePreview} />}
      {rows.length > 0 && (
        <details>
          <summary><Text as="span" textStyle="label">{t(strings.approvals.technicalDetails)}</Text></summary>
          <DescriptionList
            appearance="plain"
            density="compact"
            entries={rows.map(({ term, detail }) => ({ term, description: detail }))}
          />
        </details>
      )}
    </Stack>
  );
}
