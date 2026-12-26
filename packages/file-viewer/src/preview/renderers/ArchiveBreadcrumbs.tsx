import { useEffect, useRef } from "react";
import { ChevronRight } from "lucide-react";

import { useFileViewerText } from "../../i18n/context.js";
import { strings } from "../../i18n/strings.js";
import { viewerBreadcrumbClass, viewerBreadcrumbCurrentClass } from "./ViewerControls.js";

export function ArchiveBreadcrumbs({ folder, onNavigate }: { folder: string; onNavigate?: (folder: string) => void }) {
  const { t } = useFileViewerText(), c = strings.archivePreview;
  const parts = folder.split("/").filter(Boolean);
  const navigation = useRef<HTMLDivElement>(null);
  useEffect(() => { navigation.current?.querySelector("[aria-current=location]")?.scrollIntoView({ block: "nearest", inline: "end" }); }, [folder]);
  const buttonClass = viewerBreadcrumbClass;
  return (
    <div ref={navigation} role="group" aria-label={t(c.location)} data-testid="archive-breadcrumbs" className="flex min-h-8 min-w-0 flex-1 items-center gap-0.5 overflow-x-auto whitespace-nowrap text-xs [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      {parts.length === 0
        ? <span aria-current="location" className={viewerBreadcrumbCurrentClass}>{t(c.archive)}</span>
        : <button type="button" onClick={() => { onNavigate?.(""); }} className={buttonClass}>{t(c.archive)}</button>}
      {parts.map((part, index) => {
        const path = parts.slice(0, index + 1).join("/");
        const current = index === parts.length - 1;
        return <span key={path} className="flex min-w-0 shrink-0 items-center gap-0.5">
          <ChevronRight aria-hidden="true" className="h-3 w-3 shrink-0 text-fv-text-faint rtl:rotate-180" />
          {current
            ? <span aria-current="location" className={`${viewerBreadcrumbCurrentClass} max-w-52`} title={path}><bdi>{part}</bdi></span>
            : <button type="button" onClick={() => { onNavigate?.(path); }} className={`${buttonClass} max-w-52 truncate`} title={path}><bdi>{part}</bdi></button>}
        </span>;
      })}
    </div>
  );
}
