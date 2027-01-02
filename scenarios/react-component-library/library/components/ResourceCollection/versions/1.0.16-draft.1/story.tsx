import type { DataTableColumn, DataTableFilter } from "@vrooli/react-component-library/DataTable/1";

import { ResourceCollection, type ResourceCollectionProps } from "./ResourceCollection";

interface ResourceRow {
  id: string;
  name: string;
  owner: string;
  status: string;
  updated: string;
  health: number;
}

type StoryProps = {
  args: Omit<
    ResourceCollectionProps<ResourceRow>,
    "columns" | "getRowKey" | "filters" | "onRetry" | "onRefresh" | "onNavigate" | "onExport"
  >;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** Column renderers and row predicates are functions, which args cannot carry. */
const columns: Array<DataTableColumn<ResourceRow>> = [
  {
    id: "name",
    header: "Resource",
    accessor: (row) => <strong>{row.name}</strong>,
    sortValue: (row) => row.name,
  },
  { id: "owner", header: "Owner", accessor: (row) => row.owner, sortValue: (row) => row.owner },
  { id: "status", header: "Status", accessor: (row) => row.status, sortValue: (row) => row.status },
  {
    id: "updated",
    header: "Updated",
    accessor: (row) => row.updated,
    sortValue: (row) => row.updated,
  },
  {
    id: "health",
    header: "Health",
    accessor: (row) => `${row.health}%`,
    sortValue: (row) => row.health,
  },
];

const filters: Array<DataTableFilter<ResourceRow>> = [
  { id: "ready", label: "Ready", predicate: (row) => row.status === "Ready" },
  {
    id: "attention",
    label: "Needs attention",
    predicate: (row) => row.status === "Needs attention",
  },
];

/** The collection with its columns, filters and a logging callback set. */
export function Collection({ args, log }: StoryProps) {
  return (
    <ResourceCollection
      {...args}
      columns={columns}
      filters={filters}
      getRowKey={(row) => row.id}
      onRetry={() => log("retry")}
      onRefresh={() => log("refresh")}
      onNavigate={(row) => log("navigate", row.id)}
      onExport={() => log("export")}
    />
  );
}
