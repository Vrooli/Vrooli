import type { ReactNode } from "react";
import { ArrowUpRight } from "lucide-react";
import { useProposals } from "../../lib/hooks-proposals";
import { hasPriorWork } from "./model";
import { Button } from "@vrooli/react-component-library/Button/2";

interface ProposalsSectionProps {
  repoId: string | null;
  hidden?: boolean;
  onOpen: (id: string) => void;
  children: ReactNode;
}

interface ProposalInboxShortcutProps {
  repoId: string | null;
  hidden?: boolean;
  onOpen: (id: string) => void;
}

/** Desktop entry into proposal review, hosted by the workspace inspector. */
export function ProposalInboxShortcut({ repoId, hidden = false, onOpen }: ProposalInboxShortcutProps) {
  const list = useProposals(repoId, { enabled: !hidden });
  const first = list.data?.proposals[0];
  if (hidden) return null;
  return (
    <div className="shrink-0 border-b border-slate-800 px-2 py-2">
      <Button
        type="button"
        variant="secondary"
        size="sm"
        className="w-full justify-between"
        icon={<ArrowUpRight className="h-3.5 w-3.5" />}
        onClick={() => onOpen("inbox")}
        data-testid="proposal-inbox-open"
      >
        <span>Proposal inbox · {list.data?.openCount ?? 0} open</span>
      </Button>
      {list.error && (
        <div role="alert" data-testid="proposal-inbox-error" className="flex flex-wrap items-center gap-2 px-1 pt-2 text-xs text-amber-300">
          <span>Proposal inbox is unavailable. Your working changes are still accessible.</span>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={() => void list.refetch()}
            disabled={list.isFetching}
            data-testid="proposal-inbox-retry"
          >
            {list.isFetching ? "Retrying…" : "Retry"}
          </Button>
        </div>
      )}
      {first && (
        <Button
          type="button"
          variant="ghost"
          size="xs"
          className="block w-full min-w-0 truncate text-left text-app-muted-foreground"
          onClick={() => onOpen(first.id)}
          data-testid="proposal-card"
          title={first.message?.subject}
        >
          {first.message?.subject} · {first.files.length} files
          {first.files.some(hasPriorWork) ? " · includes earlier work" : ""}
        </Button>
      )}
    </div>
  );
}

/** A compact entry into the feature-owned review workspace; no nested detail. */
export function ProposalsSection({
  repoId,
  hidden = false,
  onOpen,
  children,
}: ProposalsSectionProps) {
  const list = useProposals(repoId, { enabled: !hidden });
  const first = list.data?.proposals[0];
  if (hidden) return <>{children}</>;
  return (
    <div className="flex h-full min-h-0 flex-col gap-2">
      <Button
        type="button"
        variant="secondary"
        size="sm"
        className="w-full shrink-0 justify-between"
        onClick={() => onOpen("inbox")}
        data-testid="proposal-inbox-open"
      >
        <span>Proposal inbox · {list.data?.openCount ?? 0} open</span>
      </Button>
      {list.error && (
        <div role="alert" data-testid="proposal-inbox-error" className="flex flex-wrap items-center gap-2 px-1 text-xs text-amber-300">
          <span>Proposal inbox is unavailable. Your working changes are still accessible.</span>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={() => void list.refetch()}
            disabled={list.isFetching}
            data-testid="proposal-inbox-retry"
          >
            {list.isFetching ? "Retrying…" : "Retry"}
          </Button>
        </div>
      )}
      {first && (
        <Button
          type="button"
          variant="ghost"
          size="xs"
          className="block w-full min-w-0 shrink-0 truncate text-left text-app-muted-foreground"
          onClick={() => onOpen(first.id)}
          data-testid="proposal-card"
          title={first.message?.subject}
        >
          {first.message?.subject} · {first.files.length} files
          {first.files.some(hasPriorWork) ? " · includes earlier work" : ""}
        </Button>
      )}
      <div className="min-h-0 flex-1">{children}</div>
    </div>
  );
}
