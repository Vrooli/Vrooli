import { useEffect, useId, useState, type FormEvent } from "react";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import "./review.css";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

type Edition = { edition_id: string; label: string; title: string; version: string | null; kind: "editable" | "fixed-layout"; selected: boolean; base_edition_id: string | null; epub_available?: boolean; publisher_epub?: boolean; publisher_listing?: boolean; reader_sample?: boolean };
type Anchor = { page: number; pdf_pages: number[]; blocks: {
  id: string; label: string; separate_epub_text?: boolean; replacement_supported?: boolean;
}[] };
type RevisionPage = { id: string; base_page: number | null; base_pdf_pages: number[]; candidate_page: number | null; copy?: { before: string[]; after: string[] } };
type Note = { id: string; page: number; block_id: string | null; text: string; kind?: "human" | "machine" };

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
    <RclButton type="submit" className="review-control" onClick={reloadCatalog}>{t(keys.retry)}</RclButton>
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
      <RclSelect
        className="review-control"
        value={selected?.edition_id ?? ""}
        onChange={event => openEdition(event.target.value)}
        options={[
          ...(!selected ? [{ value: "", label: t(keys.chooseEdition), disabled: true }] : []),
          ...editions.map(edition => ({
            value: edition.edition_id,
            label: `${edition.title || edition.label || edition.edition_id.slice(0, 12)}${edition.version ? ` · ${edition.version}` : ""}${edition.selected ? ` · ${t(keys.current)}` : ""}`,
          })),
        ]}
      />
    </label>}
    {base && <RclButton type="submit" className="review-control" onClick={() => openEdition(base.edition_id)}>
      {t(keys.openBase)} · {base.title || base.label}{base.version ? ` · ${base.version}` : ""}
    </RclButton>}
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
    {!confirming ? <RclButton type="submit" className="review-control" onClick={() => setConfirming(true)}>
      {t(keys.setCurrent)}
    </RclButton> : <>
      <p>{t(keys.confirmCurrent)} <strong>{edition.title || edition.label} {edition.version}</strong></p>
      <RclButton type="submit" className="review-control" disabled={busy} onClick={() => void promote()}>{t(keys.confirmPromotion)}</RclButton>
      <RclButton type="submit" className="review-control" disabled={busy} onClick={() => { setConfirming(false); setError(null); }}>
        {t(keys.cancelPromotion)}
      </RclButton>
      {error && <p role="alert">{t(error === 403 ? keys.forbidden : keys.promotionError)}</p>}
    </>}
  </div>;
}

export function SignIn({ onSuccess }: { onSuccess: () => void }) {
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
          <RclInput className="review-control" name="email" type="email" autoComplete="username" required />
        </label>
        <label className="review-label"><span>{t(keys.password)}</span>
          <RclInput className="review-control" name="password" type="password" autoComplete="current-password" required />
        </label>
      </div>
      {challenge && <label className="review-label"><span>{t(keys.code)}</span>
        <RclInput className="review-control" name="code" inputMode="numeric" autoComplete="one-time-code" required />
      </label>}
      <RclButton type="submit" className="review-control review-primary" disabled={busy}>{t(challenge ? keys.verify : keys.signIn)}</RclButton>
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
          <RclButton type="submit" className="review-control" onClick={() => { if (change.candidate_page !== null) onOpen(change.candidate_page); }}>
            {t(change.base_page === null ? keys.addedPage : keys.page)} {change.candidate_page}
          </RclButton>}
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
        <RclTextarea className="review-control" value={replacement} onChange={event => setReplacement(event.target.value)}
          aria-describedby={separateEpubText ? formatHint : undefined} rows={3} maxLength={4000} required />
      </label>
      {separateEpubText && <p id={formatHint}>{t(keys.separateEpubText)}</p>}
      <RclButton type="submit" className="review-control" disabled={busy || !replacement.trim()}>{t(keys.downloadDraft)}</RclButton>
      {status === "downloaded" && <p role="status">{t(keys.draftDownloaded)}</p>}
      {status === "failed" && <p role="alert">{t(keys.draftFailed)}</p>}
      {rendererAvailable === false && <p role="status">{t(keys.rendererUnavailable)}</p>}
      {rendererAvailable && <>
        <label className="review-label"><span>{t(keys.revisionVersion)}</span>
          <RclInput className="review-control" value={version} onChange={event => setVersion(event.target.value)}
            placeholder="0.1.2" maxLength={38} />
        </label>
        <RclButton type="button" className="review-control" disabled={busy || !validVersion || !replacement.trim()}
          onClick={() => void build()}>{t(keys.buildProof)}</RclButton>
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
    <RclButton type="submit" className="review-control review-secondary" onClick={() => void copy()}>{t(keys.copyPageLink)}</RclButton>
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
    <RclButton type="submit" className="review-control" onClick={() => { setFailed(false); retry(value => value + 1); }}>{t(keys.retry)}</RclButton>
  </div>;
  if (!anchors) return <p role="status">{t(keys.loading)}</p>;
  if (!anchors.length) return <p role="status">{t(keys.noAnchors)}</p>;

  return <div className="review-grid">
    <section className="review-panel review-proof" aria-label={t(keys.proof)}>
      <div className="review-actions">
        <label className="review-label"><span>{t(keys.page)}</span>
          <RclSelect options={[...anchors.map((anchor) => ({ value: String(anchor.page), label: String(anchor.page) }))]} className="review-control" value={page} onValueChange={selectedValue => openLogicalPage(Number(selectedValue))}></RclSelect>
        </label>
        {active && active.pdf_pages.length > 1 && <label className="review-label"><span>{t(keys.printPage)}</span>
          <RclSelect options={[...active.pdf_pages.map((number) => ({ value: String(number), label: String(number) }))]} className="review-control" value={pdfPage} onValueChange={selectedValue => setPrintPage(Number(selectedValue))}></RclSelect>
        </label>}
        <a className="review-control" href={preview} target="_blank" rel="noreferrer">{t(keys.open)}</a>
        <PageReviewLink key={`${page}-${pdfPage}`} editionID={edition.edition_id} page={page}
          printPage={pdfPage === active?.pdf_pages[0] ? undefined : pdfPage} />
        <a className="review-control review-secondary" href={proof}>{t(keys.pdf)}</a>
        {edition.epub_available !== false && <a className="review-control review-secondary" href={api(route + "/proof/epub")}>{t(keys.epub)}</a>}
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
          <RclSelect options={[{ value: "", label: String(t(edition.kind === "editable" ? keys.chooseBlock : keys.wholePage)) }, ...(active?.blocks ?? []).map((block) => ({ value: String(block.id), label: String(block.label) }))]} className="review-control" required={edition.kind === "editable"} value={blockID} onValueChange={selectedValue => setBlockID(selectedValue)}></RclSelect>
        </label>}
        <label className="review-label"><span>{t(keys.note)}</span>
          <RclTextarea className="review-control" value={text} onChange={event => setText(event.target.value)}
            readOnly={status === "saving"} rows={3} maxLength={2000} required />
        </label>
        <RclButton type="submit" className="review-control review-primary" disabled={status === "saving" || !text.trim() || (edition.kind === "editable" && !blockID)}>{t(keys.save)}</RclButton>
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
          </strong>{note.kind === "machine" && <small>Automated preflight</small>}<p>{note.text}</p>
          {canDraft &&
            <DraftFromNote route={route} noteID={note.id} rendererAvailable={rendererAvailable} onBuilt={onBuilt}
              separateEpubText={block?.separate_epub_text} />}
        </li>;
      })}</ul> : <p>{t(keys.noNotes)}</p>}
    </section>
  </div>;
}
