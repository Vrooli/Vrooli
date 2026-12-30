import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent } from "react";
import { useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useDraftGuard } from "../data/liveChanges";
import { undoLapsed } from "../data/undo";
import { useCaptureGoals, useCaptureSearch, useCommitCapture, useDayFit, useRecentCaptures, type CaptureHit, type Captured } from "../data/capture";
import {
  captureCommand, matchingPages, nextEditableChip, readCapture, removeChip, setChip,
  type ChipKind, type ChipOverrides, type ChipValue,
} from "../model/capture";
import { monthDay } from "../model/format";
import { addDays, hm, isoOf, type IsoDate } from "../model/time";
import { PAGES, type PageKey } from "../shell/nav";
import { useOverlays } from "../state/overlays";
import { useToast } from "../state/toast";
import { Icon } from "../ui/Icon";
import { Chips, Destination, Matches, Mirror, Suggestions, useDayLabel, type PageMatch } from "./capturePieces";
import { Rich } from "./Rich";

const JUST_NOW_MS = 60_000;

/** "just now", "captured today", "captured yesterday", "captured Dec 16" — as v4 notes captures. */
function useCapturedWhen(today: IsoDate): (ms: number) => string {
  const { t } = useTranslation();
  const s = strings.observatory.capture.when;
  return (ms) => {
    if (Date.now() - ms < JUST_NOW_MS) return t(s.justNow);
    const day = isoOf(new Date(ms));
    if (day === today) return t(s.today);
    if (day === addDays(today, -1)) return t(s.yesterday);
    return t(s.on, { date: monthDay(day) });
  };
}

