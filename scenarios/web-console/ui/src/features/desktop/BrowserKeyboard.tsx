import { useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { Keyboard } from "lucide-react";
import { InputGroup } from "@vrooli/react-component-library/InputGroup/1";
import { ToolbarComposerGroup } from "../../components/toolbar/ToolbarComposerGroup";
import ToolbarSurface from "../../components/toolbar/ToolbarSurface";
import { ARROW_DOWN, ARROW_LEFT, ARROW_RIGHT, ARROW_UP, ENTER_KEY, ESC_KEY, TAB_KEY } from "../../consts/toolbar-keys";
import { useElementWidth } from "../../hooks/useElementWidth";
import { layoutToolbar, type ToolbarControlSpec, type ToolbarPrefs } from "../../lib/toolbarLayout";
import { BrowserKeyRows } from "./BrowserKeyRows";
import { REMOTE_SURFACE_TEXT_INPUT_LIMIT } from "./remoteSurface";
import { syncRemoteTyping } from "./remoteTyping";

const modifierNames = { ctrl: "Control", alt: "Alt", shift: "Shift" } as const;
const editingKeys = [
  { input: "Backspace", label: "Backspace" },
  { input: "Delete", label: "Delete" },
];
const browserKeys: Record<string, string> = {
  [ESC_KEY.input]: "Escape", [TAB_KEY.input]: "Tab", [ENTER_KEY.input]: "Enter",
  [ARROW_LEFT.input]: "ArrowLeft", [ARROW_DOWN.input]: "ArrowDown",
  [ARROW_UP.input]: "ArrowUp", [ARROW_RIGHT.input]: "ArrowRight",
  Backspace: "Backspace", Delete: "Delete",
};
const controls: readonly ToolbarControlSpec[] = [
  { id: "special", kind: "keys", keys: ["Esc", "Tab", "Enter"], pinned: true },
  { id: "arrows", kind: "arrows" },
  { id: "modifiers", kind: "keys", keys: ["Ctrl", "Alt", "Shift"] },
  { id: "navigation", kind: "keys", keys: editingKeys.map(({ label }) => label) },
];
const toolbarPrefs: ToolbarPrefs = { preset: "custom", density: "standard", arrows: "inline", maxRows: 1, overflow: "strip", enabled: {} };

export function BrowserKeyboard({ onSend, onKey, onInvalidShortcut, directKeys }: {
  onSend: (text: string, modifiers: string[]) => Promise<boolean> | undefined;
  onKey: (key: string, modifiers: string[], repeating?: boolean) => void;
  onInvalidShortcut: () => void;
  directKeys: boolean;
}) {
  const [full, setFull] = useState(false);
  const showFull = full && directKeys;
  const [draft, setDraft] = useState("");
  const [sending, setSending] = useState(false);
  const [modifiers, setModifiers] = useState<string[]>([]);
  const [toolbarRef, width] = useElementWidth();
  const draftRef = useRef<HTMLTextAreaElement>(null);
  const syncedRef = useRef("");
  const composition = useRef(false);
  const activeModifiers = directKeys ? modifiers : [];
  const toggle = (key: string) => { setModifiers((current) =>
    current.includes(key) ? current.filter((item) => item !== key) : [...current, key]); };
  const fitted = layoutToolbar(toolbarPrefs, width ?? 320, { controls, compactSpacing: true });
  // Unlike the terminal this toolbar has no More menu. Reserve a swipe strip
  // when fitting another group would hide the remaining keys.
  const layout = fitted.overflow.length && !fitted.strip
    ? layoutToolbar(toolbarPrefs, width ?? 320, {
        controls: controls.map((control) => ({ ...control, inStrip: !control.pinned })),
        compactSpacing: true,
      })
    : fitted;

  // The workspace header commits the open state inside the tap on iOS.
  useLayoutEffect(() => { draftRef.current?.focus({ preventScroll: true }); }, [showFull]);

  const syncTyping = (next: string) => {
    const previous = syncedRef.current;
    if (next === previous) return;
    syncedRef.current = next;
    syncRemoteTyping(previous, next, {
      text: (value) => { void onSend(value, []); },
      backspace: () => { onKey("Backspace", [], false); },
      enter: () => { onKey("Enter", [], false); },
    });
  };

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (composition.current) return;
    if (activeModifiers.length) {
      if (!draft || sending) return;
      if (Array.from(draft).length !== 1) {
        onInvalidShortcut();
        return;
      }
      const pending = onSend(draft, activeModifiers);
      if (!pending) return;
      setSending(true);
      try {
        if (await pending) {
          setDraft("");
          syncedRef.current = "";
          setModifiers([]);
        }
      } finally { setSending(false); }
      return;
    }
    const next = `${draft}\n`;
    syncTyping(next);
    setDraft(next);
  };

  return <div className="wc-chrome-surface-raised min-w-0 shrink-0 border-t border-wc-default px-1 py-1">
    {!showFull && <div className="flex items-center gap-2 px-1">
    {directKeys && <button type="button" title="Full keyboard" aria-label="Full"
      className="flex min-h-9 items-center gap-1 rounded-md bg-wc-surface-input px-2 text-xs font-medium text-wc-text-primary"
      onClick={() => { setFull(true); }}>
      <Keyboard size={16} aria-hidden="true" /> Full
    </button>}
    <form className="min-w-0 flex-1" onSubmit={(event) => { void submit(event); }}>
      <ToolbarComposerGroup>
        <InputGroup.Field>
          <textarea ref={draftRef} aria-label="Text to enter in browser" rows={1} enterKeyHint="go" data-private
            placeholder={activeModifiers.length ? "Type a shortcut key" : "Type or paste into browser"}
            autoCapitalize="none" autoCorrect="off" spellCheck={false} maxLength={REMOTE_SURFACE_TEXT_INPUT_LIMIT}
            className="min-h-9 w-full min-w-0 resize-none bg-transparent py-2 text-base leading-5 text-wc-text-primary outline-none placeholder:text-wc-text-secondary"
            value={draft}
            onChange={(event) => {
              const next = event.currentTarget.value;
              setDraft(next);
              if (activeModifiers.length || composition.current || ("isComposing" in event.nativeEvent && event.nativeEvent.isComposing)) return;
              syncTyping(next);
            }}
            onCompositionStart={() => { composition.current = true; }}
            onCompositionEnd={(event) => {
              composition.current = false;
              if (!activeModifiers.length) syncTyping(event.currentTarget.value);
            }}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing && !composition.current) {
                event.preventDefault();
                event.currentTarget.form?.requestSubmit();
              }
            }} />
        </InputGroup.Field>
      </ToolbarComposerGroup>
    </form>
    </div>}
    {directKeys && <div ref={toolbarRef} role="group" aria-label="Browser keyboard controls">
      {showFull ? <BrowserKeyRows onToolbar={() => { setFull(false); }} compact={(width ?? 320) < 640} modifiers={activeModifiers} toggle={toggle}
        press={(key, repeating) => {
          if (key.length === 1) void onSend(key, activeModifiers);
          else if (repeating) onKey(key, activeModifiers, true);
          else onKey(key, activeModifiers);
          setModifiers([]);
        }} /> : <ToolbarSurface testId="browser-keyboard-toolbar" layout={layout} className="[&_.toolbar-overflow-strip]:overscroll-x-contain [&_.toolbar-overflow-strip]:[scrollbar-width:thin]" onMouseDown={(event) => { event.preventDefault(); }}
        ctx={{
          labels: {}, focusable: true, testIdPrefix: "browser-", navigationKeys: editingKeys,
          modifiers: { ctrl: modifiers.includes("Control"), alt: modifiers.includes("Alt"), shift: modifiers.includes("Shift") },
          toggleModifier: (modifier) => { toggle(modifierNames[modifier]); },
          onKey: (key, repeating) => {
            const nativeKey = browserKeys[key.input];
            if (nativeKey) onKey(nativeKey, activeModifiers, repeating);
            setModifiers([]);
          },
        }} />}
    </div>}
  </div>;
}
