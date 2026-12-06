import { useEffect, useId, useState, type FormEvent } from "react";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import "./review.css";

type Edition = { edition_id: string; label: string; title: string; version: string | null; kind: "editable" | "fixed-layout"; selected: boolean; base_edition_id: string | null; publisher_epub?: boolean; publisher_listing?: boolean; reader_sample?: boolean };
type Anchor = { page: number; pdf_pages: number[]; blocks: {
  id: string; label: string; separate_epub_text?: boolean; replacement_supported?: boolean;
}[] };
type RevisionPage = { id: string; base_page: number | null; base_pdf_pages: number[]; candidate_page: number | null; copy?: { before: string[]; after: string[] } };
type Note = { id: string; page: number; block_id: string | null; text: string };

const keys = strings.pages.review;
const api = (path: string) => buildApiUrl(path, { baseUrl: resolveApiBase({ appendSuffix: true, apiSuffix: "/api" }) });

class ReviewError extends Error {
  constructor(readonly status: number) { super(String(status)); }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(api(path), { ...init, credentials: "same-origin", cache: "no-store" });
  if (!response.ok) throw new ReviewError(response.status);
  return response.json() as Promise<T>;
}

export function ReviewWorkspace() {
  const { t } = useTranslation();
  const [editions, setEditions] = useState<Edition[] | null>(null);
  const [reviewLink] = useState(() => {
    const query = new URLSearchParams(window.location.search);
    return { editionID: query.get("edition") ?? "", page: Number(query.get("page")),
      printPage: Number(query.get("print_page")) };
  });
  const [editionID, setEditionID] = useState(reviewLink.editionID);
  const [rendererAvailable, setRendererAvailable] = useState<boolean | null>(null);
  const [error, setError] = useState<number | null>(null);
  const [revision, retry] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    request<Edition[]>("/editions", { signal: controller.signal }).then((items) => {
      if (controller.signal.aborted) return;
      setEditions(items);
      setEditionID(previous => previous || (items.find(edition => edition.selected) ?? items[0])?.edition_id || "");
    }).catch((failure: unknown) => {
      if (!controller.signal.aborted) setError(failure instanceof ReviewError ? failure.status : 500);
    });
    return () => controller.abort();
  }, [revision]);

  const hasCatalog = !!editions?.length && error === null;
  useEffect(() => {
    if (!hasCatalog) return;
    const controller = new AbortController();
    request<{ available: boolean }>("/revision-renderer", { signal: controller.signal })
      .then(status => setRendererAvailable(status.available))
      .catch(() => { if (!controller.signal.aborted) setRendererAvailable(false); });
    return () => controller.abort();
  }, [hasCatalog]);

  function openEdition(id: string) {
    const url = new URL(window.location.href);
    if (url.searchParams.get("edition") !== id) {
      url.searchParams.set("edition", id);
      url.searchParams.delete("page");
      url.searchParams.delete("print_page");
      window.history.replaceState(window.history.state, "", url);
    }
    setEditionID(id);
  }

  function reloadCatalog() {
    setError(null);
    retry(value => value + 1);
  }
  if (error === 401) return <SignIn onSuccess={reloadCatalog} />;
  if (error) return <div className="review-panel">
    <p role="alert">{t(error === 403 ? keys.forbidden : keys.loadError)}</p>
    <button className="review-control" onClick={reloadCatalog}>{t(keys.retry)}</button>
  </div>;
  if (!editions) return <p role="status">{t(keys.loading)}</p>;
  const selected = editions.find(edition => edition.edition_id === editionID);
  const missingEdition = !!editionID && !selected;
  if (!editions.length && !missingEdition) return <p className="review-panel" role="status">{t(keys.empty)}</p>;
  const base = editions.find(edition => edition.edition_id === selected?.base_edition_id);
  return <>
    {missingEdition && <p className="review-panel" role="alert">{t(keys.editionUnavailable)}</p>}
    {!!editions.length && <label className="review-label">
      <span>{t(keys.edition)}</span>
      <select className="review-control" value={selected?.edition_id ?? ""} onChange={event => openEdition(event.target.value)}>
        {!selected && <option value="" disabled>{t(keys.chooseEdition)}</option>}
        {editions.map(edition => <option key={edition.edition_id} value={edition.edition_id}>
          {edition.title || edition.label || edition.edition_id.slice(0, 12)}{edition.version ? ` · ${edition.version}` : ""}
          {edition.selected ? ` · ${t(keys.current)}` : ""}
        </option>)}
      </select>
    </label>}
    {base && <button className="review-control" onClick={() => openEdition(base.edition_id)}>
      {t(keys.openBase)} · {base.title || base.label}{base.version ? ` · ${base.version}` : ""}
    </button>}
    {selected && !selected.selected && base?.selected &&
      <PromoteRevision key={`promote-${selected.edition_id}`} edition={selected} base={base} onSuccess={reloadCatalog} />}
    {selected && <EditionReview key={selected.edition_id} edition={selected} rendererAvailable={rendererAvailable}
      initialPage={selected.edition_id === reviewLink.editionID ? reviewLink.page : 0}
      initialPrintPage={selected.edition_id === reviewLink.editionID ? reviewLink.printPage : 0} onBuilt={id => {
      openEdition(id);
      reloadCatalog();
    }} />}
  </>;
}

