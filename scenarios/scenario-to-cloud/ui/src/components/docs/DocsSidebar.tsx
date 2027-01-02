import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useState } from "react";
import { ChevronDown, ChevronRight, FileText, Search } from "lucide-react";
import { cn } from "../../lib/utils";
import { selectors } from "../../consts/selectors";
import type { DocsManifest } from "../../hooks/useDocs";

interface DocsSidebarProps {
  manifest: DocsManifest | undefined;
  selectedPath: string | null;
  onSelectDoc: (path: string) => void;
  searchQuery: string;
  onSearchChange: (query: string) => void;
}

export function DocsSidebar({
  manifest,
  selectedPath,
  onSelectDoc,
  searchQuery,
  onSearchChange
}: DocsSidebarProps) {
  const [expandedSections, setExpandedSections] = useState<Set<string>>(
    new Set(manifest?.sections.map((s) => s.id) ?? [])
  );

  const toggleSection = (sectionId: string) => {
    setExpandedSections((prev) => {
      const next = new Set(prev);
      if (next.has(sectionId)) {
        next.delete(sectionId);
      } else {
        next.add(sectionId);
      }
      return next;
    });
  };

  // Filter documents based on search query
  const filteredSections = manifest?.sections
    .map((section) => {
      if (!searchQuery.trim()) return section;

      const query = searchQuery.toLowerCase();
      const filteredDocs = section.documents.filter(
        (doc) =>
          doc.title.toLowerCase().includes(query) ||
          doc.path.toLowerCase().includes(query)
      );

      return { ...section, documents: filteredDocs };
    })
    .filter((section) => section.documents.length > 0);

  return (
    <aside
      className="w-64 shrink-0 rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-900)]/50 p-4"
      data-testid={selectors.docs.sidebar}
    >
      {/* Search */}
      <div className="relative mb-4">
        <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[color:var(--color-neutral-slate-500)]" />
        <RclInput
          className="w-full rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-contrast-dark)]/30 pl-9 pr-3 py-2 text-sm text-[color:var(--color-contrast-light)] placeholder-[color:var(--color-neutral-slate-500)] focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-400)]"
          placeholder="Search docs..."
          value={searchQuery}
          onChange={(e) => onSearchChange(e.target.value)}
          data-testid={selectors.docs.searchInput}
        />
      </div>

      {/* Navigation */}
      <nav className="space-y-2">
        {!manifest && (
          <p className="text-sm text-[color:var(--color-neutral-slate-400)] p-2">Loading documentation...</p>
        )}

        {filteredSections?.map((section) => (
          <div key={section.id}>
            <RclButton
              type="button"
              onClick={() => toggleSection(section.id)}
              className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-sm font-medium text-[color:var(--color-neutral-slate-200)] hover:bg-[color:var(--color-contrast-light)]/5"
            >
              {expandedSections.has(section.id) ? (
                <ChevronDown className="h-4 w-4 text-[color:var(--color-neutral-slate-400)]" />
              ) : (
                <ChevronRight className="h-4 w-4 text-[color:var(--color-neutral-slate-400)]" />
              )}
              {section.title}
              {section.visibility === "developers-only" && (
                <span className="ml-auto text-[10px] uppercase text-[color:var(--color-neutral-slate-500)]">Dev</span>
              )}
            </RclButton>

            {expandedSections.has(section.id) && (
              <div className="ml-4 mt-1 space-y-1">
                {section.documents.map((doc) => (
                  <RclButton
                    key={doc.path}
                    type="button"
                    onClick={() => onSelectDoc(doc.path)}
                    className={cn(
                      "flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-sm transition",
                      selectedPath === doc.path
                        ? "bg-[color:var(--color-primary-blue-400)]/10 text-[color:var(--color-primary-blue-400)]"
                        : "text-[color:var(--color-neutral-slate-400)] hover:bg-[color:var(--color-contrast-light)]/5 hover:text-[color:var(--color-contrast-light)]"
                    )}
                  >
                    <FileText className="h-4 w-4" />
                    {doc.title}
                  </RclButton>
                ))}
              </div>
            )}
          </div>
        ))}

        {searchQuery && filteredSections?.length === 0 && (
          <p className="text-sm text-[color:var(--color-neutral-slate-400)] p-2">
            No documents match "{searchQuery}"
          </p>
        )}
      </nav>
    </aside>
  );
}
