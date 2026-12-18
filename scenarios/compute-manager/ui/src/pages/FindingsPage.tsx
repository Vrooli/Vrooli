import { DataTable, type DataTableColumn } from "@vrooli/react-component-library/DataTable/1";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { FindingDetail, FindingTarget, findingLabel, useOpenFindings } from "../components/ProviderFindings";

import type { Finding } from "@vrooli/proto-types/compute-manager/v1/reconcile/reconcile_pb";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";

export function FindingsPage() {
  const { t } = useTranslation();
  const findings = useOpenFindings();
  const rows = findings.data?.findings ?? [];
  const status = findings.isError ? "request-error" : findings.isPending ? "loading" : "success";
  const columns: DataTableColumn<Finding>[] = [
    { id: "kind", header: t(strings.pages.findings.kind), accessor: (row) => t(findingLabel(row.kind)) },
    { id: "provider", header: t(strings.pages.findings.providerInstance), accessor: (row) => <FindingTarget row={row} /> },
    { id: "detail", header: t(strings.pages.findings.detail), accessor: (row) => <FindingDetail row={row} /> },
  ];
  return <section data-testid={selectors.pages.findings} className="flex flex-col gap-space-md" aria-labelledby="findings-heading"><PageHeader headingId="findings-heading" title={t(strings.pages.findings.title)} description={t(strings.pages.findings.description)} /><DataTable rows={rows} columns={columns} getRowKey={(row) => row.id} caption={t(strings.pages.findings.title)} status={status} errorMessage={t(strings.pages.findings.error)} emptyMessage={t(strings.pages.findings.empty)} /></section>;
}
