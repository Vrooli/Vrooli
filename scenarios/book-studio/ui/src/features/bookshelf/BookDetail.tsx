import { BookPreview } from "../concepts/BookPreview";
import { ChevronLeft } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Skeleton } from "@vrooli/react-component-library/Skeleton/1";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";

import { editionFileUrl, type BookDetail as Book, type Money, type PortfolioConfig } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useBook, useBookMutations, usePortfolioConfig, useReopenConcept } from "../../hooks/useStudioData";
import { formatCurrency, formatDate, formatNumber } from "../../i18n/format";
import { useTranslation } from "../../i18n";
import { humanizeId, shortId, versionNumber } from "../../lib/bookFormat";
import { Seal } from "../motion/Seal";
import "./bookshelf.css";

function dateLabel(value: string | null | undefined): string {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : formatDate(date, { day: "numeric", month: "short", year: "numeric" });
}

function money(value: Money): string {
  if (value.amount !== null) {
    return value.currency ? formatCurrency(value.amount, value.currency) : formatNumber(value.amount, { maximumFractionDigits: 2 });
  }
  // Mixed currencies have no single total; show each one.
  return Object.entries(value.by_currency ?? {}).map(([currency, amount]) => formatCurrency(amount, currency)).join(" + ");
}

function vocabLabel(items: readonly { id: string; label: string }[] | undefined, id: string | null | undefined): string {
  if (!id) return "";
  return items?.find((item) => item.id === id)?.label ?? humanizeId(id);
}

/**
 * A finished book and what publishing it needs: where it stands, where it is
 * listed, and what has been sold. Figures are only ever what was recorded or
 * imported, and the page says which.
 */
export function BookDetail({ bookKey }: { bookKey: string }) {
  const { t } = useTranslation();
  const book = useBook(bookKey);
  const config = usePortfolioConfig();

  if (book.isPending || config.isPending) {
    return <div className="studio-page" role="status" aria-label={t(strings.book.loading)}><Skeleton className="concept-skeleton-strip" /></div>;
  }
  if (book.isError || config.isError) {
    return (
      <div className="studio-page">
        <Link className="studio-back" to="/bookshelf"><ChevronLeft aria-hidden="true" />{t(strings.studio.sections.bookshelf)}</Link>
        <div className="studio-notice" data-tone="error" role="alert">
          <p>{t(strings.book.loadError)}</p>
          <Button shape="square" variant="secondary" size="sm" onClick={() => { void book.refetch(); void config.refetch(); }}>{t(strings.studio.retry)}</Button>
        </div>
      </div>
    );
  }
  return <BookBody book={book.data} config={config.data} />;
}