function PromoteRevision({ edition, base, onSuccess }: { edition: Edition; base: Edition; onSuccess: () => void }) {
  const { t } = useTranslation();
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<number | null>(null);

  async function promote() {
    setBusy(true);
    setError(null);
    try {
      await request<{ selected_edition_id: string }>(`/editions/${edition.edition_id}/promote`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ base_edition_id: base.edition_id }),
      });
      onSuccess();
    } catch (failure) {
      setError(failure instanceof ReviewError ? failure.status : 500);
    } finally {
      setBusy(false);
    }
  }

  return <div className="review-panel">
    {!confirming ? <button className="review-control" onClick={() => setConfirming(true)}>
      {t(keys.setCurrent)}
    </button> : <>
      <p>{t(keys.confirmCurrent)} <strong>{edition.title || edition.label} {edition.version}</strong></p>
      <button className="review-control" disabled={busy} onClick={() => void promote()}>{t(keys.confirmPromotion)}</button>
      <button className="review-control" disabled={busy} onClick={() => { setConfirming(false); setError(null); }}>
        {t(keys.cancelPromotion)}
      </button>
      {error && <p role="alert">{t(error === 403 ? keys.forbidden : keys.promotionError)}</p>}
    </>}
  </div>;
}

function SignIn({ onSuccess }: { onSuccess: () => void }) {
  const { t } = useTranslation();
  const [challenge, setChallenge] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<"declined" | "unavailable" | null>(null);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = new FormData(event.currentTarget);
    setFailure(null);
    setBusy(true);
    try {
      const endpoint = new URL(api("/session"), window.location.href);
      if (endpoint.origin !== window.location.origin) throw new Error("cross-origin sign-in");
      const response = await fetch(endpoint, {
        method: "POST",
        credentials: "same-origin",
        cache: "no-store",
        redirect: "error",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          email: form.get("email"),
          password: form.get("password"),
          ...(challenge ? { mfa_challenge: challenge, totp_code: form.get("code") } : {}),
        }),
      });
      if (response.status === 204) {
        onSuccess();
        return;
      }
      if (response.status === 200) {
        const result = await response.json() as { mfa_challenge?: string };
        if (result.mfa_challenge) {
          setChallenge(result.mfa_challenge);
          return;
        }
      }
      setFailure(response.status === 401 ? "declined" : "unavailable");
    } catch {
      setFailure("unavailable");
    } finally {
      setBusy(false);
    }
  }

  return <section className="review-panel review-sign-in" aria-label={t(keys.signIn)}>
    <p role="alert">{t(keys.access)}</p>
    <form className="review-form" onSubmit={submit}>
      <div className="review-form" hidden={!!challenge}>
        <label className="review-label"><span>{t(keys.email)}</span>
          <input className="review-control" name="email" type="email" autoComplete="username" required />
        </label>
        <label className="review-label"><span>{t(keys.password)}</span>
          <input className="review-control" name="password" type="password" autoComplete="current-password" required />
        </label>
      </div>
      {challenge && <label className="review-label"><span>{t(keys.code)}</span>
        <input className="review-control" name="code" inputMode="numeric" autoComplete="one-time-code" required />
      </label>}
      <button className="review-control review-primary" disabled={busy}>{t(challenge ? keys.verify : keys.signIn)}</button>
      {failure && <p role="alert">{t(failure === "declined" ? keys.signInDeclined : keys.signInUnavailable)}</p>}
    </form>
  </section>;
}

