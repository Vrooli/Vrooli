import { useMemo, useState } from "react";
import { Table as RclTable } from "@vrooli/react-component-library/Table/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { ArrowDownWideNarrow, ArrowUpNarrowWide, Search } from "lucide-react";
import { Button } from '@vrooli/react-component-library/Button/2';
import { Skeleton } from "../components/ui/LoadingStates";
import { HelpDialog } from "../components/ui/HelpDialog";

interface ResourceStatus {
  resource_name: string;
  secrets_total: number;
  secrets_found: number;
  secrets_missing: number;
  secrets_optional: number;
  health_status: string;
  last_checked: string;
}

interface ResourceTableProps {
  resourceStatuses: ResourceStatus[];
  isLoading: boolean;
  onOpenResource: (resourceName: string) => void;
}

type SortKey = "name" | "missing" | "total";

export const ResourceTable = ({ resourceStatuses, isLoading, onOpenResource }: ResourceTableProps) => {
  const [search, setSearch] = useState("");
  const [sortKey, setSortKey] = useState<SortKey>("missing");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("desc");
  const [showActionableOnly, setShowActionableOnly] = useState(false);

  const filtered = useMemo(() => {
    const term = search.toLowerCase();
    return resourceStatuses
      .filter((status) => {
        if (!status.resource_name.toLowerCase().includes(term)) return false;
        if (showActionableOnly && status.secrets_missing === 0) return false;
        return true;
      })
      .sort((a, b) => {
        const dir = sortDir === "asc" ? 1 : -1;
        if (sortKey === "name") {
          return dir * a.resource_name.localeCompare(b.resource_name);
        }
        if (sortKey === "missing") {
          return dir * (a.secrets_missing - b.secrets_missing);
        }
        return dir * (a.secrets_total - b.secrets_total);
      });
  }, [resourceStatuses, search, sortDir, sortKey, showActionableOnly]);

  const toggleSort = (key: SortKey) => {
    if (sortKey === key) {
      setSortDir((dir) => (dir === "asc" ? "desc" : "asc"));
    } else {
      setSortKey(key);
      setSortDir("desc");
    }
  };

  const renderSortIcon = (key: SortKey) => {
    if (sortKey !== key) return <ArrowDownWideNarrow className="h-4 w-4 text-app-foreground/40" />;
    return sortDir === "asc" ? (
      <ArrowUpNarrowWide className="h-4 w-4 text-app-foreground/40" />
    ) : (
      <ArrowDownWideNarrow className="h-4 w-4 text-app-foreground/40" />
    );
  };

  return (
    <section id="anchor-resources" className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 p-6">
      <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-app-success">Per Resource</p>
          <div className="flex items-center gap-2">
            <p className="text-2xl font-semibold text-app-foreground">All resources, searchable and sortable</p>
            <HelpDialog title="How resource secrets are defined">
              <p>
                Each resource declares credential descriptors in <code>resource.json</code>. A descriptor supplies the
                backend-neutral logical identity, field, process injection name, and operator-facing metadata; it never
                contains metadata only; values and storage paths are never returned.
              </p>
              <p>
                To add a credential, update <code>resources/&lt;resource&gt;/resource.json</code> through the approved
                manifest workflow, then provision its declared identity through onboarding or <code>vrooli credentials provision</code>.
                The dashboard reads metadata-safe status only.
              </p>
            </HelpDialog>
          </div>
          <p className="text-sm text-app-foreground/60">Includes healthy resources so you can confirm full coverage.</p>
        </div>
        <div className="flex flex-col gap-2 md:flex-row md:items-center md:gap-3">
          <div className="relative w-full max-w-xs">
            <RclInput
              type="text"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Search resources"
              className="w-full rounded-2xl border border-app-foreground/10 bg-app-background/30 px-3 py-2 pr-10 text-sm text-app-foreground placeholder:text-app-foreground/40"
            />
            <Search className="pointer-events-none absolute right-3 top-2.5 h-4 w-4 text-app-foreground/40" />
          </div>
          <Button variant="secondary" size="sm" onClick={() => setShowActionableOnly((v) => !v)} style={({ background: "transparent" })}>
            {showActionableOnly ? "Show all" : "Only action needed"}
          </Button>
        </div>
      </div>

      <div className="mt-4 overflow-hidden rounded-2xl border border-app-foreground/10">
        <RclTable className="min-w-full divide-y divide-app-foreground/10 text-sm">
          <thead className="bg-app-background/30 text-app-foreground/60">
            <tr>
              <th className="px-3 py-2 text-left">
                <RclButton className="flex items-center gap-2" onClick={() => toggleSort("name")}>
                  Resource {renderSortIcon("name")}
                </RclButton>
              </th>
              <th className="px-3 py-2 text-left">
                <RclButton className="flex items-center gap-2" onClick={() => toggleSort("missing")}>
                  Missing {renderSortIcon("missing")}
                </RclButton>
              </th>
              <th className="px-3 py-2 text-left">
                <RclButton className="flex items-center gap-2" onClick={() => toggleSort("total")}>
                  Total secrets {renderSortIcon("total")}
                </RclButton>
              </th>
              <th className="px-3 py-2 text-left">Health</th>
              <th className="px-3 py-2 text-left">Last checked</th>
              <th className="px-3 py-2 text-left">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-app-foreground/10">
            {isLoading ? (
              <tr>
                <td colSpan={6} className="px-3 py-4">
                  <Skeleton className="h-10 w-full" variant="text"  />
                </td>
              </tr>
            ) : filtered.length === 0 ? (
              <tr>
                <td colSpan={6} className="px-3 py-4 text-center text-sm text-app-foreground/60">
                  No resources found. If you expect more entries, ensure the API returns resources with zero secrets.
                </td>
              </tr>
            ) : (
              filtered.map((status) => {
                const healthy = status.secrets_missing === 0;
                return (
                  <tr key={status.resource_name} className="bg-app-background/20">
                    <td className="px-3 py-2 font-semibold text-app-foreground">{status.resource_name}</td>
                    <td className="px-3 py-2 text-app-warning">{status.secrets_missing}</td>
                    <td className="px-3 py-2 text-app-foreground/80">
                      {status.secrets_found}/{status.secrets_total}
                    </td>
                    <td className="px-3 py-2">
                      <span
                        className={`rounded-full border px-2 py-0.5 text-[11px] uppercase tracking-[0.2em] ${
                          healthy ? "border-app-success/50 text-app-success" : "border-app-warning/50 text-app-warning"
                        }`}
                      >
                        {healthy ? "Healthy" : "Action needed"}
                      </span>
                    </td>
                    <td className="px-3 py-2 text-xs text-app-foreground/60">
                      {status.last_checked ? new Date(status.last_checked).toLocaleString() : "—"}
                    </td>
                    <td className="px-3 py-2">
                      <Button variant="secondary" size="sm" onClick={() => onOpenResource(status.resource_name)} style={({ background: "transparent" })}>
                        Open
                      </Button>
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </RclTable>
      </div>
    </section>
  );
};