function BookBody({ book, config }: { book: Book; config: PortfolioConfig }) {
  const { t } = useTranslation();
  const mutations = useBookMutations(book.key);
  const reopen = useReopenConcept(book.concept_key);
  const [listingNeeded, setListingNeeded] = useState(false);
  const lifecycle = config.lifecycle.filter((item) => item.operator_settable !== false);
  const needsListing = (id: string) => Boolean(config.lifecycle.find((item) => item.id === id)?.requires_listing) && book.listings.length === 0;
  const failure = mutations.patch.isError || mutations.addListing.isError || mutations.removeListing.isError
    || mutations.addSource.isError || mutations.removeSource.isError || mutations.recordEvent.isError || reopen.isError;

  return (
    <article className="studio-page book" aria-labelledby="book-title" data-testid={selectors.book.detail}>
      <Link className="studio-back" to="/bookshelf"><ChevronLeft aria-hidden="true" />{t(strings.studio.sections.bookshelf)}</Link>

      <header className="book-hero">
        <div className="book-hero-cover">
          <BookPreview title={book.title} thumbnail={book.cover} editionId={book.edition_id} alt={t(strings.book.coverAlt, { title: book.title })} />
          <Seal glyph="check" size={52} className="cover-seal" />
        </div>
        <div className="book-hero-copy">
          <p className="slug">
            {(book.book_type ?? book.template_id) && <span>{humanizeId(book.book_type ?? book.template_id)}</span>}
            {book.page_count !== null && <span>{t(strings.concepts.pageCount, { count: book.page_count })}</span>}
            {book.version && <span>{t(strings.concepts.versionShort, { version: versionNumber(book.version) })}</span>}
            <span>{shortId(book.edition_id)}</span>
            <span>{t(strings.book.completedOn, { date: dateLabel(book.completed_at) })}</span>
          </p>
          <h1 id="book-title" className="concept-title">{book.title}</h1>
          {book.subtitle && <p className="concept-subtitle">{book.subtitle}</p>}
          <div className="book-lifecycle">
            <Tabs
              variant="segmented"
              mode="controlled"
              ariaLabel={t(strings.book.lifecycleLabel)}
              active={book.lifecycle}
              onChange={(id) => {
                if (id === book.lifecycle) return;
                if (needsListing(id)) { setListingNeeded(true); return; }
                setListingNeeded(false);
                mutations.patch.mutate({ lifecycle: id });
              }}
              itemTestId={(id) => selectors.book.lifecycle({ id })}
              items={lifecycle.map((item) => ({ id: item.id, label: item.label }))}
            />
            <p className="studio-muted book-lifecycle-note">{config.lifecycle.find((item) => item.id === book.lifecycle)?.description}</p>
            {listingNeeded && book.listings.length === 0 && <p className="studio-notice" role="alert">{t(strings.book.listingsHint)}</p>}
            <CategoryField key={book.category ?? ""} value={book.category} pending={mutations.patch.isPending} onSave={(category) => { mutations.patch.mutate({ category }); }} />
          </div>
          <p className="book-links">
            <Link className="studio-text-link" to={`/concepts/${book.concept_key}`}>{t(strings.book.openConcept)}</Link>
            {book.files.interactive && <a className="studio-text-link" href={editionFileUrl(book.edition_id, "interactive")} target="_blank" rel="noreferrer">{t(strings.concepts.openInteractive)}</a>}
            {book.files.whole_book && <a className="studio-text-link" href={editionFileUrl(book.edition_id, "whole-book", true)} target="_blank" rel="noreferrer">{t(strings.concepts.openWholeBook)}</a>}
            {book.files.pdf && <a className="studio-text-link" href={editionFileUrl(book.edition_id, "pdf", true)} target="_blank" rel="noreferrer">{t(strings.concepts.openInteriorPdf)}</a>}
            {book.files.epub && <a className="studio-text-link" href={editionFileUrl(book.edition_id, "epub")}>{t(strings.concepts.openEpub)}</a>}
          </p>
        </div>
      </header>

      {failure && <p className="studio-notice" data-tone="error" role="alert">{t(strings.book.saveError)}</p>}

      <section className="studio-section" aria-labelledby="book-listings" data-testid={selectors.book.listings}>
        <div className="studio-section-head">
          <h3 id="book-listings">{t(strings.book.listingsHeading)}</h3>
          <span className="studio-muted">{t(strings.book.listingsHint)}</span>
        </div>
        {book.listings.length === 0
          ? <p className="studio-muted">{t(strings.book.listingsEmpty)}</p>
          : (
            <ul className="book-list">
              {book.listings.map((listing) => (
                <li key={listing.id}>
                  <a className="studio-text-link book-list-title" href={listing.url} target="_blank" rel="noreferrer">{listing.label || vocabLabel(config.channels, listing.channel)}</a>
                  <span className="book-list-sub">{[vocabLabel(config.channels, listing.channel), listing.url].join(" · ")}</span>
                  <Button shape="square" variant="ghost" size="sm" disabled={mutations.removeListing.isPending} onClick={() => { mutations.removeListing.mutate(listing.id); }}>{t(strings.book.remove)}</Button>
                </li>
              ))}
            </ul>
          )}
        <ListingForm config={config} pending={mutations.addListing.isPending} onAdd={(listing) => { mutations.addListing.mutate(listing); }} />
      </section>

      <section className="studio-section" aria-labelledby="book-analytics" data-testid={selectors.book.analytics}>
        <div className="studio-section-head"><h3 id="book-analytics">{t(strings.book.analyticsHeading)}</h3></div>
        <dl className="book-metrics">
          <div className="book-metric"><dt>{t(strings.book.metricUnits)}</dt><dd>{formatNumber(book.metrics.units)}</dd></div>
          <div className="book-metric"><dt>{t(strings.book.metricRevenue)}</dt><dd>{money(book.metrics.revenue)}</dd></div>
          <div className="book-metric"><dt>{t(strings.book.metricRoyalties)}</dt><dd>{money(book.metrics.royalties)}</dd></div>
          <div className="book-metric"><dt>{t(strings.book.metricReviews)}</dt><dd>{formatNumber(book.metrics.reviews)}</dd></div>
        </dl>
        <p className="studio-muted book-evidence">
          {book.metrics.evidence === "imported" ? t(strings.book.evidenceImported)
            : book.metrics.evidence === "recorded" ? t(strings.book.evidenceRecorded)
              : t(strings.book.evidenceNone)}
        </p>

        <h4 className="studio-eyebrow">{t(strings.book.sourcesHeading)}</h4>
        {book.analytics_sources.length === 0
          ? <p className="studio-muted">{t(strings.book.sourcesEmpty)}</p>
          : (
            <ul className="book-list">
              {book.analytics_sources.map((source) => (
                <li key={source.id}>
                  <span className="book-list-title">{source.label}</span>
                  <span className="book-list-sub">{[vocabLabel(config.source_kinds, source.kind), vocabLabel(config.channels, source.channel), source.url].filter(Boolean).join(" · ")}</span>
                  <Button shape="square" variant="ghost" size="sm" disabled={mutations.removeSource.isPending} onClick={() => { mutations.removeSource.mutate(source.id); }}>{t(strings.book.remove)}</Button>
                </li>
              ))}
            </ul>
          )}
        <SourceForm config={config} pending={mutations.addSource.isPending} onAdd={(source) => { mutations.addSource.mutate(source); }} />

        <h4 className="studio-eyebrow">{t(strings.book.eventsHeading)}</h4>
        <EventForm config={config} pending={mutations.recordEvent.isPending} onRecord={(event) => { mutations.recordEvent.mutate(event); }} />
        {book.events.length === 0
          ? <p className="studio-muted">{t(strings.book.eventsEmpty)}</p>
          : (
            <ul className="book-list" data-testid={selectors.book.events}>
              {book.events.map((event) => (
                <li key={event.id}>
                  <span className="book-list-title">
                    {vocabLabel(config.event_kinds, event.kind)}
                    {event.quantity !== null && ` × ${formatNumber(event.quantity)}`}
                    {event.amount !== null && ` · ${event.currency ? formatCurrency(event.amount, event.currency) : formatNumber(event.amount)}`}
                  </span>
                  <span className="book-list-sub">{[dateLabel(event.at), vocabLabel(config.channels, event.channel), event.note].filter(Boolean).join(" · ")}</span>
                </li>
              ))}
            </ul>
          )}
      </section>

      <section className="studio-section" aria-labelledby="book-release">
        <div className="studio-section-head"><h3 id="book-release">{t(strings.book.releaseHeading)}</h3></div>
        <p className="slug">
          <span>{book.release.production_ready ? t(strings.book.releaseReady) : t(strings.book.releaseNotReady)}</span>
          <span>{book.release.packet_prepared ? t(strings.book.packetPrepared) : t(strings.book.packetNotPrepared)}</span>
          {book.release.quality_status && <span>{t(strings.book.qualityStatus, { status: book.release.quality_status })}</span>}
        </p>
        {book.history.length > 0 && (
          <ul className="book-history">
            {book.history.map((entry) => <li key={`${entry.at}-${entry.action}`}>{dateLabel(entry.at)} · {humanizeId(entry.action)}{entry.detail ? ` · ${entry.detail}` : ""}</li>)}
          </ul>
        )}
        <div>
          <Button shape="square" variant="ghost" size="sm" pending={reopen.isPending} onClick={() => { reopen.mutate(undefined); }} data-testid={selectors.book.reopen}>
            {t(strings.book.reopen)}
          </Button>
        </div>
      </section>
    </article>
  );
}