/** The capture palette; `layers.tsx` mounts it while open, each opening starting from its seed text. */
export function CapturePalette({ seed }: { seed: string }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const toast = useToast();
  const { closePalette, openDrawer } = useOverlays();
  const goals = useCaptureGoals();
  const recent = useRecentCaptures();
  const commitCapture = useCommitCapture();

  const [text, setText] = useState(seed);
  const [overrides, setOverrides] = useState<ChipOverrides>({});
  const [editing, setEditing] = useState<ChipKind | null>(null);
  const [saving, setSaving] = useState(false);
  useDraftGuard(text.trim().length > 0 || Object.keys(overrides).length > 0 || saving);
  const input = useRef<HTMLInputElement>(null);
  const mirror = useRef<HTMLDivElement>(null);

  const today: IsoDate = isoOf(new Date());
  const dayLabel = useDayLabel(today);
  const capturedWhen = useCapturedWhen(today);
  const state = useMemo(() => readCapture(text, overrides, { today, goals }), [text, overrides, today, goals]);
  const fit = useDayFit(state.title ? state.chips.day?.value ?? null : null);
  const hits = useCaptureSearch(text);
  const pages = useMemo<PageMatch[]>(() => {
    if (!text.trim()) return [];
    const all = (Object.keys(PAGES) as PageKey[]).map((key) => ({ key, label: t(strings.observatory.nav[key]) }));
    return matchingPages(text, all);
  }, [text, t]);

  // The field takes the keyboard as soon as the palette opens.
  useEffect(() => { input.current?.focus(); }, []);

  // The highlighted copy scrolls with the field so the marks stay under the words.
  useLayoutEffect(() => {
    if (mirror.current && input.current) mirror.current.scrollLeft = input.current.scrollLeft;
  });

  const refocus = () => input.current?.focus();
  const editChip = (kind: ChipKind) => setEditing((current) => (current === kind ? null : kind));
  const pickChip = <K extends ChipKind>(kind: K, value: ChipValue[K]) => {
    setOverrides((o) => setChip(o, kind, value));
    setEditing(null);
    refocus();
  };
  const dropChip = (kind: ChipKind) => {
    setOverrides((o) => removeChip(o, state.tokens, kind));
    setEditing(null);
    refocus();
  };

  const confirm = useCallback((done: Captured) => {
    const s = strings.observatory.capture;
    const undo = done.undo ? () => {
      done.undo?.().catch((error: unknown) => toast(undoLapsed(error) ? t(s.undoExpired) : t(s.failed, { message: error instanceof Error ? error.message : String(error) })));
    } : undefined;
    if (done.kind === "routine") {
      const rep = state.chips.rep?.value ?? "";
      toast(<Rich k={s.repeating} values={{ title: done.title, rep, time: hm(state.chips.time?.value ?? 0) }} />, { undo });
    } else if (done.kind === "placed" && done.placement) {
      const { date, start } = done.placement;
      toast(<Rich k={start === undefined ? s.added : s.addedAt} values={{ title: done.title, day: dayLabel(date), time: start === undefined ? "" : hm(start) }} />, { undo });
    } else {
      toast(<Rich k={s.captured} values={{ title: done.title }} />, { undo });
    }
  }, [state.chips, t, toast, dayLabel]);

  const commit = async () => {
    const command = captureCommand(state, today);
    if (typeof command === "string" || saving) return;
    setSaving(true);
    try {
      const done = await commitCapture(command);
      closePalette();
      confirm(done);
    } catch (error) {
      setSaving(false);
      toast(t(strings.observatory.capture.failed, { message: error instanceof Error ? error.message : String(error) }));
    }
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") { e.preventDefault(); void commit(); return; }
    if (e.key === "Tab" && text) { e.preventDefault(); setEditing((current) => nextEditableChip(current)); return; }
    // Esc closes an open chip editor first; the shell closes the palette.
    if (e.key === "Escape" && editing) { e.stopPropagation(); setEditing(null); }
  };

  const onPaletteClick = (e: MouseEvent) => {
    if (editing && !(e.target as Element).closest(".ped,.pv,.padd")) setEditing(null);
  };

  const openHit = (hit: CaptureHit) => {
    if (hit.kind === "goal") { closePalette(); void navigate(`${PAGES.goals.path}/${encodeURIComponent(hit.id)}`); return; }
    openDrawer(hit.kind === "work" ? { kind: "task", id: hit.id } : { kind: "event", id: hit.id });
  };
  const goPage = (key: PageKey) => { closePalette(); void navigate(PAGES[key].path); };

  return (
    <div className="scrim" role="presentation" onClick={(e) => { if (e.target === e.currentTarget) closePalette(); }}>
      <div className="glass strong palette" role="presentation" onClick={onPaletteClick}>
        <div className="pal-in">
          <span className="plusi"><Icon name="plus" /></span>
          <div className="pal-field">
            <div className="mirror" id="pmirror" ref={mirror}><Mirror text={text} tokens={state.tokens} overrides={overrides} /></div>
            <input
              id="palin"
              ref={input}
              value={text}
              placeholder={t(strings.observatory.capture.placeholder)}
              autoComplete="off"
              enterKeyHint="done"
              spellCheck={false}
              aria-label={t(strings.observatory.capture.inputLabel)}
              onChange={(e) => { setText(e.target.value); if (!e.target.value) setOverrides({}); setEditing(null); }}
              onScroll={(e) => { if (mirror.current) mirror.current.scrollLeft = e.currentTarget.scrollLeft; }}
              onKeyDown={onKeyDown}
            />
          </div>
        </div>
        <div className="pchips" id="pchips" style={text ? undefined : { display: "none" }}>
          {text ? <Chips state={state} today={today} goals={goals} editing={editing} onEdit={editChip} onRemove={dropChip} onPick={pickChip} /> : null}
        </div>
        <div id="pdest"><Destination state={state} today={today} goals={goals} fit={fit.data} /></div>
        <div id="pbody">
          {text.trim()
            ? <Matches pages={pages} hits={hits} onPage={goPage} onHit={openHit} />
            : <Suggestions recent={recent} capturedWhen={capturedWhen} onTry={(q) => { setText(q); setOverrides({}); refocus(); }} onOpen={(id) => openDrawer({ kind: "inbox", id })} />}
        </div>
        <div className="pfoot">
          <span><kbd>{t(strings.observatory.capture.keys.enter)}</kbd> {t(strings.observatory.capture.foot.add)}</span>
          <span><kbd>{t(strings.observatory.capture.keys.tab)}</kbd> {t(strings.observatory.capture.foot.edit)}</span>
          <span><kbd>{t(strings.observatory.capture.keys.esc)}</kbd> {t(strings.observatory.capture.foot.close)}</span>
          <span className="spacer" />
          <span>{t(strings.observatory.capture.foot.search)}</span>
        </div>
      </div>
    </div>
  );
}
