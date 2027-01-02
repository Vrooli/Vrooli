import { InventoryPage } from "../../components/ui/InventoryPage";
import { useState } from "react";
import { Input } from "@vrooli/react-component-library/Input/1";
import type { IngressEntry } from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";

import { Button } from "@vrooli/react-component-library/Button/2";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import {
  ownershipStateLabel,
  ownershipStateTone,
  ingressSourceLabel,
} from "./labels";
import { Table } from "@vrooli/react-component-library/Table/1";

interface IngressDriftTableProps {
  entries: readonly IngressEntry[];
  actionPending: boolean;
  onAdopt: (hostname: string) => void;
  onIgnore: (hostname: string) => void;
  onPrune: (hostname: string) => void;
}

/** Accessible, action-oriented drift inventory for the governance surface. */
export function IngressDriftTable({
  entries,
  actionPending,
  onAdopt,
  onIgnore,
  onPrune,
}: IngressDriftTableProps) {
  const { t } = useTranslation();

  const [search, setSearch] = useState("");
  const term = search.trim().toLowerCase();
  const matches = entries.filter((entry) =>
    [
      entry.hostname,
      entry.serviceTarget,
      t(ownershipStateLabel(entry.state)),
      t(ingressSourceLabel(entry.source)),
    ].some((value) => value.toLowerCase().includes(term)),
  );
  return (
    <>
      <label className="flex flex-col gap-1 text-sm">
        {t(strings.drift.searchLabel)}
        <Input
          type="search"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      </label>
      {!matches.length && <p role="status">{t(strings.remote.noMatches)}</p>}
      <InventoryPage rows={matches} key={term}>
        {(visible) => (
          <div className="overflow-x-auto rounded-panel border border-app-border">
            <Table
              mode="semantic"
              data-testid={selectors.drift.table}
              className="w-full text-left text-sm"
            >
              <caption className="sr-only">{t(strings.drift.heading)}</caption>
              <thead className="border-b border-app-border bg-app-surface-muted text-xs uppercase text-app-muted-foreground">
                <tr>
                  <th scope="col" className="px-3 py-2">
                    {t(strings.drift.colHostname)}
                  </th>
                  <th scope="col" className="px-3 py-2">
                    {t(strings.drift.colTarget)}
                  </th>
                  <th scope="col" className="px-3 py-2">
                    {t(strings.drift.colState)}
                  </th>
                  <th scope="col" className="px-3 py-2">
                    {t(strings.drift.colSource)}
                  </th>
                  <th scope="col" className="px-3 py-2">
                    {t(strings.drift.colActions)}
                  </th>
                </tr>
              </thead>
              <tbody>
                {visible.map((entry) => (
                  <tr
                    key={entry.hostname}
                    data-testid={selectors.drift.row}
                    className="border-b border-app-border last:border-0"
                  >
                    <th
                      scope="row"
                      data-testid={selectors.drift.hostname}
                      className="px-3 py-2 text-left font-medium"
                    >
                      {entry.hostname}
                    </th>
                    <td
                      data-testid={selectors.drift.target}
                      className="px-3 py-2 text-app-muted-foreground"
                    >
                      {entry.serviceTarget || "—"}
                    </td>
                    <td className="px-3 py-2">
                      <StatusBadge
                        tone={ownershipStateTone(entry.state)}
                        data-testid={selectors.drift.stateBadge}
                      >
                        {t(ownershipStateLabel(entry.state))}
                      </StatusBadge>
                    </td>
                    <td className="px-3 py-2">
                      <StatusBadge
                        tone="neutral"
                        data-testid={selectors.drift.sourceBadge}
                      >
                        {t(ingressSourceLabel(entry.source))}
                      </StatusBadge>
                    </td>
                    <td className="px-3 py-2">
                      <div className="flex flex-wrap gap-2">
                        <Button
                          variant="outline"
                          data-testid={selectors.drift.adoptButton({
                            hostname: entry.hostname,
                          })}
                          disabled={actionPending}
                          onClick={() => onAdopt(entry.hostname)}
                          shape="square"
                          size="lg"
                        >
                          {t(strings.drift.adoptButton)}
                        </Button>
                        <Button
                          variant="outline"
                          data-testid={selectors.drift.ignoreButton({
                            hostname: entry.hostname,
                          })}
                          disabled={actionPending}
                          onClick={() => onIgnore(entry.hostname)}
                          shape="square"
                          size="lg"
                        >
                          {t(strings.drift.ignoreButton)}
                        </Button>
                        <Button
                          variant="outline"
                          data-testid={selectors.drift.pruneButton({
                            hostname: entry.hostname,
                          })}
                          disabled={actionPending}
                          onClick={() => onPrune(entry.hostname)}
                          shape="square"
                          size="lg"
                        >
                          {t(strings.drift.pruneButton)}
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        )}
      </InventoryPage>
    </>
  );
}