function CategoryField({ value, pending, onSave }: { value: string | null; pending: boolean; onSave: (category: string | null) => void }) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState(value ?? "");
  const changed = draft.trim() !== (value ?? "");
  return (
    <form className="book-category" onSubmit={(event) => { event.preventDefault(); if (changed) onSave(draft.trim() || null); }}>
      <label className="studio-field">{t(strings.book.categoryLabel)}
        <Input value={draft} placeholder={t(strings.book.categoryPlaceholder)} onChange={(event) => { setDraft(event.target.value); }} />
      </label>
      {changed && <Button shape="square" type="submit" variant="secondary" size="sm" pending={pending}>{t(strings.book.categorySave)}</Button>}
    </form>
  );
}

function ListingForm({ config, pending, onAdd }: { config: PortfolioConfig; pending: boolean; onAdd: (listing: { channel: string; url: string; label?: string }) => void }) {
  const { t } = useTranslation();
  const [channel, setChannel] = useState(config.channels[0]?.id ?? "");
  const [url, setUrl] = useState("");
  const [label, setLabel] = useState("");
  function submit(event: FormEvent) {
    event.preventDefault();
    if (!url.trim() || !channel) return;
    onAdd({ channel, url: url.trim(), ...(label.trim() ? { label: label.trim() } : {}) });
    setUrl(""); setLabel("");
  }
  return (
    <form className="book-form" onSubmit={submit} aria-label={t(strings.book.listingFormLabel)}>
      <label className="studio-field">{t(strings.book.channelLabel)}
        <Select value={channel} onValueChange={setChannel} options={config.channels.map((item) => ({ value: item.id, label: item.label }))} />
      </label>
      <label className="studio-field">{t(strings.book.urlLabel)}
        <Input type="url" inputMode="url" required value={url} placeholder={t(strings.book.urlPlaceholder)} onChange={(event) => { setUrl(event.target.value); }} />
      </label>
      <label className="studio-field">{t(strings.book.labelLabel)}
        <Input value={label} onChange={(event) => { setLabel(event.target.value); }} />
      </label>
      <div className="book-form-actions"><Button shape="square" type="submit" variant="secondary" pending={pending}>{t(strings.book.addListing)}</Button></div>
    </form>
  );
}

