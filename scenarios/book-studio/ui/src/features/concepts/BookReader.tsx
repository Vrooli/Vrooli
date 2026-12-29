import { ChevronLeft, ChevronRight, Paperclip, SquareDashedMousePointer } from "lucide-react";
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";

import { Link } from "react-router-dom";

import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";

import { editionFileUrl, type ConceptDetail, type MarkPoint, type MarkRegion } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useKeyShortcut } from "../../hooks/useKeyShortcut";
import { useTranslation } from "../../i18n";
import { leafMark, type Leaf } from "../feedback/leaves";
import { MarkLayer } from "../feedback/MarkLayer";
import { MARK_KEY_LABEL, renderMarkThumb } from "../feedback/marks";
import { useReviewSession } from "../feedback/session";

interface BookReaderProps {
  concept: ConceptDetail;
  editionId: string;
  /** Every cover direction, then every spread. Empty when the edition has no proof. */
  leaves: readonly Leaf[];
  /** Where the reader opens: the cover the concept is represented by. */
  startLeafId: string | null;
  /** Leaves that saved feedback points at; the strip shows a dot on each. */
  markedLeafIds: ReadonlySet<string>;
}

const SWIPE_DISTANCE = 48;
const PENCIL_FALLBACK = "#1D4FA5";

function pencilInk(): string {
  return getComputedStyle(document.documentElement).getPropertyValue("--studio-pencil").trim() || PENCIL_FALLBACK;
}

/**
 * Read the whole book in order: every cover direction, then each spread.
 * Arrow keys and a horizontal swipe turn the page; the strip below jumps.
 * In mark mode the page takes marks instead: drag a box or press for a pin,
 * and the marked spot is attached to the feedback being written.
 */
