import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode, type RefObject } from "react";
import { flushSync } from "react-dom";
import { ClipboardPaste, Eye, EyeOff, Keyboard, Loader2, Search, SendHorizontal } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { InputGroup } from "@vrooli/react-component-library/InputGroup/1";
import { ARROW_DOWN, ARROW_LEFT, ARROW_RIGHT, ARROW_UP, ENTER_KEY, ESC_KEY, TAB_KEY } from "../../consts/toolbar-keys";
import ToolbarSurface from "../../components/toolbar/ToolbarSurface";
import { ToolbarComposerGroup } from "../../components/toolbar/ToolbarComposerGroup";
import { useElementWidth } from "../../hooks/useElementWidth";
import { layoutToolbar, toolbarControlSpec, type ToolbarControlSpec, type ToolbarPrefs } from "../../lib/toolbarLayout";
import type { DesktopInputMode } from "./RemoteSurfaceViewport";

export type DesktopModifier = "Control" | "Alt" | "Shift" | "Meta";
export type DesktopKeyKind = "down" | "up" | "press" | "character";

const modes: { value: DesktopInputMode; label: string }[] = [
  { value: "direct", label: "Direct" },
  { value: "trackpad", label: "Trackpad" },
  { value: "scroll", label: "Scroll" },
];
const desktopModifiers = { ctrl: "Control", alt: "Alt", shift: "Shift" } as const;
const editingKeys = [
  { input: "Backspace", label: "Backspace" },
  { input: "Delete", label: "Delete" },
];
const desktopKeys: Record<string, string> = {
  [ESC_KEY.input]: "Escape", [TAB_KEY.input]: "Tab", [ENTER_KEY.input]: "Enter",
  [ARROW_LEFT.input]: "ArrowLeft", [ARROW_DOWN.input]: "ArrowDown",
  [ARROW_UP.input]: "ArrowUp", [ARROW_RIGHT.input]: "ArrowRight",
  Backspace: "Backspace", Delete: "Delete",
};
const controls: readonly ToolbarControlSpec[] = [
  { id: "keyboard", kind: "icon" },
  { id: "paste", kind: "icon" },
  { id: "loupe", kind: "icon" },
  { id: "modifiers", kind: "keys", keys: ["Ctrl", "Alt", "Shift", "Win"], inStrip: true },
  { ...toolbarControlSpec("special"), id: "special", kind: "keys", inStrip: true },
  { ...toolbarControlSpec("arrows"), id: "arrows", kind: "arrows", inStrip: true },
  { id: "navigation", kind: "keys", keys: editingKeys.map(({ label }) => label), inStrip: true },
];
const toolbarPrefs: ToolbarPrefs = { preset: "custom", density: "standard", arrows: "inline", maxRows: 1, overflow: "strip", enabled: {} };