function SourceForm({ config, pending, onAdd }: { config: PortfolioConfig; pending: boolean; onAdd: (source: { kind: string; channel?: string; label: string; url?: string }) => void }) {
  const { t } = useTranslation();
  const kinds = config.source_kinds.filter((item) => item.implemented !== false);
  const planned = config.source_kinds.filter((item) => item.implemented === false);
  const [kind, setKind] = useState(kinds[0]?.id ?? "");
  const [channel, setChannel] = useState(config.channels[0]?.id ?? "");
  const [label, setLabel] = useState("");
  const [url, setUrl] = useState("");
  function submit(event: FormEvent) {
    event.preventDefault();
    if (!label.trim() || !kind) return;
    onAdd({ kind, label: label.trim(), ...(channel ? { channel } : {}), ...(url.trim() ? { url: url.trim() } : {}) });
    setLabel(""); setUrl("");
  }
  return (
    <form className="book-form" onSubmit={submit} aria-label={t(strings.book.sourceFormLabel)}>
      <label className="studio-field">{t(strings.book.sourceKindLabel)}
        <Select value={kind} onValueChange={setKind} options={kinds.map((item) => ({ value: item.id, label: item.label }))} />
      </label>
      <label className="studio-field">{t(strings.book.channelLabel)}
        <Select value={channel} onValueChange={setChannel} options={config.channels.map((item) => ({ value: item.id, label: item.label }))} />
      </label>
      <label className="studio-field">{t(strings.book.sourceNameLabel)}
        <Input required value={label} placeholder={t(strings.book.sourceNamePlaceholder)} onChange={(event) => { setLabel(event.target.value); }} />
      </label>
      <label className="studio-field">{t(strings.book.sourceUrlLabel)}
        <Input type="url" inputMode="url" value={url} onChange={(event) => { setUrl(event.target.value); }} />
      </label>
      {planned.length > 0 && <p className="studio-muted book-form-wide">{t(strings.book.sourcesPlanned, { kinds: planned.map((item) => item.label).join(", ") })}</p>}
      <div className="book-form-actions"><Button shape="square" type="submit" variant="secondary" pending={pending}>{t(strings.book.addSource)}</Button></div>
    </form>
  );
}

