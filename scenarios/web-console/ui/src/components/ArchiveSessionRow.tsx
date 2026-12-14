import { ArrowUpRight, FileText, Play, Terminal } from "lucide-react";
import { CollectionRowBody } from "@vrooli/react-component-library/CollectionList/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";
import { Cluster } from "@vrooli/react-component-library/Cluster/1";
import { Text } from "@vrooli/react-component-library/Text/1";
import { useTranslation } from "react-i18next";
import type { ArchivedSession } from "../api/sessions";
import { strings } from "../consts/strings";
import { archiveProviders, archiveFolder, archiveTitle, type ArchiveGrouping } from "../lib/archiveInventory";
import { formatListTime } from "../lib/localeFormat";

export function ArchiveSessionRow({ row, testId, groupedBy, status, available, active, failure, compact = false }: {
  row: ArchivedSession;
  groupedBy?: ArchiveGrouping;
  testId: string;
  status?: string;
  available?: boolean;
  active?: boolean;
  failure?: string;
  compact?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const title = archiveTitle(row);
  const locale = i18n.resolvedLanguage;
  const time = formatListTime(row.archived_at, locale);
  const agent = archiveProviders.find(provider => provider.value === row.agent_type)?.label ?? row.agent_type;
  const terminal = row.agent_type === "none" && row.message_count === 0;
  const Glyph = active ? ArrowUpRight : terminal ? Terminal : available ? Play : FileText;
  const context = compact ? row.group_name || archiveFolder(row.cwd) : row.archive_note;
  return (
    <div data-rcl-collection-content data-testid={testId}>
      <CollectionRowBody leading={!compact && (
        <Text tone={available ? "accent" : "muted"} aria-hidden="true"><Glyph size="1em" /></Text>
      )}>
        <Inline data-rcl-collection-heading gap="xs" justify="between">
          <Text as="strong" textStyle="heading" data-rcl-collection-title truncate={!compact} title={title}>{title}</Text>
          {!compact && time && <Text as="time" textStyle="caption" tone="muted" title={row.archived_at}>{time}</Text>}
        </Inline>
        {context && context !== title && (
          <Text data-testid={compact ? undefined : `archive-note-${row.id}`} data-rcl-collection-description
            textStyle={compact ? "label" : "body"} tone="muted" truncate>{context}</Text>
        )}
        <Cluster gap="2xs">
          <Text data-rcl-collection-meta textStyle="label" tone="muted" title={row.cwd}>
            {[row.agent_type !== "none" && agent, !compact && groupedBy !== "project" && row.group_name,
              compact && (row.awaiting_recovery ? t(strings.archiveDrawer.interruptedAt, { time }) : time),
              !terminal && !row.awaiting_recovery && t(strings.archiveDrawer.messageCount, { count: row.message_count }),
              terminal && t(strings.archiveDrawer.terminalSession)].filter(Boolean).join(" · ")}
          </Text>
          {!terminal && status && <Text textStyle="label" tone={available ? "accent" : "muted"}>· {status}</Text>}
        </Cluster>
        {failure && <Text data-rcl-collection-meta textStyle="label" tone="danger" truncate>{failure}</Text>}
      </CollectionRowBody>
    </div>
  );
}
