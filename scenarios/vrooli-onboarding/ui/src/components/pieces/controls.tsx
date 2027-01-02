import { Button } from "@vrooli/react-component-library/Button/2";
import { Popover, PopoverContent, PopoverTrigger, usePopover } from "@vrooli/react-component-library/Popover/1";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { type ComponentProps, type KeyboardEvent, type ReactNode, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { type App, Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useChange } from "../../hooks/useChange";
import { t } from "../../i18n";
import { modesFor, modeWord } from "../../lib/apps";
import { addressOf, go, leaving } from "../../lib/router";
import { Words } from "./words";

/** A link to another place here. It is a real address, so it can be opened in a new tab. */
export function Go({ to, target, data, onGo, children, ...rest }: { to: string; target?: string; /** Handed over to the next screen. */ data?: unknown; /** Something to see on the way. It has to go there itself. */ onGo?: () => void; children: ReactNode } & Omit<ComponentProps<"a">, "href" | "target" | "data">) {
  return (
    <a
      {...rest}
      href={addressOf(to, target)}
      onClick={(event) => {
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button) return;
        event.preventDefault();
        if (onGo) onGo();
        else go(to, { target, data });
      }}
    >
      {children}
    </a>
  );
}

/** This address has nothing to show now. Another one does. */
export function Instead({ to }: { to: string }) {
  useLayoutEffect(() => { go(to, { replace: true, quiet: true }); }, [to]);
  return null;
}

const VARIANT = { main: "primary", plain: "secondary", quiet: "ghost" } as const;

type PressProps = Omit<ComponentProps<typeof Button>, "variant" | "size" | "shape"> & { look?: keyof typeof VARIANT; small?: boolean; big?: boolean };

/** The library's button in our three looks. */
export const Press = ({ look = "plain", small, big, className, ...rest }: PressProps) => (
  <Button {...rest} variant={VARIANT[look]} shape="square" size={small ? "md" : big ? "xl" : "lg"} className={["btn", small && "small", className].filter(Boolean).join(" ")} />
);

/** A button that changes something. Off where a person may only look, and while the plan is being made. */
export function Act({ onPress, disabled, ...rest }: PressProps & { onPress: () => void }) {
  const { mayChange, busy } = useChange();
  return <Press {...rest} disabled={disabled || !mayChange || busy} onClick={onPress} />;
}

export interface Choice {
  id: string;
  name: string;
  hint?: string;
  side?: string;
  /** It cannot be chosen now. Its hint says why. */
  off?: boolean;
  /** Where a person makes it possible. */
  way?: { href: string; elsewhere: boolean };
}

/** Arrow keys walk through the options, and stay inside. */
function walk(event: KeyboardEvent<HTMLElement>): void {
  const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[event.key];
  if (!step && event.key !== "Home" && event.key !== "End") return;
  event.preventDefault();
  const options = [...event.currentTarget.querySelectorAll<HTMLElement>("[role^=menuitem]:not(:disabled)")];
  const at = options.findIndex((option) => option === document.activeElement);
  if (step) options[(at + step + options.length) % options.length]?.focus();
  else options[event.key === "Home" ? 0 : options.length - 1]?.focus();
}

interface ChooserProps {
  question: string;
  children: ReactNode;
  className?: string;
  /** What the trigger shows. */
  label: ReactNode;
  disabled?: boolean;
}

/** A question on a card: next to what was pressed on a computer, from below on a phone. */
export function Chooser({ question, label, className = "slot", disabled, children }: ChooserProps) {
  const id = useId();
  const [open, setOpen] = useState(false);
  return (
    <Popover inline placement="bottom-start" open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button type="button" className={className} disabled={disabled} aria-haspopup="menu" aria-describedby={`${id}-q`}>{label}</button>
      </PopoverTrigger>
      <span id={`${id}-q`} hidden>{question}</span>
      {/* Choices can start a change. Dismissal removes them in the same render and
          reopening gives the current choice focus, even on a rapid second press. */}
      {open && (
        <PopoverContent className="choice" initialFocus="none" aria-label={question}>
          <ChooserBody question={question}>{children}</ChooserBody>
        </PopoverContent>
      )}
    </Popover>
  );
}