export function DesktopControlDeck({
  fullscreen, mode, setMode, trackpad, loupe, setLoupe, modifiers, onToggleModifier, onKey, onSendText, unicodeText, privateTypingAllowed, canPausePreview, onStartPrivateEntry,
}: {
  fullscreen: boolean;
  mode: DesktopInputMode;
  setMode: (mode: DesktopInputMode) => void;
  trackpad: ReactNode;
  loupe: boolean;
  setLoupe: (enabled: boolean) => void;
  modifiers: DesktopModifier[];
  onToggleModifier: (modifier: DesktopModifier) => void;
  onKey: (key: string) => void;
  onSendText?: (text: string, useClipboard: boolean, privateEntry: boolean) => Promise<boolean>;
  unicodeText: boolean;
  privateTypingAllowed: boolean;
  canPausePreview: boolean;
  onStartPrivateEntry: () => void;
}) {
  const [showKeyboard, setShowKeyboard] = useState(false);
  const [pasteRequest, setPasteRequest] = useState<Promise<string | undefined>>();
  const [privateEntry, setPrivateEntry] = useState(false);
  const [conceal, setConceal] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const [toolbarRef, width] = useElementWidth();
  const keyboardId = useId();
  const privateEntryBlocked = privateEntry && !privateTypingAllowed;
  const layout = layoutToolbar(toolbarPrefs, width ?? 390, {
    controls,
    compactSpacing: true,
    unavailable: onSendText ? [] : ["keyboard", "paste"],
  });

  const openKeyboard = () => {
    // iOS opens the software keyboard only if focus lands during the tap.
    if (!showKeyboard) flushSync(() => setShowKeyboard(true));
    inputRef.current?.focus({ preventScroll: true });
  };

  const toggleConceal = () => {
    if (conceal) {
      if (privateEntryBlocked) setPrivateEntry(false);
    } else {
      setPrivateEntry(true);
      if (!privateTypingAllowed) onStartPrivateEntry();
    }
    setConceal(!conceal);
  };
  const paste = () => {
    if (privateEntryBlocked) return;
    openKeyboard();
    try { setPasteRequest(navigator.clipboard?.readText?.().catch(() => undefined) ?? Promise.resolve(undefined)); }
    catch { setPasteRequest(Promise.resolve(undefined)); }
  };

  return <div className="desktop-control-deck">
    <div role="group" aria-label="Desktop input mode" className="desktop-control-modes">
      {modes.map(({ value, label }) => <Button key={value} type="button" size="sm" shape="square" variant={mode === value ? "secondary" : "ghost"} aria-label={value === "direct" ? "Direct touch" : label} aria-pressed={mode === value} onClick={() => setMode(value)}>{label}</Button>)}
    </div>
    {!fullscreen && mode === "trackpad" && <div className="desktop-control-trackpad">{trackpad}</div>}
    {onSendText && showKeyboard && <DesktopTextBridge id={keyboardId} inputRef={inputRef} sendText={onSendText} onKey={onKey}
      modifierActive={modifiers.length > 0} unicodeText={unicodeText} pasteRequest={pasteRequest} onPasteHandled={setPasteRequest}
      privateEntry={privateEntry} privateEntryBlocked={privateEntryBlocked} canPausePreview={canPausePreview}
      conceal={conceal} onToggleConceal={toggleConceal} />}
    <div ref={toolbarRef} role="group" aria-label="Desktop keyboard controls" className="desktop-keyboard-toolbar">
      <ToolbarSurface
        testId="desktop-keyboard-toolbar"
        layout={layout}
        onMouseDown={(event) => event.preventDefault()}
        ctx={{
          labels: { keyboard: "Keyboard", paste: "Paste", loupe: "Loupe" },
          focusable: true,
          testIdPrefix: "desktop-",
          modifiers: { ctrl: modifiers.includes("Control"), alt: modifiers.includes("Alt"), shift: modifiers.includes("Shift") },
          toggleModifier: (modifier) => onToggleModifier(desktopModifiers[modifier]),
          metaModifier: { active: modifiers.includes("Meta"), toggle: () => onToggleModifier("Meta") },
          navigationKeys: editingKeys,
          onKey: (key) => {
            const nativeKey = desktopKeys[key.input];
            if (nativeKey) onKey(nativeKey);
          },
          actions: {
            keyboard: { icon: Keyboard, active: showKeyboard, expanded: showKeyboard, controls: showKeyboard ? keyboardId : undefined,
              onClick: () => {
                if (showKeyboard) {
                  setPasteRequest(undefined);
                  setShowKeyboard(false);
                } else openKeyboard();
              } },
            paste: { icon: ClipboardPaste, onClick: paste, disabled: privateEntryBlocked },
            loupe: { icon: Search, active: loupe, onClick: () => setLoupe(!loupe) },
          },
        }}
      />
    </div>
  </div>;
}

