import { useState } from "react";
import type { TFunction } from "i18next";
import { Copy } from "lucide-react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";
import { buildPairApprovalCommand } from "./commands";
import { useApprovePairingMutation, usePairingRequestsQuery } from "./queries";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";


function presetLabel(name: string, t: TFunction): string {
  switch (name) {
    case "inventory":
      return t(strings.fleet.pairing.permissionInventory);
    case "read-only":
      return t(strings.fleet.pairing.permissionReadOnly);
    case "operate":
      return t(strings.fleet.pairing.permissionOperate);
    case "full-control":
      return t(strings.fleet.pairing.permissionFull);
    default:
      return name;
  }
}

/**
 * Owner-side approval for request/approve pairing. The request id is not a
 * credential: approval still requires the key-derived words shown by the
 * joining machine. Permission choices come from the server's catalog-derived
 * levels. A broader grant always requires an explicit selection.
 */
export function PendingPairingPanel() {
  const { t } = useTranslation();
  const query = usePairingRequestsQuery();
  const approve = useApprovePairingMutation();
  const [selectedPreset, setSelectedPreset] = useState<Record<string, string>>({});
  const [confirmed, setConfirmed] = useState<Record<string, boolean>>({});
  const [sameComputer, setSameComputer] = useState<Record<string, boolean>>({});
  const [copiedCommand, setCopiedCommand] = useState<string | null>(null);

  const presets = query.data?.presets ?? [];
  const options = presets.map(({ name }) => ({ value: name, label: presetLabel(name, t) }));

  if (query.isLoading || (query.data?.requests.length ?? 0) === 0) return null;

  return (
    <section
      data-testid={selectors.fleet.pairingRequests.panel}
      aria-labelledby="fleet-pairing-requests-heading"
      className="mt-3 rounded-panel border border-app-warning/40 bg-app-warning/10 p-4"
    >
      <h3 id="fleet-pairing-requests-heading" className="text-sm font-semibold text-app-foreground">
        {t(strings.fleet.pairing.requestsHeading)}
      </h3>
      <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.fleet.pairing.requestsDescription)}</p>

      <ul className="mt-3 flex flex-col gap-3">
        {(query.data?.requests ?? []).map((request) => {
          const chosen = selectedPreset[request.id] ?? "inventory";
          const preset = presets.find((candidate) => candidate.name === chosen);
          const presetName = preset?.name ?? "";
          const hasGrant = preset?.scopes.length && preset.scopes.every((scope) =>
            presetName === "inventory"
              ? scope.endsWith(":read") && !scope.includes("*")
              : scope.trim().length > 0,
          );
          const isConfirmed = confirmed[request.id] === true;
          const isPending = approve.isPending && approve.variables.requestId === request.id;
          const approvalCommand = buildPairApprovalCommand(
            request.id,
            request.confirmationWords,
            hasGrant ? presetName : "",
          );
          const copyApprovalCommand = () => {
            const clipboard = navigator.clipboard as Clipboard | undefined;
            if (!clipboard || !approvalCommand) return;
            void clipboard.writeText(approvalCommand).then(() => {
              setCopiedCommand(request.id);
              window.setTimeout(() => setCopiedCommand((current) => (current === request.id ? null : current)), 1500);
            });
          };
          return (
            <li
              key={request.id}
              data-testid={selectors.fleet.pairingRequests.row({ id: request.id })}
              className="rounded-control border border-app-border bg-app-background p-3"
            >
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div>
                  <p className="text-sm font-medium text-app-foreground">
                    {t(strings.fleet.pairing.requestName)}: {request.name || request.id}
                  </p>
                  <p className="text-xs text-app-muted-foreground">
                    {t(strings.fleet.pairing.requestPlatform)}: {request.os || "unknown"} / {request.arch || "unknown"}
                    {request.endpoint ? ` · ${request.endpoint}` : ""}
                  </p>
                  <p className="text-xs text-app-muted-foreground">
                    {t(strings.fleet.pairing.requestId)}:{" "}
                    <code
                      data-testid={selectors.fleet.pairingRequests.id({ id: request.id })}
                      className="break-all font-mono text-app-foreground"
                    >
                      {request.id}
                    </code>
                  </p>
                </div>
                <code
                  data-testid={selectors.fleet.pairingRequests.words({ id: request.id })}
                  className="rounded-control bg-app-surface px-2 py-1 font-mono text-sm font-semibold tracking-wide text-app-foreground"
                >
                  {request.confirmationWords.join(" ") || "—"}
                </code>
              </div>

              <p className="mt-2 text-xs text-app-muted-foreground">{t(strings.fleet.pairing.confirmationHelp)}</p>

              <div className="mt-3 flex flex-col gap-2 rounded-control border border-app-border bg-app-surface p-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="text-xs font-medium text-app-foreground">
                    {t(strings.fleet.pairing.approvalCommandHeading)}
                  </p>
                  <Button
                    type="button"
                    size="sm"
                    variant="secondary"
                    data-testid={selectors.fleet.pairingRequests.approvalCommandCopy({ id: request.id })}
                    disabled={!approvalCommand}
                    onClick={copyApprovalCommand}
                  >
                    <Copy aria-hidden="true" className="mr-1 h-3.5 w-3.5" />
                    {copiedCommand === request.id
                      ? t(strings.fleet.pairing.copiedApprovalCommand)
                      : t(strings.fleet.pairing.copyApprovalCommand)}
                  </Button>
                </div>
                <pre
                  data-testid={selectors.fleet.pairingRequests.approvalCommand({ id: request.id })}
                  className="min-w-0 overflow-x-auto whitespace-pre-wrap break-words font-mono text-[0.7rem] text-app-foreground"
                >
                  {approvalCommand}
                </pre>
                <p className="text-[0.65rem] text-app-muted-foreground">
                  {t(strings.fleet.pairing.approvalCommandHelp)}
                </p>
              </div>

              <div className="mt-3 grid gap-2 sm:grid-cols-2">
                <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
                  {t(strings.fleet.pairing.permissionLabel)}
                  <RclSelect options={presetName || !options.length ? options : [{ value: "", label: t(strings.fleet.pairing.choosePermission) }, ...options]}
                    data-testid={selectors.fleet.pairingRequests.preset({ id: request.id })}
                    className="h-9 rounded-control border border-app-border bg-app-surface px-2 text-sm text-app-foreground"
                    value={presetName}
                    onValueChange={(selectedValue) => setSelectedPreset((current) => ({ ...current, [request.id]: selectedValue }))}
                    disabled={isPending || !options.length}
                  />
                </label>
                <div className="text-xs text-app-muted-foreground">
                  <p>{preset?.description}</p>
                </div>
              </div>

              <RclCheckbox className="mt-3 flex items-start gap-2 text-xs text-app-foreground" label={<>{t(strings.fleet.pairing.wordsMatch)}</>} data-testid={selectors.fleet.pairingRequests.wordsMatch({ id: request.id })} checked={isConfirmed} onChange={(event) => setConfirmed((current) => ({ ...current, [request.id]: event.target.checked }))} disabled={isPending} />

              {request.looksLikeNodeId ? (
                <RclCheckbox className="mt-2 flex items-start gap-2 text-xs text-app-foreground" label={<>{t(strings.fleet.pairing.sameComputer, { name: request.looksLikeNodeName || request.looksLikeNodeId })}</>} data-testid={selectors.fleet.pairingRequests.sameComputer({ id: request.id })} checked={sameComputer[request.id] === true} onChange={(event) => setSameComputer((current) => ({ ...current, [request.id]: event.target.checked }))} disabled={isPending} />
              ) : null}

              <div className="mt-3 flex flex-wrap gap-2">
                <Button
                  type="button"
                  size="sm"
                  data-testid={selectors.fleet.pairingRequests.approve({ id: request.id })}
                  disabled={!isConfirmed || !approvalCommand || isPending}
                  onClick={() => approve.mutate({ requestId: request.id, approve: true, scopes: preset?.scopes, confirmationWords: request.confirmationWords, sameComputerAsNodeId: sameComputer[request.id] ? request.looksLikeNodeId : "" })}
                >
                  {isPending ? t(strings.fleet.pairing.approving) : t(strings.fleet.pairing.approve)}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  data-testid={selectors.fleet.pairingRequests.reject({ id: request.id })}
                  disabled={isPending}
                  onClick={() => approve.mutate({ requestId: request.id, approve: false })}
                >
                  {isPending ? t(strings.fleet.pairing.rejecting) : t(strings.fleet.pairing.reject)}
                </Button>
              </div>
              {approve.error && approve.variables.requestId === request.id ? (
                <p data-testid={selectors.fleet.pairingRequests.error({ id: request.id })} role="alert" className="mt-2 text-xs text-app-danger">
                  {errorMessage(approve.error, t)}
                </p>
              ) : null}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
