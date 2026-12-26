import { useInfiniteQuery } from "@tanstack/react-query";
import { ArrowUpRight, ReceiptText } from "lucide-react";
import { useEffect, useRef, useState, type Ref } from "react";
import { Link } from "react-router-dom";

import { listShoppingAcquisitions, type RecordedAcquisition } from "../../api/acquisitions";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { currentPageFragment } from "../../lib/currentPageFragment";
import "./kitchen-acquisitions.css";

const copy = strings.kitchenAcquisitions;

function receiptPath(workspaceId: string, receipt?: string) {
  return "/groceries?" + new URLSearchParams({ workspace: workspaceId, ...(receipt && { receipt }) }).toString();
}

function dateTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : formatDate(date, { dateStyle: "medium", timeStyle: "short" });
}

type IngredientNames = ReadonlyMap<string, string>;

function AcquisitionReceipt({ acquisition, names, workspaceId, receiptRef, showReference }: {
  acquisition: RecordedAcquisition;
  names: IngredientNames;
  workspaceId: string;
  receiptRef?: Ref<HTMLLIElement>;
  showReference: boolean;
}) {
  const { t } = useTranslation();
  const { receipt, stock } = acquisition;
  const when = dateTime(receipt.createdAt);
  const receiptId = receipt.reviewId.replace(/^shopping-review-/, "");
  const reference = showReference ? ` · ${receiptId.length > 16 ? receiptId.slice(0, 8) : receiptId}` : "";
  const stockByLine = new Map(stock.map((row) => [row.lineKey, row]));
  const state = receipt.recoveredAt ? receipt.replacementReviewId ? copy.corrected : copy.reversed : copy.confirmed;
  const label = (line: typeof receipt.lines[number]) => line.label || stockByLine.get(line.lineKey)?.label || names.get(line.itemId) || line.itemId;

  return <li className="kitchen-acquisition-receipt" ref={receiptRef}>
    <div className="kitchen-acquisition-receipt-head">
      <div>
        <h3>{when ? <time dateTime={receipt.createdAt}>{when}</time> : t(copy.purchase)}{reference && <bdi>{reference}</bdi>}</h3>
        <span className="kitchen-acquisition-state" data-active={!receipt.recoveredAt}>{t(state)}</span>
      </div>
      <div className="kitchen-acquisition-receipt-actions">
        <Link to={receiptPath(workspaceId, receipt.reviewId)} data-receipt-link aria-label={t(copy.openReceiptOn, { date: `${when || t(copy.purchase)}${reference}` })}>
          <span>{t(copy.openReceipt)}<ArrowUpRight aria-hidden="true" /></span>
          <ReceiptText className="kitchen-compact-receipt-icon" aria-hidden="true" />
        </Link>
        {receipt.replacementReviewId && <Link to={receiptPath(workspaceId, receipt.replacementReviewId)}>{t(copy.openCorrection)}</Link>}
      </div>
    </div>
    <ul className="kitchen-acquisition-lines">{receipt.lines.map((line) => {
      const balance = stockByLine.get(line.lineKey);
      return <li key={line.lineKey}>
        <div><strong>{label(line)}</strong>
          {!line.omitted && (line.purchaseOnly || line.lineKey.startsWith("manual:")
            ? <small>{t(copy.purchaseOnly)}</small>
            : !balance?.stockEventId
              ? <small>{t(copy.legacy)}</small>
              : balance.beforeAmount && balance.afterAmount
                ? <small>{t(copy.stockTransition, { before: balance.beforeAmount, after: balance.afterAmount, unit: balance.unit })}</small>
                : <small>{t(copy.stockPartial)}</small>)}
        </div>
        <div><strong>{line.omitted ? t(strings.groceries.omitted) : t(strings.kitchen.quantityWithUnit, line)}</strong>
          {!line.omitted && <small>{line.price ? t(strings.groceries.actualPriceValue, { price: line.price }) : t(copy.priceUnknown)}</small>}
        </div>
      </li>;
    })}</ul>
  </li>;
}

type ReceiptStock = RecordedAcquisition["stock"][number];
type IngredientStock = { itemId: string; label: string; row: ReceiptStock };

function stockForLatestAcquisition(acquisitions: RecordedAcquisition[], names: IngredientNames) {
  for (const { receipt, stock } of acquisitions) {
    const stocks = new Map<string, IngredientStock>();
    for (const row of stock) {
      const line = receipt.lines.find((line) => line.lineKey === row.lineKey);
      if (!line || !row.stockEventId || stocks.has(line.itemId)) continue;
      stocks.set(line.itemId, { itemId: line.itemId, row, label: line.label || row.label || names.get(line.itemId) || line.itemId });
    }
    if (stocks.size > 0) return [...stocks.values()];
  }
  return [];
}

