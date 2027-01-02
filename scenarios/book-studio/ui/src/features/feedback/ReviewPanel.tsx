import { MessageSquareText, SquareDashedMousePointer } from "lucide-react";
import { useLayoutEffect, useRef, type ReactNode, type RefObject } from "react";
import { Link } from "react-router-dom";

import { BottomSheet } from "@vrooli/react-component-library/BottomSheet/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { Skeleton } from "@vrooli/react-component-library/Skeleton/1";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";

import type { Finding, Flag, ProofRecord, QualityConfig } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { closedFlagStatuses, closedStatuses } from "../concepts/closedStatuses";
import { aspectLabel, ratingAspects } from "./aspects";
import { AssessorMark } from "./AssessorMark";
import { Composer, type ComposerHandle } from "./Composer";
import { InputsPanel } from "./InputsPanel";
import type { Leaf } from "./leaves";
import type { ReferenceRating } from "./reference";
import { scorecard } from "./scorecard";
import { useReviewSession } from "./session";
import { Thread } from "./Thread";
import "./feedback.css";

export type PanelTab = "feedback" | "inputs";

export interface ReviewPanelData {
  editionId: string;
  /** "The Very Best Puddle v0.1.0". */
  savedTo: string;
  config: QualityConfig | null;
  proof: ProofRecord | null;
  leaves: readonly Leaf[];
  findings: readonly Finding[] | undefined;
  findingsFailed: boolean;
  flags: readonly Flag[];
  /** What each aspect scored on the earlier version of this book. */
  reference: Readonly<Record<string, ReferenceRating>>;
}

interface HostProps extends ReviewPanelData {
  tab: PanelTab;
  onTab: (tab: PanelTab) => void;
  composer: RefObject<ComposerHandle>;
}

function isScrollable(element: HTMLElement): boolean {
  const overflow = getComputedStyle(element).overflowY;
  return (overflow === "auto" || overflow === "scroll") && element.scrollHeight > element.clientHeight;
}

/** Move the nearest scrolling ancestor to its end, wherever the panel is hosted. */
function scrollToEnd(node: HTMLElement | null) {
  for (let element = node?.parentElement; element; element = element.parentElement) {
    if (isScrollable(element)) { element.scrollTop = element.scrollHeight; return; }
  }
}

function PanelTabs({ tab, onTab, count }: { tab: PanelTab; onTab: (tab: PanelTab) => void; count: number }) {
  const { t } = useTranslation();
  return (
    <Tabs
      variant="underline"
      density="compact"
      mode="controlled"
      ariaLabel={t(strings.feedback.panelLabel)}
      active={tab}
      onChange={(id) => { onTab(id === "inputs" ? "inputs" : "feedback"); }}
      testId={selectors.feedback.tabs}
      itemTestId={(id) => selectors.feedback.tab({ tab: id })}
      items={[
        { id: "feedback", label: t(strings.feedback.tabFeedback), badge: count > 0 ? <span className="studio-tab-count">{count}</span> : undefined },
        { id: "inputs", label: t(strings.feedback.tabInputs) },
      ]}
    />
  );
}

/** Where the edition stands: its newest rating for each aspect, and what is still open on it. */
function Scorecard({ findings, flags, config }: { findings: readonly Finding[]; flags: readonly Flag[]; config: QualityConfig }) {
  const { t } = useTranslation();
  const rows = scorecard(findings, flags, closedStatuses(config), closedFlagStatuses(config), config.auto_flag?.clear_rating ?? null);
  if (rows.length === 0) return null;
  const aspects = [...ratingAspects(config, t(strings.feedback.overall)), ...config.facets.map((facet) => ({ id: facet.id, label: facet.short_label ?? facet.label }))];
  return (
    <ul className="scorecard" aria-label={t(strings.feedback.scorecardLabel)} data-testid={selectors.feedback.facets}>
      {rows.map((row) => {
        const state = row.open > 0 ? "open" : row.flagged > 0 ? "flagged" : "rated";
        const detail = [
          row.open > 0 ? t(strings.concepts.openFeedback, { count: row.open }) : null,
          row.flagged > 0 ? t(strings.concepts.openFlags, { count: row.flagged }) : null,
        ].filter(Boolean).join(" · ");
        return (
          <li key={row.id} className="score" data-state={state}>
            {row.rating !== null && <span className="score-value">{row.rating}<AssessorMark assessor={row.assessor} /></span>}
            <span className="score-name">{aspectLabel(aspects, row.id)}</span>
            {detail && <span className="score-detail">{detail}</span>}
          </li>
        );
      })}
    </ul>
  );
}