function DesktopTextBridge({ id, inputRef, sendText, onKey, modifierActive, unicodeText, pasteRequest, onPasteHandled, privateEntry, privateEntryBlocked, canPausePreview, conceal, onToggleConceal }: {
  id: string;
  inputRef: RefObject<HTMLInputElement>;
  sendText: (text: string, useClipboard: boolean, privateEntry: boolean) => Promise<boolean>;
  onKey: (key: string) => void;
  modifierActive: boolean;
  unicodeText: boolean;
  pasteRequest?: Promise<string | undefined>;
  onPasteHandled: (request: undefined) => void;
  privateEntry: boolean;
  privateEntryBlocked: boolean;
  canPausePreview: boolean;
  conceal: boolean;
  onToggleConceal: () => void;
}) {
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  const [sent, setSent] = useState(false);
  const [clipboardConfirmation, setClipboardConfirmation] = useState(false);
  const editing = useRef(false);

  useEffect(() => {
    if (privateEntryBlocked && inputRef.current) {
      inputRef.current.value = "";
      editing.current = false;
      setClipboardConfirmation(false);
    }
  }, [inputRef, privateEntryBlocked]);

  useEffect(() => {
    if (!pasteRequest) return;
    let active = true;
    void pasteRequest.then((text) => {
      if (!active || !inputRef.current) return;
      onPasteHandled(undefined);
      if (privateEntryBlocked) return;
      setClipboardConfirmation(false);
      if (text === undefined) {
        setMessage("Clipboard access is unavailable. Paste into the field to continue.");
      } else if (text.length > (unicodeText ? 4096 : 128)) {
        setMessage("Clipboard text exceeds this field’s limit. Paste a shorter selection.");
      } else {
        inputRef.current.value = text;
        setMessage("");
      }
    });
    return () => { active = false; };
  }, [pasteRequest, onPasteHandled, inputRef, privateEntryBlocked, unicodeText]);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    const input = inputRef.current;
    if (!input || pending || privateEntryBlocked || editing.current) return;
    setSent(false);
    if (!input.value) {
      onKey("Enter");
      setMessage("");
      return;
    }
    if (modifierActive && !privateEntry) {
      if (!/^[a-z0-9 ]$/i.test(input.value)) {
        setMessage("Enter one letter, number, or space for a shortcut, or clear the modifiers to send text.");
        return;
      }
      onKey(input.value === " " ? "Space" : input.value.toLowerCase());
      input.value = "";
      setClipboardConfirmation(false);
      setMessage("");
      return;
    }
    const direct = /^[ -~]{1,128}$/.test(input.value);
    if (!direct) {
      if (!unicodeText) {
        setMessage("This desktop accepts up to 128 printable ASCII characters.");
        return;
      }
      if (!clipboardConfirmation) {
        setClipboardConfirmation(true);
        setMessage("Send this text through the remote clipboard? It may stay on the desktop clipboard until replaced or control is released.");
        return;
      }
    }
    const text = input.value;
    setMessage("");
    setClipboardConfirmation(false);
    setPending(true);
    void sendText(text, !direct, privateEntry).then((success) => {
      if (success && inputRef.current === input) {
        input.value = "";
        setSent(true);
      }
    }).finally(() => setPending(false));
  };
  const actionLabel = clipboardConfirmation ? "Send via desktop clipboard" : "Type on desktop";
  return <form id={id} aria-label="Send text to the focused desktop field" className="desktop-text-bridge" onSubmit={submit}>
    <ToolbarComposerGroup>
      <InputGroup.Field>
        <input ref={inputRef} className="desktop-text-input" aria-label="Type into the focused desktop field" type={conceal ? "password" : "text"} autoComplete="off" autoCapitalize="none" autoCorrect="off" spellCheck={false} maxLength={unicodeText ? 4096 : 128}
          data-private placeholder={modifierActive && !privateEntry ? "Type a shortcut key" : "Type or paste text to send"} disabled={privateEntryBlocked} readOnly={pending}
          onChange={() => { setClipboardConfirmation(false); setMessage(""); setSent(false); }}
          onCompositionStart={() => { editing.current = true; }} onCompositionEnd={() => { editing.current = false; }} />
      </InputGroup.Field>
      <InputGroup.Action>
        <IconButton type="button" shape="circle" surface="ghost" size="sm" aria-label={conceal ? "Reveal text" : "Hide text"} title={conceal ? "Reveal text" : "Hide text"} onClick={onToggleConceal}>{conceal ? <Eye aria-hidden="true" /> : <EyeOff aria-hidden="true" />}</IconButton>
      </InputGroup.Action>
      <InputGroup.Action>
        <IconButton type="submit" shape="circle" surface="solid" size="sm" aria-label={actionLabel} title={actionLabel} disabled={pending || privateEntryBlocked} onPointerDown={(event) => { event.preventDefault(); }}>
          {pending ? <Loader2 aria-hidden="true" className="animate-spin" /> : <SendHorizontal aria-hidden="true" />}
        </IconButton>
      </InputGroup.Action>
    </ToolbarComposerGroup>
    {privateEntryBlocked ? <p className="desktop-text-message">{canPausePreview
      ? "Private text can be sent after the desktop confirms capture is paused."
      : "This desktop cannot confirm capture privacy. Private entry is unavailable."}</p>
      : message && <p role="status" className="desktop-text-message">{message}</p>}
    <p role="status" className="sr-only">{sent ? "Input sent. Check the focused desktop field." : ""}</p>
  </form>;
}