function ChooserBody({ question, children }: { question: string; children: ReactNode }) {
  const { setOpen } = usePopover();
  const id = useId();
  const menu = useRef<HTMLDivElement>(null);
  // Once, after the whole card is there: a focus that lands before that counts as leaving it.
  useEffect(() => {
    const options = [...(menu.current?.querySelectorAll<HTMLElement>("[role^=menuitem]:not(:disabled)") ?? [])];
    const first = options.find((option) => option.getAttribute("aria-checked") === "true") ?? options[0] ?? menu.current;
    first?.focus({ preventScroll: true });
    first?.scrollIntoView({ block: "nearest" });
  }, []);
  return (
    <>
      <div className="choicehead">
        <b id={id}>{question}</b>
        <button type="button" className="close" aria-label={t("act.close")} onClick={() => { setOpen(false); }}>×</button>
      </div>
      <div
        role="menu"
        tabIndex={-1}
        aria-labelledby={id}
        onKeyDown={walk}
        ref={menu}
      >
        {children}
      </div>
    </>
  );
}

/** One answer. Pressing it closes the card. */
export function Option({ chosen, onChoose, off, className = "option", children }: { chosen: boolean; onChoose: () => void; off?: boolean; className?: string; children: ReactNode }) {
  const { setOpen } = usePopover();
  return (
    <button type="button" role="menuitemradio" aria-checked={chosen} disabled={off} className={className} onClick={() => { setOpen(false); onChoose(); }}>
      {children}
    </button>
  );
}

/** A marked part of a sentence. Press it to change it. */
export function Slot({ question, value, shown, options, onChoose, row, disabled }: { question: string; value: string; /** The answer as it stands in the sentence, when that differs from its name. */ shown?: string; options: Choice[]; onChoose: (id: string) => void; row?: boolean; disabled?: boolean }) {
  const now = options.find((option) => option.id === value);
  return (
    <Chooser question={question} disabled={disabled} className={row ? "slot row-slot" : "slot"} label={<span>{shown ?? now?.name ?? value}</span>}>
      {options.map((option) => (option.way ? (
        <a key={option.id} role="menuitem" className="option" {...leaving(option.way)}><Words name={option.name} note={option.hint} /><span className="side">{t("act.open")}</span></a>
      ) : (
        <Option key={option.id} off={option.off} chosen={option.id === value} onChoose={() => { onChoose(option.id); }}>
          <Words name={option.name} note={option.hint} />
          {option.side ? <span className="side">{option.side}</span> : null}
        </Option>
      )))}
    </Chooser>
  );
}

/** The one control for how an app runs, small enough for a row. */
export function ModeSlot({ app, mode, onMode, disabled }: { app: App; mode: Mode; onMode: (mode: Mode) => void; disabled?: boolean }) {
  const { mayChange } = useChange();
  const modes = modesFor(app);
  if (modes.length === 0) return null;
  return (
    <Slot
      row
      question={t("mode.question", { name: app.name })}
      value={String(mode)}
      disabled={disabled || !mayChange}
      options={modes.map((one) => ({ id: String(one.mode), name: modeWord(one.mode), hint: t(app.eligibility && one.mode === Mode.WHEN_NEEDED ? "mode.onDemandHint" : one.hint) }))}
      onChoose={(id) => { if (id !== String(mode)) onMode(Number(id)); }}
    />
  );
}

/** One of a few, side by side. */
export function Segments<T extends string | number>({ label, value, options, onChange, disabled }: { label: string; value: T; options: { id: T; name: string }[]; onChange: (id: T) => void; disabled?: boolean }) {
  const group = useId();
  return (
    <fieldset className="segments" disabled={disabled}>
      <legend className="unseen">{label}</legend>
      {options.map((option) => (
        <label key={option.id}>
          <input type="radio" name={group} checked={option.id === value} onChange={() => { onChange(option.id); }} />
          <span>{option.name}</span>
        </label>
      ))}
    </fieldset>
  );
}

export const Chips = ({ label, children }: { label: string; children: ReactNode }) => <div className="chips" role="group" aria-label={label}>{children}</div>;

export const Chip = ({ on, onPress, children }: { on: boolean; onPress: () => void; children: ReactNode }) => (
  <button type="button" aria-pressed={on} onClick={onPress}>{children}</button>
);

export const Find = ({ label, value, onChange, testId }: { label: string; value: string; onChange: (value: string) => void; testId: string }) => (
  <SearchInput className="find" testId={testId} label={label} labelVisibility="hidden" placeholder={label} value={value} onValueChange={onChange} clearLabel={t("act.clear")} autoComplete="off" />
);
