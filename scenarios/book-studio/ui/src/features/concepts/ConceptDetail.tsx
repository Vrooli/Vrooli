import { ChevronLeft, LibraryBig, PlayCircle } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";

import { Button } from "@vrooli/react-component-library/Button/2";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Skeleton } from "@vrooli/react-component-library/Skeleton/1";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";

import { editionFileUrl } from "../../api/studio";
import type { ConceptDetail as Concept, ConceptVersion } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import {
  useCompleteConcept,
  useConcept,
  useFindings,
  useFlags,
  useProof,
  useQualityConfig,
} from "../../hooks/useStudioData";
import { formatDate } from "../../i18n/format";
import { useKeyShortcut } from "../../hooks/useKeyShortcut";
import { useTranslation } from "../../i18n";
import { humanizeId, shortId, versionNumber, versionQualifier } from "../../lib/bookFormat";
import type { ComposerHandle } from "../feedback/Composer";
import { buildLeaves, coverLeafId, leafIdForMark } from "../feedback/leaves";
import { MARK_KEY } from "../feedback/marks";
import { referenceRatings } from "../feedback/reference";
import { ReviewDock, ReviewRail, ReviewSheet, type PanelTab, type ReviewPanelData } from "../feedback/ReviewPanel";
import { useReviewSession } from "../feedback/session";
import { ReviewSessionProvider } from "../feedback/ReviewSessionProvider";
import { Seal } from "../motion/Seal";
import { BookReader } from "./BookReader";
import { CoverDirections, PdfCoverDirections } from "./CoverDirections";
import { representativeCover } from "./coverChoice";
import { ReviewStateLine } from "./ReviewStateLine";
import "./concepts.css";

/** From this width the review panel sits beside the book; below it the panel is a sheet over the book. */
const RAIL_QUERY = "(min-width: 70rem)";

interface ConceptDetailProps {
  conceptKey: string;
  /** The section the view was opened from; only the phone back link reads it. */
  origin: "concepts" | "review" | "library";
}

function dateLabel(value: string | null): string {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : formatDate(date, { day: "numeric", month: "short", year: "numeric" });
}

/**
 * One view for a concept, whether it was opened to browse or to review: the
 * covers and the whole book, with the review panel beside it. Feedback is
 * always available, on every version.
 */
export function ConceptDetail({ conceptKey, origin }: ConceptDetailProps) {
  const { t } = useTranslation();
  const concept = useConcept(conceptKey);
  const config = useQualityConfig();
  const [params, setParams] = useSearchParams();

  if (concept.isPending) {
    return (
      <div className="studio-page" role="status" aria-label={t(strings.concepts.loading)}>
        <Skeleton className="concept-skeleton-title" />
        <Skeleton className="concept-skeleton-strip" />
      </div>
    );
  }
  if (concept.isError) {
    return (
      <div className="studio-page">
        <BackLink origin={origin} />
        <div className="studio-notice" data-tone="error" role="alert">
          <p>{t(strings.concepts.detailError)}</p>
          <Button shape="square" variant="secondary" size="sm" onClick={() => { void concept.refetch(); }}>{t(strings.studio.retry)}</Button>
        </div>
      </div>
    );
  }

  const data = concept.data;
  const requested = params.get("edition");
  const version = data.versions.find((item) => item.edition_id === requested)
    ?? data.versions.find((item) => item.is_featured)
    ?? data.versions[0];
  if (!version) return <div className="studio-page"><p className="studio-muted">{t(strings.concepts.noVersions)}</p></div>;

  return (
    <ReviewSessionProvider key={`${data.key}:${version.edition_id}`} editionId={version.edition_id}>
      <ConceptBody
        concept={data}
        version={version}
        origin={origin}
        config={config.data ?? null}
        onSelectVersion={(editionId) => {
          const next = new URLSearchParams(params);
          if (editionId === data.featured_edition_id) next.delete("edition");
          else next.set("edition", editionId);
          setParams(next, { replace: true });
        }}
      />
    </ReviewSessionProvider>
  );
}

function BackLink({ origin }: { origin: "concepts" | "review" | "library" }) {
  const { t } = useTranslation();
  return (
    <Link className="studio-back" to={`/${origin}`}>
      <ChevronLeft aria-hidden="true" />
      {t(origin === "library" ? strings.concepts.library : origin === "review" ? strings.studio.sections.review : strings.studio.sections.concepts)}
    </Link>
  );
}

interface ConceptBodyProps {
  concept: Concept;
  version: ConceptVersion;
  origin: "concepts" | "review" | "library";
  config: ReturnType<typeof useQualityConfig>["data"] | null;
  onSelectVersion: (editionId: string) => void;
}