function EventForm({ config, pending, onRecord }: { config: PortfolioConfig; pending: boolean; onRecord: (event: { kind: string; channel?: string; quantity?: number; amount?: number; currency?: string; note?: string }) => void }) {
  const { t } = useTranslation();
  const [kind, setKind] = useState(config.event_kinds.find((item) => item.id === "sale")?.id ?? config.event_kinds[0]?.id ?? "");
  const [channel, setChannel] = useState(config.channels[0]?.id ?? "");
  const [quantity, setQuantity] = useState("");
  const [amount, setAmount] = useState("");
  const [currency, setCurrency] = useState("USD");
  const [note, setNote] = useState("");
  function submit(event: FormEvent) {
    event.preventDefault();
    if (!kind) return;
    const units = Number(quantity);
    const value = Number(amount);
    onRecord({
      kind,
      ...(channel ? { channel } : {}),
      ...(quantity.trim() && Number.isFinite(units) ? { quantity: units } : {}),
      ...(amount.trim() && Number.isFinite(value) ? { amount: value, currency: currency.trim().toUpperCase() || "USD" } : {}),
      ...(note.trim() ? { note: note.trim() } : {}),
    });
    setQuantity(""); setAmount(""); setNote("");
  }
  return (
    <form className="book-form" onSubmit={submit} aria-label={t(strings.book.eventFormLabel)}>
      <label className="studio-field">{t(strings.book.eventKindLabel)}
        <Select value={kind} onValueChange={setKind} options={config.event_kinds.map((item) => ({ value: item.id, label: item.label }))} />
      </label>
      <label className="studio-field">{t(strings.book.channelLabel)}
        <Select value={channel} onValueChange={setChannel} options={config.channels.map((item) => ({ value: item.id, label: item.label }))} />
      </label>
      <label className="studio-field">{t(strings.book.quantityLabel)}
        <Input type="number" inputMode="numeric" min={0} step={1} value={quantity} onChange={(event) => { setQuantity(event.target.value); }} />
      </label>
      <label className="studio-field">{t(strings.book.amountLabel)}
        <Input type="number" inputMode="decimal" min={0} step="0.01" value={amount} onChange={(event) => { setAmount(event.target.value); }} />
      </label>
      <label className="studio-field">{t(strings.book.currencyLabel)}
        <Input value={currency} maxLength={3} onChange={(event) => { setCurrency(event.target.value); }} />
      </label>
      <label className="studio-field book-form-wide">{t(strings.book.noteLabel)}
        <Input value={note} onChange={(event) => { setNote(event.target.value); }} />
      </label>
      <div className="book-form-actions"><Button shape="square" type="submit" variant="secondary" pending={pending}>{t(strings.book.recordEvent)}</Button></div>
    </form>
  );
}
