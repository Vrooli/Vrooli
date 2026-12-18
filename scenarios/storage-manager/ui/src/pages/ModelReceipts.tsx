import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";

import type { ModelReceipt, ModelStorageInventory } from "../api/models";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { Fact, ModelBadge, ReacquireFact } from "./ModelFacts";
import { displayBytes, displayTime, modelStatusKeys } from "./modelDisplay";


export function ModelReceipts({ receipts, sources }: { receipts: ModelReceipt[]; sources: NonNullable<ModelStorageInventory["receipt_sources"]> }) {
  const { t } = useTranslation();

  return (
    <section aria-labelledby="model-receipts" className="space-y-4">
      <h3 id="model-receipts" className="text-xl font-semibold">{t(strings.models.receipts)}</h3>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t(strings.models.receiptCoverage)}</CardTitle>
        </CardHeader>
        <CardContent>
          {sources.length > 0 ? (
            <ul className="space-y-3 text-sm">
              {sources.map((source) => (
                <li key={source.owner}>
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="break-all font-medium">{source.owner}</p>
                    <ModelBadge tone={source.status === "observed" ? "success" : "warning"}>{t(modelStatusKeys[source.status])}</ModelBadge>
                  </div>
                  {source.evidence && <p className="mt-1 break-words text-app-muted-foreground">{source.evidence}</p>}
                </li>
              ))}
            </ul>
          ) : <p className="text-sm text-app-muted-foreground">{t(strings.models.unknown)}</p>}
        </CardContent>
      </Card>
      {receipts.length > 0 ? (
        <ol className="grid gap-3 lg:grid-cols-2">
          {receipts.map((receipt) => <ReceiptCard key={JSON.stringify([receipt.owner, receipt.id, receipt.model, receipt.at, receipt.outcome])} receipt={receipt} />)}
        </ol>
      ) : <EmptyState title={t(strings.models.noReceipts)} description={t(strings.models.noReceiptsDescription)} />}
    </section>
  );
}

function ReceiptCard({ receipt }: { receipt: ModelReceipt }) {
  const { t } = useTranslation();
  const status = receipt.outcome === "evicted" ? "removed" : receipt.outcome;
  const outcomeKey = status === "removed" || status === "skipped" || status === "failed" || status === "evicting"
    ? modelStatusKeys[status]
    : undefined;
  return (
    <li className="min-w-0">
      <Card className="h-full">
        <CardHeader>
          <div className="flex flex-wrap items-start justify-between gap-2">
            <CardTitle className="min-w-0 break-words text-base">{receipt.model}</CardTitle>
            <ModelBadge tone={status === "removed" ? "success" : status === "failed" ? "danger" : "neutral"}>
              {outcomeKey ? t(outcomeKey) : status || t(strings.models.unknown)}
            </ModelBadge>
          </div>
          <p className="break-words text-sm text-app-muted-foreground">{receipt.owner} · {displayTime(receipt.at) ?? t(strings.models.unknown)}</p>
        </CardHeader>
        <CardContent className="space-y-2 text-sm">
          {receipt.reason && <p className="break-words">{receipt.reason}</p>}
          {receipt.error && <p className="break-words text-app-danger">{receipt.error}</p>}
          <dl className="grid grid-cols-2 gap-3">
            <Fact label={t(strings.models.receiptBytes)} value={displayBytes(receipt.bytes)} />
            <Fact label={t(strings.models.bytesBasis)} value={receipt.bytes_basis} />
          </dl>
          {Boolean(receipt.id || receipt.digest || receipt.reacquire?.length) && (
            <details className="space-y-2">
              <summary className="cursor-pointer text-app-muted-foreground">{t(strings.models.receiptDetails)}</summary>
              <dl className="space-y-2">
                {receipt.id && <Fact label={t(strings.models.receiptID)} value={<code>{receipt.id}</code>} />}
                {receipt.digest && <Fact label={t(strings.models.digest)} value={<code>{receipt.digest}</code>} />}
                <ReacquireFact command={receipt.reacquire} exact={receipt.reacquire_exact} />
              </dl>
            </details>
          )}
        </CardContent>
      </Card>
    </li>
  );
}
