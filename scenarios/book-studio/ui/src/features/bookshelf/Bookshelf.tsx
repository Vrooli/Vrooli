import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Skeleton } from "@vrooli/react-component-library/Skeleton/1";
import { Switch } from "@vrooli/react-component-library/Switch/1";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useBooks, useConcepts, usePortfolioConfig } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { initialOf } from "../../lib/bookFormat";
import { ShelfStage } from "../motion/ShelfStage";
import { layoutShelf, metricsForWidth, type Placement } from "./shelfLayout";
import { useShelfItems } from "./useShelfItems";
import "./bookshelf.css";

const GROUPING_KEY = "book-studio.shelf.grouping";
const PROOFS_KEY = "book-studio.shelf.proofs";
const FALLBACK_WIDTH = 960;
const FLIGHT_MS = 720;
const FLIGHT_STAGGER_MS = 48;
const FLIGHT_LIFT = 0.16;

function readStored(key: string): string | null {
  try { return window.localStorage.getItem(key); } catch { return null; }
}
function writeStored(key: string, value: string) {
  try { window.localStorage.setItem(key, value); } catch { /* storage can be denied; the choice then lasts for this visit */ }
}
function prefersReducedMotion(): boolean {
  return typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

/**
 * Finished books standing on shelves, arranged by whichever grouping the
 * operator picks. Layout is computed once (shelfLayout) and drawn twice: as
 * real links and images here, and by the motion stage when it is available.
 * When the arrangement changes, every book flies to its new place.
 */
export function Bookshelf() {
  const { t } = useTranslation();
  const books = useBooks();
  const concepts = useConcepts();
  const config = usePortfolioConfig();
  const groupings = useMemo(() => config.data?.groupings ?? [], [config.data]);
  const [groupingId, setGroupingId] = useState(() => readStored(GROUPING_KEY) ?? "");
  const [includeProofs, setIncludeProofs] = useState(() => readStored(PROOFS_KEY) !== "false");
  const grouping = groupings.find((item) => item.id === groupingId)
    ?? groupings.find((item) => item.id === config.data?.default_grouping)
    ?? groupings[0];

  const labels = useMemo(() => ({ inProof: t(strings.shelf.groupInProof), unsorted: t(strings.shelf.groupUnsorted) }), [t]);
  const { entries, groups } = useShelfItems(books.data?.books ?? [], concepts.data?.concepts ?? [], grouping, includeProofs, labels);

  const frame = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(FALLBACK_WIDTH);
  useEffect(() => {
    const element = frame.current;
    if (!element) return;
    const measure = () => { if (element.clientWidth > 0) setWidth(element.clientWidth); };
    measure();
    if (typeof ResizeObserver !== "function") return;
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => { observer.disconnect(); };
  }, []);

  const layout = useMemo(() => layoutShelf(entries, groups, metricsForWidth(width)), [entries, groups, width]);
  const placed = useMemo(() => new Map(layout.placements.map((placement) => [placement.key, placement])), [layout]);
  const [stageDrawing, setStageDrawing] = useState(false);
  useShelfFlight(frame, layout.placements, grouping?.id ?? "", stageDrawing);

  const bookCount = books.data?.counts.books ?? 0;
  const loading = books.isPending || config.isPending;
  const failed = books.isError || config.isError;

  return (
    <div className="studio-page shelf-page" data-testid={selectors.shelf.surface}>
      <header className="concept-head">
        <p className="slug">
          <span>{t(strings.shelf.countBooks, { count: bookCount })}</span>
          {includeProofs && <span>{t(strings.shelf.countProofs, { count: entries.filter((entry) => entry.kind === "proof").length })}</span>}
        </p>
        <h1 className="concept-title">{t(strings.shelf.title)}</h1>
        <p className="concept-subtitle">{t(strings.shelf.subtitle)}</p>
      </header>

      <div className="shelf-toolbar">
        {groupings.length > 0 && (
          <div className="shelf-arrange">
            <span className="studio-eyebrow" id="shelf-arrange-label">{t(strings.shelf.arrangeBy)}</span>
            <Tabs
              variant="segmented"
              density="compact"
              mode="controlled"
              ariaLabel={t(strings.shelf.arrangeBy)}
              active={grouping?.id ?? ""}
              onChange={(id) => { setGroupingId(id); writeStored(GROUPING_KEY, id); }}
              itemTestId={(id) => selectors.shelf.grouping({ id })}
              items={groupings.map((item) => ({ id: item.id, label: item.label }))}
            />
          </div>
        )}
        <Switch
          label={t(strings.shelf.includeProofs)}
          checked={includeProofs}
          onCheckedChange={(checked) => { setIncludeProofs(checked); writeStored(PROOFS_KEY, String(checked)); }}
        />
      </div>

      {failed && (
        <div className="studio-notice" data-tone="error" role="alert">
          <p>{t(strings.shelf.loadError)}</p>
          <Button shape="square" variant="secondary" size="sm" onClick={() => { void books.refetch(); void config.refetch(); }}>{t(strings.studio.retry)}</Button>
        </div>
      )}
      {loading && <Skeleton className="shelf-skeleton" label={t(strings.shelf.loading)} />}

      <div ref={frame} className="shelf-frame">
        {!loading && !failed && entries.length === 0 && (
          <div className="shelf-empty" role="status">
            <p className="shelf-empty-title">{t(strings.shelf.emptyTitle)}</p>
            <p className="studio-muted">{t(strings.shelf.emptyBody)}</p>
            <Link className="studio-text-link" to="/concepts">{t(strings.shelf.emptyAction)}</Link>
          </div>
        )}
        {entries.length > 0 && (
          <div className="shelf" style={{ blockSize: layout.height }} data-stage={stageDrawing ? "rive" : "dom"} data-testid={selectors.shelf.shelf}>
            <ShelfStage layout={layout} entries={entries} arrangement={grouping?.id ?? ""} onDrawingChange={setStageDrawing} />
            {layout.boards.map((board) => (
              <div key={board.row} className="shelf-board" style={{ insetInlineStart: board.x, insetBlockStart: board.y, inlineSize: board.width }} aria-hidden="true" />
            ))}
            {layout.labels.map((label) => (
              <h2 key={label.id} className="shelf-label" style={{ transform: `translate(${String(label.x)}px, ${String(label.y)}px)` }} data-testid={selectors.shelf.group}>
                {label.label}<span className="studio-tab-count">{label.count}</span>
              </h2>
            ))}
            <ul className="shelf-books">
              {entries.map((entry) => {
                const placement = placed.get(entry.key);
                if (!placement) return null;
                return (
                  <li key={entry.key}>
                    <Link
                      to={entry.href}
                      className="shelf-book"
                      data-kind={entry.kind}
                      data-key={entry.key}
                      data-drawn={stageDrawing && entry.cover ? "stage" : "dom"}
                      data-testid={selectors.shelf.book}
                      aria-label={entry.kind === "proof" ? t(strings.shelf.proofLabel, { title: entry.title }) : entry.title}
                      style={{
                        transform: `translate(${String(placement.x)}px, ${String(placement.y)}px)`,
                        inlineSize: placement.w,
                        blockSize: placement.h,
                        ["--depth" as string]: `${String(placement.depth)}px`,
                        ["--spine" as string]: entry.spine ?? undefined,
                      }}
                    >
                      <span className="shelf-book-art">
                        {entry.cover
                          ? <img src={entry.cover} alt="" loading="lazy" decoding="async" />
                          : <span className="cover-blank" aria-hidden="true">{initialOf(entry.title)}</span>}
                        {entry.kind === "proof" && <span className="shelf-proof-band" aria-hidden="true">{t(strings.shelf.proofBand)}</span>}
                      </span>
                    </Link>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
    </div>
  );
}

/**
 * The flight, drawn with the Web Animations API when the motion stage is not
 * drawing: each book lifts, travels on an arc and settles, staggered by its
 * place on the shelf. Skipped for reduced motion and for the first layout.
 */
function useShelfFlight(frame: React.RefObject<HTMLDivElement>, placements: readonly Placement[], arrangement: string, stageDrawing: boolean) {
  const previous = useRef<{ arrangement: string; at: Map<string, Placement> } | null>(null);
  useLayoutEffect(() => {
    const before = previous.current;
    previous.current = { arrangement, at: new Map(placements.map((placement) => [placement.key, placement])) };
    const root = frame.current;
    if (!before || !root || stageDrawing || before.arrangement === arrangement || prefersReducedMotion()) return;
    let order = 0;
    for (const placement of placements) {
      const from = before.at.get(placement.key);
      if (!from || (from.x === placement.x && from.y === placement.y)) continue;
      const element = root.querySelector<HTMLElement>(`[data-key="${CSS.escape(placement.key)}"]`);
      if (!element || typeof element.animate !== "function") continue;
      const dx = placement.x - from.x;
      const dy = placement.y - from.y;
      const distance = Math.hypot(dx, dy);
      const lift = Math.min(120, 36 + distance * FLIGHT_LIFT);
      const tilt = Math.max(-7, Math.min(7, dx / 60));
      const midX = from.x + dx / 2;
      const midY = from.y + dy / 2 - lift;
      element.animate([
        { transform: `translate(${String(from.x)}px, ${String(from.y)}px) scale(1) rotate(0deg)`, zIndex: 2 },
        { transform: `translate(${String(midX)}px, ${String(midY)}px) scale(1.14) rotate(${String(tilt)}deg)`, zIndex: 2, offset: 0.5 },
        { transform: `translate(${String(placement.x)}px, ${String(placement.y)}px) scale(1) rotate(0deg)`, zIndex: 2 },
      ], { duration: FLIGHT_MS, delay: order * FLIGHT_STAGGER_MS, easing: "cubic-bezier(.77, 0, .175, 1)", fill: "backwards" });
      order += 1;
    }
  }, [frame, placements, arrangement, stageDrawing]);
}