export function BookReader({ concept, editionId, leaves, startLeafId, markedLeafIds }: BookReaderProps) {
  const { t } = useTranslation();
  const session = useReviewSession();
  const { marking, shown } = session;
  const start = Math.max(0, leaves.findIndex((leaf) => leaf.id === startLeafId));
  const [index, setIndex] = useState(start);
  const [direction, setDirection] = useState<"forward" | "back">("forward");
  const swipeStart = useRef<number | null>(null);
  const swiped = useRef(false);
  const strip = useRef<HTMLOListElement>(null);
  const section = useRef<HTMLElement>(null);
  const image = useRef<HTMLImageElement>(null);

  useEffect(() => {
    // Keep the current thumbnail in view by scrolling the strip only; scrollIntoView would also move the page.
    const list = strip.current;
    const current = list?.querySelector<HTMLElement>('[aria-current="true"]');
    if (!list || !current) return;
    list.scrollLeft = Math.max(0, current.offsetLeft - (list.clientWidth - current.offsetWidth) / 2);
  }, [index]);

  // The thread or a cover asked to see a leaf: turn to it and bring the reader into view.
  useEffect(() => {
    if (!shown) return;
    const target = leaves.findIndex((leaf) => leaf.id === shown.leafId);
    if (target >= 0) setIndex(target);
    const stage = section.current?.closest<HTMLElement>("[data-review-stage]");
    if (section.current && stage && typeof stage.scrollTo === "function") stage.scrollTo({ top: section.current.offsetTop - 16, behavior: "smooth" });
  }, [shown, leaves]);

  // Escape leaves mark mode from anywhere, including the text box.
  useKeyShortcut("Escape", () => { session.setMarking(false); }, { enabled: marking, whileTyping: true });

  const pdfOnly = concept.versions.find((item) => item.edition_id === editionId)?.pdf_only;
  const files = (
    <p className="reader-files">
      <a className="studio-text-link" href={editionFileUrl(editionId, pdfOnly ? "pdf" : "whole-book", true)} target="_blank" rel="noreferrer">{t(strings.concepts.openWholeBook)}</a>
      {!pdfOnly && <>
        <a className="studio-text-link" href={editionFileUrl(editionId, "pdf", true)} target="_blank" rel="noreferrer">{t(strings.concepts.openInteriorPdf)}</a>
        <a className="studio-text-link" href={editionFileUrl(editionId, "epub")}>{t(strings.concepts.openEpub)}</a>
      </>}
      <Link className="studio-text-link" to={`/revisions?edition=${editionId}`}>{t(strings.concepts.openRevisions)}</Link>
    </p>
  );

  if (leaves.length === 0) {
    return (
      <section className="studio-section" aria-labelledby="reader-heading" data-testid={selectors.concepts.reader}>
        <div className="studio-section-head"><h3 id="reader-heading">{t(strings.concepts.readerHeading)}</h3></div>
        <p className="studio-muted">{t(strings.concepts.readerFilesOnly)}</p>
        {files}
        <iframe className="reader-frame" title={t(strings.concepts.readerFrameTitle, { title: concept.title })} src={`${editionFileUrl(editionId, "pdf", true)}#view=FitH`} />
      </section>
    );
  }

  const position = Math.min(index, leaves.length - 1);
  const leaf = leaves[position];
  if (!leaf) return null;
  const leafLabel = leaf.kind === "cover" ? t(strings.concepts.readerCoverNamed, { style: leaf.name }) : t(strings.concepts.readerPages, { pages: leaf.name });
  const pending = session.draft.marks.flatMap((mark, markIndex) => (mark.leafId === leaf.id ? [{ mark, number: markIndex + 1 }] : []));
  const shownHere = shown?.leafId === leaf.id ? shown.mark : null;

  function go(next: number) {
    const clamped = Math.max(0, Math.min(leaves.length - 1, next));
    if (clamped === position) return;
    setDirection(clamped > position ? "forward" : "back");
    setIndex(clamped);
    if (shown) session.clearShown();
  }
  function onKeyDown(event: KeyboardEvent<HTMLButtonElement>) {
    const rtl = getComputedStyle(event.currentTarget).direction === "rtl";
    if (event.key === "ArrowRight") { event.preventDefault(); go(position + (rtl ? -1 : 1)); }
    if (event.key === "ArrowLeft") { event.preventDefault(); go(position + (rtl ? 1 : -1)); }
    if (event.key === "Home") { event.preventDefault(); go(0); }
    if (event.key === "End") { event.preventDefault(); go(leaves.length - 1); }
  }
  function onPointerUp(event: PointerEvent<HTMLButtonElement>) {
    const from = swipeStart.current;
    swipeStart.current = null;
    if (from === null || event.pointerType === "mouse") return;
    const travel = event.clientX - from;
    if (Math.abs(travel) < SWIPE_DISTANCE) return;
    swiped.current = true;
    go(position + (travel < 0 ? 1 : -1));
  }
  function onPageClick() {
    // A swipe already turned the page; the click that follows it must not turn another.
    if (swiped.current) { swiped.current = false; return; }
    go(position + 1);
  }
  function attach(shape: { region?: MarkRegion; point?: MarkPoint }) {
    if (!leaf) return;
    const mark = { ...leafMark(leaf), ...shape };
    const thumb = image.current?.complete ? renderMarkThumb(image.current, mark, pencilInk()) : null;
    session.addMark({ leafId: leaf.id, mark, thumb });
    if (shown) session.clearShown();
  }

  return (
    <section className="studio-section" aria-labelledby="reader-heading" ref={section} data-testid={selectors.concepts.reader}>
      <div className="studio-section-head">
        <h3 id="reader-heading">{t(strings.concepts.readerHeading)}</h3>
        <p className="slug" aria-live="polite">
          <span>{leafLabel}</span>
          <span>{t(strings.concepts.readerPosition, { current: position + 1, total: leaves.length })}</span>
        </p>
      </div>
      <div className="reader-stage" data-marking={marking}>
        <IconButton className="reader-turn" data-side="back" aria-label={t(strings.concepts.readerPrevious)} surface="soft" shape="circle" disabled={position === 0} onClick={() => { go(position - 1); }}>
          <ChevronLeft aria-hidden="true" />
        </IconButton>
        <div className="reader-sheet">
          {/* The page itself is the control: press or swipe to turn, arrow keys when focused. */}
          <button
            type="button"
            className="reader-page"
            aria-roledescription={t(strings.concepts.readerRole)}
            aria-label={t(strings.concepts.readerLabel, { title: concept.title })}
            onKeyDown={onKeyDown}
            onClick={onPageClick}
            onPointerDown={(event) => { swipeStart.current = event.clientX; swiped.current = false; }}
            onPointerUp={onPointerUp}
            onPointerCancel={() => { swipeStart.current = null; }}
          >
            <img ref={image} key={leaf.id} className="reader-leaf" data-kind={leaf.kind} data-direction={direction} src={leaf.src} alt={t(strings.concepts.readerLeafAlt, { title: concept.title, label: leafLabel })} />
          </button>
          <MarkLayer
            pending={pending}
            shown={shownHere}
            marking={marking}
            label={t(strings.feedback.markSurface, { label: leafLabel })}
            onDraw={attach}
          />
        </div>
        <IconButton className="reader-turn" data-side="forward" aria-label={t(strings.concepts.readerNext)} surface="soft" shape="circle" disabled={position === leaves.length - 1} onClick={() => { go(position + 1); }}>
          <ChevronRight aria-hidden="true" />
        </IconButton>
      </div>
      {marking && <p className="reader-marking" role="status">{t(strings.feedback.markHint)}</p>}
      <ol className="reader-strip" ref={strip} aria-label={t(strings.concepts.readerStripLabel)}>
        {leaves.map((item, itemIndex) => {
          const label = item.kind === "cover" ? t(strings.concepts.readerCoverNamed, { style: item.name }) : t(strings.concepts.readerPages, { pages: item.name });
          const marked = markedLeafIds.has(item.id) || session.draft.marks.some((mark) => mark.leafId === item.id);
          return (
            <li key={item.id}>
              <button
                type="button"
                className="reader-thumb"
                data-kind={item.kind}
                data-marked={marked}
                aria-current={itemIndex === position}
                aria-label={marked ? t(strings.feedback.leafHasFeedback, { label }) : label}
                onClick={() => { go(itemIndex); }}
              >
                <img src={item.src} alt="" loading="lazy" decoding="async" />
              </button>
            </li>
          );
        })}
      </ol>
      <div className="reader-foot">
        <div className="reader-mark-tools">
          <Button
            shape="square"
            variant={marking ? "primary" : "secondary"}
            size="sm"
            aria-pressed={marking}
            aria-keyshortcuts={MARK_KEY_LABEL}
            icon={<SquareDashedMousePointer aria-hidden="true" />}
            onClick={() => { session.setMarking(!marking); }}
            data-testid={selectors.feedback.markToggle}
          >
            {t(marking ? strings.feedback.markDone : strings.feedback.markStart)}
            <kbd className="reader-key" aria-hidden="true">{MARK_KEY_LABEL}</kbd>
          </Button>
          <Button shape="square" variant="ghost" size="sm" icon={<Paperclip aria-hidden="true" />} onClick={() => { attach({}); session.compose(); }} data-testid={selectors.feedback.attachLeaf}>
            {t(leaf.kind === "cover" ? strings.feedback.attachCover : strings.feedback.attachPages)}
          </Button>
        </div>
        {files}
      </div>
    </section>
  );
}