function StartingStock({ receipts, stocks }: { receipts: RecordedAcquisition[]; stocks: IngredientStock[] }) {
  const { t } = useTranslation();
  const opening = stocks.flatMap(({ itemId, label }) => {
    for (const { receipt, stock } of receipts) {
      const row = stock.find((candidate) => candidate.stockEventId && receipt.lines.some((line) => line.lineKey === candidate.lineKey && line.itemId === itemId));
      if (row) return row.beforeAmount ? [{ label, itemId, row }] : [];
    }
    return [];
  });
  if (!opening.length) return null;

  return <section className="kitchen-acquisition-opening" aria-label={t(copy.startingStock)}>
    <dl>{opening.map(({ label, itemId, row }) => <div key={itemId}>
      <dt><strong>{t(copy.startingStock)}</strong><span>{label}</span></dt>
      <dd>{t(strings.kitchen.quantityWithUnit, { amount: row.beforeAmount, unit: row.unit })}</dd>
    </div>)}</dl>
  </section>;
}

function StockAfterPurchases({ stocks }: { stocks: IngredientStock[] }) {
  const { t } = useTranslation();
  if (!stocks.length) return null;

  return <section className="kitchen-acquisition-balances" aria-label={t(copy.currentStock)}>
    {stocks.map(({ itemId, row, label }) => {
      const quantity = (amount: string) => amount ? t(strings.kitchen.quantityWithUnit, { amount, unit: row.unit }) : t(strings.kitchen.unknown);
      return <div className="kitchen-acquisition-balance" key={itemId}>
        {stocks.length > 1 && <strong>{label}</strong>}
        <dl aria-label={label}>
          <div><dt>{t(copy.onHandNow)}</dt><dd>{quantity(row.currentAmount)}</dd></div>
          {row.plannedAmount && <div><dt>{t(copy.forPlannedPrep)}</dt><dd>{quantity(row.plannedAmount)}</dd></div>}
          {row.outstandingAmount && row.outstandingAmount !== "0" && <div><dt>{t(copy.outstanding)}</dt><dd>{quantity(row.outstandingAmount)}</dd></div>}
          {row.outstandingAmount === "0" && <div><dt>{t(copy.afterPrep)}</dt><dd>{quantity(row.availableAfterPrep)}</dd></div>}
        </dl>
      </div>;
    })}
  </section>;
}

function PreparationRail({ rows, workspaceId, latestReceipt }: { rows: IngredientStock[]; workspaceId: string; latestReceipt: string }) {
  const { t } = useTranslation();
  const preparationDate = rows.map(({ row }) => row.preparationDate).filter(Boolean).sort()[0];
  const prepPath = preparationDate && "/week?" + new URLSearchParams({ workspace: workspaceId, view: "time-cost", date: preparationDate, start: preparationDate }).toString();
  const planned = rows.filter(({ row }) => row.plannedAmount);
  const needed = planned.filter(({ row }) => row.outstandingAmount && row.outstandingAmount !== "0");
  const covered = planned.length > 0 && planned.every(({ row }) => row.outstandingAmount === "0");
  const groceryPath = receiptPath(workspaceId);
  const nextTripPath = "/groceries?" + new URLSearchParams({ workspace: workspaceId, afterReceipt: latestReceipt }).toString();
  const heading = needed.length ? copy.stillNeededForPrep : covered ? copy.readyForPrep : prepPath ? copy.preparation : strings.groceries.heading;

  return <section className="kitchen-acquisition-preparation" aria-labelledby="kitchen-preparation-heading">
    <h3 id="kitchen-preparation-heading">{t(heading)}</h3>
    {needed.length ? <p>{t(copy.shortPrepHelp)}</p> : prepPath ? <p>{t(copy.prepHelp)}</p> : !rows.length && <p>{t(copy.noLinkedStock)}</p>}
    <div className="kitchen-acquisition-prep-actions">
      {needed.length > 0 && <Link className="kitchen-stock-primary" to={nextTripPath}>{t(copy.recordAnother)}</Link>}
      {prepPath && <Link className={needed.length ? "kitchen-stock-secondary" : "kitchen-stock-primary"} to={prepPath}>{t(copy.reviewPrep)}</Link>}
      {!needed.length && <Link className="kitchen-stock-secondary" to={groceryPath}>{t(copy.openGroceries)}</Link>}
    </div>
  </section>;
}

