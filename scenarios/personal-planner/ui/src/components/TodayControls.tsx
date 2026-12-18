import { CalendarDays, FilePlus2, FileText, Moon, Play, Sparkles, Sun, SunMoon } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Popover, PopoverParts } from "@vrooli/react-component-library/Popover/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import type { FormEvent, ReactNode, RefObject } from "react";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";
import { TodayDraftDictation } from "./TodayDraftDictation";
import { TimelineDetailClose } from "./TimelineDetailClose";

export type TodayAppearanceChoice = "auto" | "day" | "night";
export type TodayTimelineView = "day" | "focus";
export type TodayTimelineItem = { id: string; label: string; detail: string; setup?: string; owner: string; startLabel: string; start: number; width: number; tone: string; end: number; lane: number };

const appearanceOptions: Record<TodayAppearanceChoice, { label: string; icon: ReactNode }> = {
  auto: { label: "Auto", icon: <SunMoon size={16} aria-hidden="true" /> },
  day: { label: "Day", icon: <Sun size={16} aria-hidden="true" /> },
  night: { label: "Night", icon: <Moon size={16} aria-hidden="true" /> },
};
const nextAppearance: Record<TodayAppearanceChoice, TodayAppearanceChoice> = { auto: "day", day: "night", night: "auto" };

export function TodayAppearanceControl({ choice, onChange }: { choice: TodayAppearanceChoice; onChange: (choice: TodayAppearanceChoice) => void }) {
  const current = appearanceOptions[choice];
  const next = nextAppearance[choice];
  return <IconButton type="button" className="appearance-toggle" surface="soft" size="lg" morph="auto" swapIdentity="today-appearance" iconKey={choice} aria-label={`Appearance: ${current.label}. Switch to ${appearanceOptions[next].label}`} onClick={() => onChange(next)}>{current.icon}</IconButton>;
}

export function TodayCaptureLink({ onClick, label = "Capture task" }: { onClick: () => void; label?: string }) {
  return <Button type="button" variant="ghost" className="capture-link" data-testid={selectors.todayCapture.trigger} icon={<FilePlus2 size={16} aria-hidden="true" />} onClick={onClick}>{label}</Button>;
}

export function TodayCaptureForm({ titleRef, title, description, minutes, source, error, locked, onTitleChange, onDescriptionChange, onMinutesChange, onSourceChange, onSubmit }: {
  titleRef: RefObject<HTMLInputElement>;
  title: string;
  description: string;
  minutes: string;
  source: string;
  error: string | null;
  locked: boolean;
  onTitleChange: (value: string) => void;
  onDescriptionChange: (value: string) => void;
  onMinutesChange: (value: string) => void;
  onSourceChange: (value: string) => void;
  onSubmit: (event: FormEvent<HTMLFormElement>) => void;
}) {
  return <form id="today-capture-form" className="capture-panel" onSubmit={onSubmit}>
    <FormField label="Task title" required control={<Input ref={titleRef} disabled={locked} aria-label="Task title" data-testid={selectors.todayCapture.title} value={title} onChange={(event) => onTitleChange(event.target.value)} required />} />
    {location.protocol === "https:" && /\bVrooliDraftDictation\/1\b/.test(navigator.userAgent) &&
      <TodayDraftDictation title={title} locked={locked} onTitleChange={onTitleChange}
        onReview={() => titleRef.current?.focus()} />}
    <FormField label="Why it matters" optionalLabel="(optional)" control={<Textarea disabled={locked} aria-label="Why it matters (optional)" value={description} onChange={(event) => onDescriptionChange(event.target.value)} rows={2} />} />
    <div className="capture-fields">
      <FormField label="Minutes" optionalLabel="(optional)" control={<Input disabled={locked} aria-label="Minutes (optional)" data-testid={selectors.todayCapture.minutes} type="number" min="0" max="1440" step="1" value={minutes} onChange={(event) => onMinutesChange(event.target.value)} />} />
      <FormField label="Source" optionalLabel="(optional)" control={<Input disabled={locked} aria-label="Source (optional)" value={source} onChange={(event) => onSourceChange(event.target.value)} />} />
    </div>
    {error && <p role="alert">{error}</p>}
    <button type="submit" hidden aria-hidden="true" />
  </form>;
}