function FeedbackBody({ editionId, config, leaves, findings, findingsFailed, flags }: ReviewPanelData) {
  const { t } = useTranslation();
  const end = useRef<HTMLDivElement>(null);
  const count = findings?.length ?? 0;
  const flagCount = flags.length;
  const ready = Boolean(config && findings);
  // The newest message sits at the bottom, next to the text box, so that is where the thread opens and where it goes after a send.
  useLayoutEffect(() => { if (ready) scrollToEnd(end.current); }, [ready, count, flagCount]);

  if (findingsFailed) return <p className="studio-notice" data-tone="error" role="alert">{t(strings.feedback.loadError)}</p>;
  if (!config || !findings) return <Skeleton className="panel-skeleton" label={t(strings.concepts.loading)} />;
  const here = flags.filter((flag) => flag.edition_id === editionId);
  return (
    <>
      <Scorecard findings={findings} flags={here} config={config} />
      <p className="panel-ledger"><Link className="studio-text-link" to="/review/ledger">{t(strings.feedback.openLedger)}</Link></p>
      <Thread findings={findings} flags={flags} editionId={editionId} config={config} leaves={leaves} />
      <div ref={end} />
    </>
  );
}

function body(props: HostProps): { scroll: ReactNode; composer: ReactNode } {
  if (props.tab === "inputs") {
    return {
      scroll: props.config ? <InputsPanel editionId={props.editionId} proof={props.proof} config={props.config} /> : null,
      composer: null,
    };
  }
  return {
    scroll: <FeedbackBody {...props} />,
    composer: props.config ? <Composer ref={props.composer} config={props.config} leaves={props.leaves} savedTo={props.savedTo} reference={props.reference} /> : null,
  };
}

/** Beside the book on a wide screen: the thread scrolls, the text box stays put. */
export function ReviewRail(props: HostProps) {
  const { t } = useTranslation();
  const { scroll, composer } = body(props);
  return (
    <aside className="review-rail" aria-label={t(strings.feedback.panelLabel)} data-testid={selectors.feedback.section}>
      <div className="review-rail-tabs"><PanelTabs tab={props.tab} onTab={props.onTab} count={props.findings?.length ?? 0} /></div>
      <div className="review-rail-scroll" data-tab={props.tab}>{scroll}</div>
      {composer && <div className="review-rail-composer">{composer}</div>}
    </aside>
  );
}

interface SheetProps extends HostProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** The same panel on a phone, raised over the book as a sheet. */
export function ReviewSheet({ open, onOpenChange, ...props }: SheetProps) {
  const { t } = useTranslation();
  const { scroll, composer } = body(props);
  return (
    <BottomSheet
      open={open}
      onOpenChange={onOpenChange}
      title={props.savedTo}
      ariaLabel={t(strings.feedback.heading)}
      closeLabel={t(strings.studio.close)}
      showCloseButton
      avoidKeyboard
      testId={selectors.feedback.sheet}
      subheader={<div className="review-sheet-tabs"><PanelTabs tab={props.tab} onTab={props.onTab} count={props.findings?.length ?? 0} /></div>}
      footer={composer ? <div className="review-sheet-composer">{composer}</div> : undefined}
      contentClassName="review-sheet-scroll"
    >
      {scroll}
    </BottomSheet>
  );
}

interface DockProps {
  count: number;
  onOpen: () => void;
}

/**
 * The phone's way into feedback: a bar under the book that is always in
 * reach. It turns marking on and off, shows what is already attached, and
 * opens the sheet to write.
 */
export function ReviewDock({ count, onOpen }: DockProps) {
  const { t } = useTranslation();
  const session = useReviewSession();
  const { draft, marking } = session;
  const attached = draft.marks.length + draft.files.length;
  const preview = draft.text.trim();
  return (
    <div className="review-dock" data-marking={marking} data-testid={selectors.feedback.dock}>
      <IconButton
        surface="soft"
        aria-label={t(marking ? strings.feedback.markDone : strings.feedback.markStart)}
        aria-pressed={marking}
        onClick={() => { if (!marking) session.revealReader(); session.setMarking(!marking); }}
        data-testid={selectors.feedback.dockMark}
      >
        <SquareDashedMousePointer aria-hidden="true" />
      </IconButton>
      <button type="button" className="dock-field" data-filled={preview.length > 0} onClick={onOpen} data-testid={selectors.feedback.dockOpen}>
        <span className="dock-field-text">{preview || (marking ? (attached > 0 ? "" : t(strings.feedback.markHintShort)) : t(strings.feedback.dockPlaceholder))}</span>
        {attached > 0 && <span className="dock-attached">{t(strings.feedback.attachedCount, { count: attached })}</span>}
      </button>
      {marking
        ? <Button shape="square" variant="primary" size="sm" onClick={() => { session.setMarking(false); onOpen(); }}>{t(strings.feedback.dockWrite)}</Button>
        : (
          <button type="button" className="dock-thread" aria-label={t(strings.feedback.threadCount, { count })} onClick={onOpen}>
            <MessageSquareText aria-hidden="true" />
            <span>{count}</span>
          </button>
        )}
    </div>
  );
}