export function KitchenAcquisitions({ workspaceId, names, stockVersion }: { workspaceId: string; names: IngredientNames; stockVersion: number }) {
  const { t } = useTranslation();
  const olderButton = useRef<HTMLButtonElement>(null);
  const loadedPage = useRef<HTMLLIElement>(null);
  const focusPage = useRef(false);
  const [earlierOpen, setEarlierOpen] = useState(false);
  const query = useInfiniteQuery({
    queryKey: ["kitchen-acquisitions", workspaceId, stockVersion],
    queryFn: ({ pageParam, signal }) => listShoppingAcquisitions(workspaceId, pageParam, signal),
    initialPageParam: "",
    getNextPageParam: (page) => page.nextBeforeReviewId || undefined,
    retry: false,
  });
  const acquisitions = query.data?.pages.flatMap((page) => page.acquisitions) ?? [];
  const [latestAcquisition] = acquisitions;
  const recent = acquisitions.slice(0, 2).reverse();
  const earlier = acquisitions.slice(2).reverse();
  const stock = stockForLatestAcquisition(acquisitions, names);
  const dateCounts = new Map<string, number>();
  for (const { receipt } of acquisitions) {
    const when = dateTime(receipt.createdAt);
    dateCounts.set(when, (dateCounts.get(when) ?? 0) + 1);
  }
  const firstOfNewPage = query.data?.pages.at(-1)?.acquisitions.at(-1)?.receipt.reviewId;

  useEffect(() => {
    if (!focusPage.current || query.isFetchingNextPage) return;
    focusPage.current = false;
    if (!query.isFetchNextPageError && (document.activeElement === olderButton.current || document.activeElement === document.body)) {
      loadedPage.current?.querySelector<HTMLAnchorElement>("[data-receipt-link]")?.focus();
    }
  }, [firstOfNewPage, query.isFetchingNextPage, query.isFetchNextPageError]);

  const renderReceipt = (acquisition: RecordedAcquisition) => <AcquisitionReceipt key={acquisition.receipt.reviewId} acquisition={acquisition} names={names} workspaceId={workspaceId}
    receiptRef={firstOfNewPage === acquisition.receipt.reviewId ? loadedPage : undefined}
    showReference={(dateCounts.get(dateTime(acquisition.receipt.createdAt)) ?? 0) > 1} />;
  const loadEarlier = query.hasNextPage && <button className="kitchen-stock-secondary" type="button" ref={olderButton} aria-disabled={query.isFetchingNextPage} onClick={() => {
    if (query.isFetchingNextPage) return;
    focusPage.current = true;
    setEarlierOpen(true);
    void query.fetchNextPage();
  }}>{t(query.isFetchingNextPage ? copy.loading : copy.loadOlder)}</button>;

  return <section className="kitchen-acquisitions" aria-labelledby="kitchen-acquisitions-heading">
    <header className="kitchen-acquisitions-heading">
      <h2 id="kitchen-acquisitions-heading"><ReceiptText aria-hidden="true" />{t(copy.heading)}</h2>
      {acquisitions.length > 0 && <a className="kitchen-acquisitions-jump" href={currentPageFragment("kitchen-ingredients-heading")}>{t(strings.kitchen.ingredients)}</a>}
    </header>
    {query.isPending && <p role="status">{t(copy.loading)}</p>}
    {query.isError && <p role="alert">{t(copy.loadError)}</p>}
    {query.isError && !acquisitions.length && <button type="button" className="kitchen-stock-secondary" onClick={() => void query.refetch()}>{t(copy.retry)}</button>}
    {query.isSuccess && !acquisitions.length && <p>{t(copy.empty)}</p>}
    {latestAcquisition && <div className="kitchen-acquisition-columns">
      <div>
        <StartingStock receipts={recent} stocks={stock} />
        <ol className="kitchen-acquisition-list">{recent.map(renderReceipt)}</ol>
        <StockAfterPurchases stocks={stock} />
        {earlier.length ? <details className="kitchen-acquisition-earlier" open={earlierOpen} onToggle={(event) => setEarlierOpen(event.currentTarget.open)}>
          <summary>{t(copy.earlierReceipts)}</summary>
          {earlierOpen && <>
            <ol className="kitchen-acquisition-list">{earlier.map(renderReceipt)}</ol>
            {loadEarlier}
          </>}
        </details> : loadEarlier}
      </div>
      <PreparationRail rows={stock} workspaceId={workspaceId} latestReceipt={latestAcquisition.receipt.reviewId} />
    </div>}
  </section>;
}