export function TodayTaskActions({ focusLabel, pending, hasWork, onFocus, onOpenDraft, onCapture, onDefer, captureTestId }: {
  focusLabel: string;
  pending: boolean;
  hasWork: boolean;
  onFocus: () => void;
  onOpenDraft: () => void;
  onCapture: () => void;
  onDefer?: () => void;
  captureTestId?: string;
}) {
  const { t } = useTranslation();
  return <>
    <div className="task-actions">
      <Button type="button" className="primary-action" icon={<Play size={18} fill="currentColor" />} onClick={onFocus} disabled={pending} pending={pending} pendingLabel="Saving…">{focusLabel}</Button>
      {hasWork
        ? <Button type="button" className="quiet-action" variant="secondary" icon={<FileText size={18} aria-hidden="true" />} onClick={onOpenDraft}>Open draft</Button>
        : <Button type="button" data-testid={captureTestId} className="quiet-action" variant="secondary" icon={<FilePlus2 size={18} aria-hidden="true" />} onClick={onCapture}>Capture task</Button>}
    </div>
    {onDefer && <Button type="button" className="quiet-action next-step-snooze" variant="ghost" onClick={onDefer} disabled={pending}>{t(strings.schedulePlanning.notNow)}</Button>}
  </>;
}

export function TodayTimelineViewToggle({ view, onChange }: { view: TodayTimelineView; onChange: (view: TodayTimelineView) => void }) {
  return <div className="timeline-view-toggle" role="group" aria-label="Timeline view"><Button type="button" variant="ghost" className={view === "day" ? "selected" : ""} aria-pressed={view === "day"} icon={<CalendarDays size={14} aria-hidden="true" />} onClick={() => onChange("day")}>Day</Button><Button type="button" variant="ghost" className={view === "focus" ? "selected" : ""} aria-pressed={view === "focus"} icon={<Sparkles size={14} aria-hidden="true" />} onClick={() => onChange("focus")}>Focus</Button></div>;
}

export function TodayTimelineBlock({ item, startHour, span, open, onOpen, onClose }: { item: TodayTimelineItem; startHour: number; span: number; open: boolean; onOpen: () => void; onClose: () => void }) {
  const compact = item.width < 1;
  const durationLabel = compact ? item.detail.replace(/\s+min$/, "m") : item.detail;
  const visibleStart = Math.max(item.start, startHour);
  const visibleEnd = Math.min(item.end, startHour + span);
  const detail = item.setup ? `${item.detail} · ${item.setup}` : item.detail;
  return <Popover open={open} onOpenChange={(next) => next ? onOpen() : onClose()} placement="bottom-start" responsive="auto">
    <PopoverParts.Trigger asChild aria-label={`${item.label}, ${item.startLabel}, ${detail}${item.owner ? `, ${item.owner}` : ""}`}>
      <div role="button" tabIndex={0} data-full-title={item.label} title={item.label} className={`time-block ${item.tone}${compact ? " compact" : ""}`} style={{ left: `${((visibleStart - startHour) / span) * 100}%`, width: `${((visibleEnd - visibleStart) / span) * 100}%`, top: `calc(2rem + ${item.lane} * 6.2rem)` }} onKeyDown={(event) => { if (event.key === "Enter" || event.key === " ") { event.preventDefault(); onOpen(); } }}>
        <span className="time-block-time">{item.startLabel}</span><strong className="time-block-title">{item.label}</strong><span className="time-block-duration">{durationLabel}</span>
        {item.setup && <span className="time-block-setup">{item.setup}</span>}{item.owner && <small><span className="source-dot" />{item.owner}</small>}
      </div>
    </PopoverParts.Trigger>
    <PopoverParts.Content className="timeline-detail" aria-label="Timeline item details" initialFocus="none">
      <div><strong>{item.label}</strong><TimelineDetailClose active={open} className="today-close-button" label="Close timeline item" onClose={onClose} /></div>
      <p>{item.startLabel} · {detail}</p>{item.owner && <small>{item.owner}</small>}
    </PopoverParts.Content>
  </Popover>;
}