function RevisionPages({ route, baseID, onOpen }: { route: string; baseID: string; onOpen: (page: number) => void }) {
  const { t } = useTranslation();
  const [pages, setPages] = useState<RevisionPage[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    request<RevisionPage[]>(route + "/revision-pages", { signal: controller.signal })
      .then(setPages)
      .catch(() => { if (!controller.signal.aborted) setFailed(true); });
    return () => controller.abort();
  }, [route]);

  return <section aria-label={t(keys.revisionPages)}>
    <h2>{t(keys.revisionPages)}</h2>
    {failed ? <p role="status">{t(keys.revisionPagesUnavailable)}</p> :
      pages === null ? <p role="status">{t(keys.loading)}</p> :
      pages.length === 0 ? <p>{t(keys.noPageChanges)}</p> :
      <ul>{pages.map(change => <li key={change.id}>
        {change.candidate_page === null ? <span>{t(keys.removedPage)} {change.base_page}</span> :
          <button className="review-control" onClick={() => { if (change.candidate_page !== null) onOpen(change.candidate_page); }}>
            {t(change.base_page === null ? keys.addedPage : keys.page)} {change.candidate_page}
          </button>}
        {change.base_pdf_pages.length > 0 &&
          <a className="review-control review-secondary"
            href={api(`/editions/${baseID}/proof/pdf`) + `?view=inline#page=${change.base_pdf_pages[0]}`}
            target="_blank" rel="noreferrer">{t(keys.openBasePage)} {change.base_page}</a>}
        {change.copy && <details>
          <summary>{t(keys.compareCopy)}</summary>
          <strong>{t(keys.beforeCopy)}</strong>
          {change.copy.before.map((line, index) => <p key={index}>{line}</p>)}
          <strong>{t(keys.afterCopy)}</strong>
          {change.copy.after.map((line, index) => <p key={index}>{line}</p>)}
        </details>}
      </li>)}</ul>}
  </section>;
}

function DraftFromNote({ route, noteID, separateEpubText, rendererAvailable, onBuilt }: {
  route: string; noteID: string; separateEpubText?: boolean; rendererAvailable: boolean | null; onBuilt: (id: string) => void;
}) {
  const { t } = useTranslation();
  const formatHint = useId();
  const [replacement, setReplacement] = useState("");
  const [version, setVersion] = useState("");
  const [status, setStatus] = useState<"idle" | "loading" | "downloaded" | "failed" | "building" | "buildFailed" | "rendererUnavailable">("idle");
  const busy = status === "loading" || status === "building";
  const validVersion = /^[0-9]{1,12}\.[0-9]{1,12}\.[0-9]{1,12}$/.test(version);

  async function build() {
    setStatus("building");
    try {
      const result = await request<{ edition_id: string }>(route + `/notes/${noteID}/build`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ replacement, version }),
      });
      onBuilt(result.edition_id);
    } catch (failure) {
      setStatus(failure instanceof ReviewError && failure.status === 503 ? "rendererUnavailable" : "buildFailed");
    }
  }

  async function download(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setStatus("loading");
    try {
      const draft = await request<unknown>(route + `/notes/${noteID}/draft`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ replacement }),
      });
      const url = URL.createObjectURL(new Blob([JSON.stringify(draft, null, 2)], { type: "application/json" }));
      const link = document.createElement("a");
      link.href = url;
      link.download = "chapter-draft.json";
      link.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      setStatus("downloaded");
    } catch {
      setStatus("failed");
    }
  }

  return <details>
    <summary>{t(keys.draftFromNote)}</summary>
    <form className="review-form" onSubmit={download}>
      <label className="review-label"><span>{t(keys.replacementText)}</span>
        <textarea className="review-control" value={replacement} onChange={event => setReplacement(event.target.value)}
          aria-describedby={separateEpubText ? formatHint : undefined} rows={3} maxLength={4000} required />
      </label>
      {separateEpubText && <p id={formatHint}>{t(keys.separateEpubText)}</p>}
      <button className="review-control" disabled={busy || !replacement.trim()}>{t(keys.downloadDraft)}</button>
      {status === "downloaded" && <p role="status">{t(keys.draftDownloaded)}</p>}
      {status === "failed" && <p role="alert">{t(keys.draftFailed)}</p>}
      {rendererAvailable === false && <p role="status">{t(keys.rendererUnavailable)}</p>}
      {rendererAvailable && <>
        <label className="review-label"><span>{t(keys.revisionVersion)}</span>
          <input className="review-control" value={version} onChange={event => setVersion(event.target.value)}
            placeholder="0.1.2" maxLength={38} />
        </label>
        <button type="button" className="review-control" disabled={busy || !validVersion || !replacement.trim()}
          onClick={() => void build()}>{t(keys.buildProof)}</button>
        {status === "building" && <p role="status">{t(keys.buildingProof)}</p>}
        {status === "buildFailed" && <p role="alert">{t(keys.buildProofFailed)}</p>}
        {status === "rendererUnavailable" && <p role="alert">{t(keys.rendererUnavailable)}</p>}
      </>}
    </form>
  </details>;
}