function ConceptBody({ concept, version, origin, config, onSelectVersion }: ConceptBodyProps) {
  const { t } = useTranslation();
  const editionId = version.edition_id;
  const session = useReviewSession();
  const proof = useProof(editionId, version.has_proof);
  const findings = useFindings(editionId);
  const flags = useFlags();
  const complete = useCompleteConcept(concept.key);
  const composer = useRef<ComposerHandle>(null);
  const beside = useMediaQuery(RAIL_QUERY);
  const [tab, setTab] = useState<PanelTab>("feedback");
  const [sheetOpen, setSheetOpen] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [othersOpen, setOthersOpen] = useState(false);

  const primary = concept.versions.filter((item) => item.kind === "primary");
  const others = concept.versions.filter((item) => item.kind === "other");
  const isBook = concept.stage === "book";
  const qualifier = versionQualifier(version.version);
  const pageCount = version.page_count === undefined ? concept.page_count : version.page_count;

  const leaves = useMemo(() => (proof.data ? buildLeaves(proof.data) : []), [proof.data]);
  const startCover = proof.data ? representativeCover(concept, proof.data.covers.filter((cover) => cover.front_asset)) : undefined;
  const reference = useMemo(() => referenceRatings(concept.versions, editionId), [concept.versions, editionId]);
  const markedLeafIds = useMemo(() => {
    const ids = new Set<string>();
    for (const finding of findings.data ?? []) for (const mark of finding.marks) { const id = leafIdForMark(mark); if (id) ids.add(id); }
    return ids;
  }, [findings.data]);

  // "Write feedback" from anywhere in the view: the text box beside the book, or the sheet on a phone.
  const { onCompose } = session;
  useEffect(() => {
    onCompose(() => {
      setTab("feedback");
      if (beside) composer.current?.focus();
      else setSheetOpen(true);
    });
    return () => { onCompose(null); };
  }, [onCompose, beside]);

  // M turns marking on and off from anywhere in the view, unless the operator is typing.
  const { marking, setMarking, revealReader } = session;
  const canMark = leaves.length > 0;
  useKeyShortcut(MARK_KEY, () => {
    if (!marking) revealReader();
    setMarking(!marking);
  }, { enabled: canMark });

  // Marking happens on the page, so the sheet steps aside while a mark is drawn.
  useEffect(() => { if (marking && !beside) setSheetOpen(false); }, [marking, beside]);

  const panel: ReviewPanelData = {
    editionId,
    savedTo: [concept.title, version.cover_group ? version.version : version.version ? t(strings.concepts.versionShort, { version: versionNumber(version.version) }) : ""].filter(Boolean).join(" "),
    config: config ?? null,
    proof: proof.data ?? null,
    leaves,
    findings: findings.data,
    findingsFailed: findings.isError,
    flags: flags.data ?? [],
    reference,
  };

  return (
    <div className="review-workspace" data-layout={beside ? "rail" : "dock"}>
    <div className="review-stage" data-review-stage>
    <article className="studio-page concept" data-testid={selectors.concepts.detail} aria-labelledby="concept-title">
      <BackLink origin={origin} />

      <header className="concept-head">
        <p className="slug">
          {(concept.book_type ?? concept.template_id) && <span>{humanizeId(concept.book_type ?? concept.template_id)}</span>}
          {pageCount !== null && <span>{t(strings.concepts.pageCount, { count: pageCount })}</span>}
          {version.version && <span>{t(strings.concepts.versionShort, { version: versionNumber(version.version) })}{qualifier ? ` ${qualifier}` : ""}</span>}
          <span>{shortId(editionId)}</span>
          {version.updated_at && <span>{dateLabel(version.updated_at)}</span>}
        </p>
        <div className="concept-head-row">
          <div className="concept-head-copy">
            <h1 id="concept-title" className="concept-title">{concept.title}</h1>
            {concept.subtitle && <p className="concept-subtitle">{concept.subtitle}</p>}
            {concept.production_brief && <p className="concept-subtitle">{concept.production_brief}</p>}
            <ReviewStateLine concept={concept} />
          </div>
          <div className="concept-actions">
            <Link className="concept-shelf-link" to={`/request?edition=${editionId}`}>{t(strings.studio.sections.request)}</Link>
            {version.interactive && (
              <a className="concept-shelf-link" href={editionFileUrl(editionId, "interactive")} target="_blank" rel="noreferrer">
                <PlayCircle aria-hidden="true" />{t(strings.concepts.openInteractive)}
              </a>
            )}
            {concept.stage === "showcase" ? origin === "library" ? null : <Link className="concept-shelf-link" to="/library"><LibraryBig aria-hidden="true" />{t(strings.concepts.library)}</Link> : isBook
              ? (
                <Link className="concept-shelf-link" to={`/bookshelf/${concept.key}`}>
                  <LibraryBig aria-hidden="true" />{t(strings.concepts.openOnShelf)}
                </Link>
              )
              : (
                <Button shape="square" variant="secondary" disabled={!concept.reviewable} onClick={() => { setConfirming(true); }} data-testid={selectors.concepts.completeButton}>
                  {t(strings.concepts.markComplete)}
                </Button>
              )}
          </div>
        </div>
        {!version.is_featured && !(version.cover_group && concept.versions.some((item) => item.is_featured && item.cover_group === version.cover_group)) && (
          <p className="studio-notice" role="status">
            {t(strings.concepts.olderVersion)}{" "}
            <button type="button" className="studio-text-link concept-inline-button" onClick={() => { onSelectVersion(concept.featured_edition_id); }}>
              {t(strings.concepts.showCurrent)}
            </button>
          </p>
        )}
      </header>

      {concept.versions.length > 1 && (
        <nav className="version-strip" aria-label={t(strings.concepts.versionsLabel)} data-testid={selectors.concepts.versions}>
          <ul>
            {primary.map((item) => <li key={item.edition_id}><VersionButton item={item} current={item.edition_id === editionId} onSelect={onSelectVersion} /></li>)}
          </ul>
          {others.length > 0 && (
            <>
              <button type="button" className="studio-text-link version-others-toggle" aria-expanded={othersOpen} onClick={() => { setOthersOpen((value) => !value); }}>
                {t(othersOpen ? strings.concepts.hideOtherCopies : strings.concepts.showOtherCopies, { count: others.length })}
              </button>
              {othersOpen && (
                <ul className="version-others">
                  {others.map((item) => <li key={item.edition_id}><VersionButton item={item} current={item.edition_id === editionId} onSelect={onSelectVersion} /></li>)}
                </ul>
              )}
            </>
          )}
        </nav>
      )}

      {version.has_proof && proof.isPending && <Skeleton className="concept-skeleton-strip" label={t(strings.concepts.loading)} />}
      {version.has_proof && proof.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.concepts.proofError)}</p>}
      {version.cover_group && <PdfCoverDirections concept={concept} version={version} onSelect={onSelectVersion} />}
      {proof.data && <CoverDirections concept={concept} proof={proof.data} />}

      {(!version.has_proof || proof.data) && (
        <BookReader
          concept={concept}
          editionId={editionId}
          leaves={leaves}
          startLeafId={startCover ? coverLeafId(startCover.slug) : null}
          markedLeafIds={markedLeafIds}
        />
      )}

      <ResponsiveDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t(strings.concepts.completeTitle)}
        closeLabel={t(strings.studio.close)}
        size="sm"
        footer={(
          <div className="concept-dialog-foot">
            <Button shape="square" variant="ghost" onClick={() => { setConfirming(false); }}>{t(strings.studio.cancel)}</Button>
            <Button shape="square"
              variant="primary"
              pending={complete.isPending}
              onClick={() => { complete.mutate({ editionId }, { onSuccess: () => { setConfirming(false); } }); }}
              data-testid={selectors.concepts.completeConfirm}
            >
              {t(strings.concepts.completeConfirm)}
            </Button>
          </div>
        )}
      >
        <div className="concept-complete">
          <Seal glyph="check" size={56} />
          <p>{t(strings.concepts.completeBody, { title: concept.title, version: versionNumber(version.version) })}</p>
          {concept.review.open_findings + concept.review.open_flags > 0 && (
            <p className="studio-notice">{t(strings.concepts.completeOpenWarning, { count: concept.review.open_findings + concept.review.open_flags })}</p>
          )}
          {complete.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.concepts.completeError)}</p>}
        </div>
      </ResponsiveDialog>
    </article>
    </div>
    {beside
      ? <ReviewRail {...panel} tab={tab} onTab={setTab} composer={composer} />
      : (
        <>
          <ReviewDock count={findings.data?.length ?? 0} onOpen={() => { setTab("feedback"); setSheetOpen(true); }} />
          <ReviewSheet {...panel} tab={tab} onTab={setTab} composer={composer} open={sheetOpen} onOpenChange={setSheetOpen} />
        </>
      )}
    </div>
  );
}

function VersionButton({ item, current, onSelect }: { item: ConceptVersion; current: boolean; onSelect: (editionId: string) => void }) {
  const { t } = useTranslation();
  const qualifier = versionQualifier(item.version);
  return (
    <button type="button" className="version-chip" aria-current={current} onClick={() => { onSelect(item.edition_id); }}>
      <span className="version-chip-number">{item.version ? t(strings.concepts.versionShort, { version: versionNumber(item.version) }) : shortId(item.edition_id)}</span>
      {item.interactive && <span>{t(strings.concepts.interactive)}</span>}
      {qualifier && <span className="version-chip-note">{qualifier}</span>}
      {item.is_featured && <span className="version-chip-note">{t(strings.concepts.versionCurrent)}</span>}
      {item.rating !== null && <span className="version-chip-note studio-mono">{t(strings.concepts.ratingOutOfTen, { rating: item.rating })}</span>}
    </button>
  );
}
