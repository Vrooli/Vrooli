import { useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp } from "lucide-react";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { syncRemoteTyping } from "./remoteTyping";

interface DeviceKeyboardProps {
  onSend: (text: string) => Promise<boolean> | undefined;
  onKey: (key: string) => void;
}

const specialKeys = [
  { key: "Escape", label: "Esc", title: "Escape" },
  { key: "Tab", label: "Tab", title: "Tab" },
  { key: "Enter", label: "Enter", title: "Enter" },
  { key: "Backspace", label: "⌫", title: "Backspace" },
  { key: "Delete", label: "Del", title: "Delete" },
  { key: " ", label: "Space", title: "Space" },
] as const;

const arrowKeys = [
  { key: "ArrowLeft", title: "Left", Icon: ArrowLeft },
  { key: "ArrowUp", title: "Up", Icon: ArrowUp },
  { key: "ArrowDown", title: "Down", Icon: ArrowDown },
  { key: "ArrowRight", title: "Right", Icon: ArrowRight },
] as const;

export function DeviceKeyboard({ onSend, onKey }: DeviceKeyboardProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const [draft, setDraft] = useState("");
  const draftRef = useRef<HTMLTextAreaElement>(null);
  const syncedRef = useRef("");
  const composition = useRef(false);

  useLayoutEffect(() => {
    draftRef.current?.focus({ preventScroll: true });
  }, []);

  const syncTyping = (next: string) => {
    const previous = syncedRef.current;
    if (next === previous) return;
    syncedRef.current = next;
    syncRemoteTyping(previous, next, {
      text: (value) => { void onSend(value); },
      backspace: () => { onKey("Backspace"); },
      enter: () => { onKey("Enter"); },
    });
  };

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (composition.current) return;
    const next = `${draft}\n`;
    syncTyping(next);
    setDraft(next);
  };

  const sendSpecialKey = (key: string) => {
    if (key === "Backspace") {
      const chars = Array.from(draft);
      if (chars.length) {
        const next = chars.slice(0, -1).join("");
        setDraft(next);
        syncedRef.current = next;
      }
    } else if (key === " " || key === "Enter") {
      const next = `${draft}${key === "Enter" ? "\n" : " "}`;
      setDraft(next);
      syncedRef.current = next;
    }
    onKey(key);
  };

  return (
    <div className="wc-chrome-surface-raised min-w-0 shrink-0 border-t border-wc-default px-2 py-2">
      <form onSubmit={submit}>
        <textarea
          ref={draftRef}
          aria-label={t(strings.nativeDeviceWorkspace.keyboardText)}
          rows={1}
          enterKeyHint="send"
          data-private
          placeholder={t(strings.nativeDeviceWorkspace.keyboardPlaceholder)}
          className="min-h-9 w-full min-w-0 resize-none rounded-lg border border-wc-default bg-wc-surface-input px-3 py-2 text-base leading-5 text-wc-text-primary outline-none placeholder:text-wc-text-secondary focus-visible:outline focus-visible:outline-2 focus-visible:outline-wc-accent"
          value={draft}
          onChange={(event) => {
            const next = event.currentTarget.value;
            setDraft(next);
            if (composition.current || ("isComposing" in event.nativeEvent && event.nativeEvent.isComposing)) return;
            syncTyping(next);
          }}
          onCompositionStart={() => { composition.current = true; }}
          onCompositionEnd={(event) => {
            composition.current = false;
            syncTyping(event.currentTarget.value);
          }}
          onKeyDown={(event) => {
            if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing && !composition.current) {
              event.preventDefault();
              event.currentTarget.form?.requestSubmit();
            }
          }}
        />
      </form>
      <div role="group" aria-label={t(strings.nativeDeviceWorkspace.specialKeys)} className="mt-1.5 flex flex-wrap gap-1">
        {specialKeys.map((item) => (
          <button
            key={item.key}
            type="button"
            aria-label={item.title}
            title={item.title}
            className="min-h-8 rounded-md border border-wc-default bg-wc-surface-input px-2.5 text-xs font-medium text-wc-text-primary transition-colors hover:bg-wc-accent/10 focus-visible:outline focus-visible:outline-2 focus-visible:outline-wc-accent"
            onPointerDown={(event) => { event.preventDefault(); }}
            onClick={() => { sendSpecialKey(item.key); }}
          >
            {item.label}
          </button>
        ))}
        {arrowKeys.map(({ key, title, Icon }) => (
          <button
            key={key}
            type="button"
            aria-label={title}
            title={title}
            className="grid size-8 place-items-center rounded-md border border-wc-default bg-wc-surface-input text-wc-text-primary transition-colors hover:bg-wc-accent/10 focus-visible:outline focus-visible:outline-2 focus-visible:outline-wc-accent"
            onPointerDown={(event) => { event.preventDefault(); }}
            onClick={() => { sendSpecialKey(key); }}
          >
            <Icon className="size-3.5" aria-hidden="true" />
          </button>
        ))}
      </div>
    </div>
  );
}