function PageReviewLink({ editionID, page, printPage }: { editionID: string; page: number; printPage?: number }) {
  const { t } = useTranslation();
  const [result, setResult] = useState<"copied" | "failed" | null>(null);
  const link = new URL(window.location.pathname, window.location.origin);
  link.searchParams.set("edition", editionID);
  link.searchParams.set("page", String(page));
  if (printPage) link.searchParams.set("print_page", String(printPage));

  async function copy() {
    try {
      await navigator.clipboard.writeText(link.href);
      setResult("copied");
    } catch {
      setResult("failed");
    }
  }

  return <>
    <button className="review-control review-secondary" onClick={() => void copy()}>{t(keys.copyPageLink)}</button>
    {result === "copied" && <span role="status">{t(keys.pageLinkCopied)}</span>}
    {result === "failed" && <a className="review-control review-secondary" href={link.href}>
      {t(keys.openPageLink)}
    </a>}
  </>;
}

function EditionReview({ edition, rendererAvailable, initialPage, initialPrintPage, onBuilt }: {
  edition: Edition; rendererAvailable: boolean | null; initialPage: number; initialPrintPage: number;
  onBuilt: (id: string) => void;
}) {
  const { t } = useTranslation();
  const route = `/editions/${edition.edition_id}`;
  const [anchors, setAnchors] = useState<Anchor[] | null>(null);
  const [notes, setNotes] = useState<Note[]>([]);
  const [page, setPage] = useState(1);
  const [printPage, setPrintPage] = useState(initialPrintPage);
  const [blockID, setBlockID] = useState("");
  const [text, setText] = useState("");
  const [status, setStatus] = useState<"idle" | "saving" | "saved" | "failed">("idle");
  const [failed, setFailed] = useState(false);
  const [revision, retry] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const init = { signal: controller.signal };
    Promise.all([request<Anchor[]>(route + "/anchors", init), request<Note[]>(route + "/notes", init)])
      .then(([pages, history]) => {
        setAnchors(pages);
        setNotes(history);
        const linked = pages.find(anchor => anchor.page === initialPage);
        setPage(linked?.page ?? pages[0]?.page ?? 1);
        setPrintPage(linked ? initialPrintPage : 0);
      }).catch(() => { if (!controller.signal.aborted) setFailed(true); });
    return () => controller.abort();
  }, [route, revision, initialPage, initialPrintPage]);

  const active = anchors?.find(anchor => anchor.page === page);
  const proof = api(route + "/proof/pdf");
  const pdfPage = active?.pdf_pages.includes(printPage) ? printPage : active?.pdf_pages[0];
  const preview = proof + "?view=inline" + (pdfPage ? `#page=${pdfPage}` : "");

  function openLogicalPage(number: number) {
    setPage(number);
    setPrintPage(0);
    setBlockID("");
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setStatus("saving");
    try {
      const note = await request<Note>(route + "/notes", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ page, ...(blockID ? { block_id: blockID } : {}), text }),
      });
      setNotes(previous => [note, ...previous]);
      setText("");
      setStatus("saved");
    } catch { setStatus("failed"); }
  }

  if (failed) return <div className="review-panel">
    <p role="alert">{t(keys.loadError)}</p>
    <button className="review-control" onClick={() => { setFailed(false); retry(value => value + 1); }}>{t(keys.retry)}</button>
  </div>;
  if (!anchors) return <p role="status">{t(keys.loading)}</p>;
  if (!anchors.length) return <p role="status">{t(keys.noAnchors)}</p>;

  return <div className="review-grid">
    <section className="review-panel review-proof" aria-label={t(keys.proof)}>
      <div className="review-actions">
        <label className="review-label"><span>{t(keys.page)}</span>
          <select className="review-control" value={page} onChange={event => openLogicalPage(Number(event.target.value))}>
            {anchors.map(anchor => <option key={anchor.page} value={anchor.page}>{anchor.page}</option>)}
          </select>
        </label>
        {active && active.pdf_pages.length > 1 && <label className="review-label"><span>{t(keys.printPage)}</span>
          <select className="review-control" value={pdfPage} onChange={event => setPrintPage(Number(event.target.value))}>
            {active.pdf_pages.map(number => <option key={number} value={number}>{number}</option>)}
          </select>
        </label>}
        <a className="review-control" href={preview} target="_blank" rel="noreferrer">{t(keys.open)}</a>
        <PageReviewLink key={`${page}-${pdfPage}`} editionID={edition.edition_id} page={page}
          printPage={pdfPage === active?.pdf_pages[0] ? undefined : pdfPage} />
        <a className="review-control review-secondary" href={proof}>{t(keys.pdf)}</a>
        <a className="review-control review-secondary" href={api(route + "/proof/epub")}>{t(keys.epub)}</a>
        {edition.publisher_epub && <a className="review-control review-secondary"
          href={api(route + "/proof/publisher-epub")}>{t(keys.publisherEpub)}</a>}
        {edition.publisher_listing && <a className="review-control review-secondary"
          href={api(route + "/proof/publisher-listing")}>{t(keys.publisherListing)}</a>}
        {edition.reader_sample && <a className="review-control review-secondary"
          href={api(route + "/proof/reader-sample")}>{t(keys.readerSample)}</a>}
        {edition.publisher_listing && edition.publisher_epub && <a className="review-control review-secondary"
          href={api(route + "/proof/publisher-packet")}>{t(keys.publisherPacket)}</a>}
      </div>
      {edition.base_edition_id && <RevisionPages route={route} baseID={edition.base_edition_id} onOpen={openLogicalPage} />}
      {!pdfPage && <p role="status">{t(keys.unmapped)}</p>}
      <iframe className="review-preview" title={t(keys.proof)} src={preview} loading="lazy" />
    </section>
    <section className="review-panel" aria-label={t(keys.notes)}>
      <h2>{t(keys.notes)}</h2>
      <form className="review-form" onSubmit={save}>
        {(edition.kind === "editable" || !!active?.blocks.length) && <label className="review-label">
          <span>{t(edition.kind === "editable" ? keys.block : keys.panel)}</span>
          <select className="review-control" required={edition.kind === "editable"} value={blockID} onChange={event => setBlockID(event.target.value)}>
            <option value="">{t(edition.kind === "editable" ? keys.chooseBlock : keys.wholePage)}</option>
            {active?.blocks.map(block => <option key={block.id} value={block.id}>{block.label}</option>)}
          </select>
        </label>}
        <label className="review-label"><span>{t(keys.note)}</span>
          <textarea className="review-control" value={text} onChange={event => setText(event.target.value)}
            readOnly={status === "saving"} rows={3} maxLength={2000} required />
        </label>
        <button className="review-control review-primary" disabled={status === "saving" || !text.trim() || (edition.kind === "editable" && !blockID)}>{t(keys.save)}</button>
        {status === "saved" && <p role="status">{t(keys.saved)}</p>}
        {status === "failed" && <p role="alert">{t(keys.saveError)}</p>}
      </form>
      {notes.length ? <ul className="review-history">{notes.map(note => {
        const block = anchors.find(anchor => anchor.page === note.page)?.blocks.find(item => item.id === note.block_id);
        const canDraft = edition.kind === "editable" && note.block_id &&
          (block?.replacement_supported ?? /^chapter-[1-9][0-9]*\/section-[1-9][0-9]*$/.test(note.block_id));
        return <li key={note.id}>
          <strong>{t(keys.page)} {note.page}
            {edition.kind === "fixed-layout" && note.block_id && ` · ${t(keys.panel)} ${note.block_id.split("-").at(-1)}`}
          </strong><p>{note.text}</p>
          {canDraft &&
            <DraftFromNote route={route} noteID={note.id} rendererAvailable={rendererAvailable} onBuilt={onBuilt}
              separateEpubText={block?.separate_epub_text} />}
        </li>;
      })}</ul> : <p>{t(keys.noNotes)}</p>}
    </section>
  </div>;
}
