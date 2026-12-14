import { BookOpen, Bot, FileText, GitCommitHorizontal, List, type LucideIcon } from "lucide-react";
import type { ReleaseSource } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";

const sourceIcons: Record<string, LucideIcon> = {
  facts: List,
  commit: GitCommitHorizontal,
  commits: GitCommitHorizontal,
  commit_series: GitCommitHorizontal,
  session: Bot,
  sessions: Bot,
  journal: BookOpen,
  plan: BookOpen,
};

export function SourceEvidence({ source }: { source: ReleaseSource }) {
  const Icon = sourceIcons[source.kind] ?? FileText;
  const name = source.title || source.reference || source.id;
  const reference = source.reference !== name ? source.reference : "";
  const heading = <span className="break-all font-mono text-xs text-slate-200">{name}</span>;
  return (
    <div className="flex min-w-0 flex-1 items-start gap-1.5">
      <Icon aria-hidden="true" className="mt-0.5 h-3.5 w-3.5 shrink-0 text-app-muted-foreground" />
      <div className="min-w-0 flex-1">
        {reference || source.excerpt ? (
          <details>
            <summary className="cursor-pointer rounded text-xs text-sky-300 hover:text-sky-200">{heading}</summary>
            {reference && <p className="mt-1 break-all font-mono text-[11px] text-app-muted-foreground">{reference}</p>}
            {source.excerpt && <blockquote className="my-2 whitespace-pre-wrap border-l-2 border-slate-600 pl-2 text-xs leading-relaxed text-slate-300 [overflow-wrap:anywhere]">{source.excerpt}</blockquote>}
          </details>
        ) : heading}
        {source.detail && <p className="mt-0.5 text-[11px] leading-relaxed text-app-muted-foreground [overflow-wrap:anywhere]">{source.detail}</p>}
      </div>
    </div>
  );
}
