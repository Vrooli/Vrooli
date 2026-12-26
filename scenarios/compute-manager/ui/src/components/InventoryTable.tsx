import { DataTable, type DataTableColumn } from "@vrooli/react-component-library/DataTable/1";
import { Link } from "react-router-dom";
import type { Instance } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { deadline, InstanceDeadline, useDeadlineClock } from "./InstanceDeadline";
import { InstanceStateLabel } from "./InstanceStateLabel";

export type InventoryInstance = Pick<Instance, "id" | "state" | "region" | "size" | "displayName" | "provider" | "expiresAt">;

type InventoryTableProps = {
  instances: InventoryInstance[];
  loading: boolean;
  error?: string;
};

export function InventoryTable({ instances, loading, error }: InventoryTableProps) {
  const { t } = useTranslation();
  const now = useDeadlineClock(instances);
  const columns: DataTableColumn<InventoryInstance>[] = [
    {
      id: "identity",
      header: t(strings.pages.dashboard.identity),
      sortValue: (row) => row.displayName || row.id,
      accessor: (row) => (
        <div className="min-w-0 [overflow-wrap:anywhere]">
          <Link className="font-semibold underline underline-offset-2" to={`/instances/${encodeURIComponent(row.id)}`}>
            <bdi>{row.displayName || row.id}</bdi>
            {row.displayName && row.displayName !== row.id && <bdi className="block text-sm font-normal">{row.id}</bdi>}
          </Link>
          {row.provider && <bdi className="block text-sm text-muted">{row.provider}</bdi>}
        </div>
      ),
    },
    { id: "state", header: t(strings.pages.dashboard.state), accessor: (row) => <InstanceStateLabel provider={row.provider} state={row.state} />, sortValue: (row) => row.state },
    {
      id: "deadline",
      header: t(strings.pages.dashboard.deadline),
      sortValue: (row) => deadline(row) ?? Infinity,
      accessor: (row) => {
        const expires = deadline(row);
        if (!expires) return t(strings.pages.dashboard.unavailable);
        return <InstanceDeadline due={expires} now={now} />;;
      },
    },
    { id: "region", header: t(strings.pages.dashboard.region), accessor: (row) => row.region || t(strings.pages.dashboard.unavailable) },
    { id: "size", header: t(strings.pages.dashboard.size), accessor: (row) => row.size || t(strings.pages.dashboard.unavailable) },
  ];

  return (
    <div data-testid={selectors.pages.dashboardPlaceholder} className="min-w-0 rounded-card border border-border bg-surface p-space-md">
      <p className="sr-only">{t(strings.pages.dashboard.inventoryDescription)}</p>
      <h2 className="text-lg font-semibold">{t(strings.pages.dashboard.inventoryTitle)}</h2>
      {loading && <p role="status" className="mt-space-sm">{t(strings.pages.dashboard.loading)}</p>}
      {error && <p role="alert" className="mt-space-sm text-danger">{error}</p>}
      {!loading && !error && instances.length === 0 && <p className="mt-space-sm text-muted">{t(strings.pages.dashboard.empty)}</p>}
      {!loading && !error && instances.length > 0 && (
        <div className="mt-space-sm overflow-x-auto">
          <DataTable rows={instances} columns={columns} getRowKey={(row) => row.id} caption={t(strings.pages.dashboard.inventoryTitle)} status="success" hideQueryControls hideDensityControl />
        </div>
      )}
    </div>
  );
}
