import { useTranslation } from "react-i18next";
import { ExternalLink } from "lucide-react";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Cluster } from "@vrooli/react-component-library/Cluster/1";
import { Link } from "@vrooli/react-component-library/Link/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { Text } from "@vrooli/react-component-library/Text/1";
import type { ApprovalDecision } from "../../api/approvals";
import { strings } from "../../consts/strings";
import { safeContextUrl, sourceLabel } from "./approvalsFormat";
import ApprovalLinkedText from "./ApprovalLinkedText";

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
 * The hub's Ask carries two optional, source-neutral explanations. They are
 * shown independently so either can be omitted without hiding the other.
 */
export default function ApprovalContextPanel({
  decision,
  contextUrl,
}: {
  decision: ApprovalDecision;
  contextUrl: string;
}) {
  const { t } = useTranslation();

  const label =
    decision.source === "deployment-manager"
      ? t(strings.approvals.contextReleaseLabel)
      : decision.source === "agent-manager"
        ? t(strings.approvals.contextRunLabel)
        : t(strings.approvals.contextGenericLabel);

  const rows: Array<{ term: string; detail: string }> = [];
  if (decision.kind) rows.push({ term: "Kind", detail: decision.kind });
  if (decision.sourceEventType) rows.push({ term: "Event", detail: decision.sourceEventType });
  if (decision.createdAt) rows.push({ term: "Raised", detail: decision.createdAt });
  if (decision.deadline) rows.push({ term: "Deadline", detail: decision.deadline });

  // Defense-in-depth: only link an http(s)/root-relative context_url. A
  // javascript:/data:/protocol-relative payload is rendered as inert text, never
  // an href. (The substrate validates Facts.context_url too; this guard stands
  // on its own so the UI never trusts the string.)
  const linkHref = safeContextUrl(contextUrl);

  return (
    <Card variant="inset" data-testid="approval-context-panel" data-source={decision.source}>
      <CardHeader><CardTitle>{label}</CardTitle></CardHeader>
      <CardContent>
        <Stack gap="sm">
          <Cluster gap="xs">
            <StatusBadge tone="info">{sourceLabel(decision.source)}</StatusBadge>
            {decision.kind && <StatusBadge>{decision.kind}</StatusBadge>}
          </Cluster>
          {rows.length > 0 && (
            <dl>
              {rows.map((row) => (
                <div key={row.term}>
                  <Text as="dt" textStyle="label" tone="muted">{row.term}</Text>
                  <Text as="dd" textStyle="body" balance>{row.detail}</Text>
                </div>
              ))}
            </dl>
          )}
          {decision.bigPicture && (
            <details>
              <summary><Text as="span" textStyle="label">{t(strings.approvals.bigPicture)}</Text></summary>
              <ApprovalLinkedText content={decision.bigPicture} />
            </details>
          )}
          {decision.technicalDetails && (
            <details>
              <summary><Text as="span" textStyle="label">{t(strings.approvals.technicalDetails)}</Text></summary>
              <ApprovalLinkedText content={decision.technicalDetails} />
            </details>
          )}
          {linkHref ? (
            <Link
              data-testid="approval-context-link"
              href={linkHref}
              target="_blank"
              rel="noreferrer"
            >
              {t(strings.approvals.openContext, { source: sourceLabel(decision.source) })}
              <ExternalLink aria-hidden="true" />
            </Link>
          ) : contextUrl ? (
            // A context_url that is not a safe http(s)/root-relative link is shown as
            // inert text so the operator still sees it, but it is never clickable.
            <Text as="p" textStyle="caption" tone="muted" data-testid="approval-context-link-inert">{contextUrl}</Text>
          ) : null}
        </Stack>
      </CardContent>
    </Card>
  );
}
