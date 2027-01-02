import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { RefreshCw, X } from "lucide-react";
import type { PopupCommand, PopupSession } from "./availability";

type Frame = { src: string; width: number; height: number };
type Props = {
  name: string;
  session: PopupSession;
  failed: string;
  closeLabel: string;
  refreshLabel: string;
  close: () => void;
};

// Keep the popup in the extension's origin. Both hosts display only pixels
// and send input over the same human control grant that opened the popup.
export function ExtensionPopup({ name, session, failed, closeLabel, refreshLabel, close }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLTextAreaElement>(null);
  const [frame, setFrame] = useState<Frame>();
  const [error, setError] = useState(false);
  const queue = useRef(Promise.resolve());
  const active = useRef(false);

  function send(command: PopupCommand) {
    queue.current = queue.current.then(async () => {
      if (!active.current) return;
      const { image_base64, width, height } = await session(command);
      if (!image_base64 || !width || !height) throw new Error("Missing popup frame");
      if (!active.current) return;
      setFrame({ src: "data:image/png;base64," + image_base64, width, height });
      setError(false);
    }).catch(() => {
      if (active.current) setError(true);
    });
  }

  useLayoutEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);

  useEffect(() => {
    active.current = true;
    send({ action: "popup_frame" });
    return () => {
      active.current = false;
      void queue.current.then(() => {
        if (!active.current) return session({ action: "popup_close" });
      }).catch(() => undefined);
    };
  }, [session]);

  return <dialog ref={ref} aria-label={name} onCancel={event => { event.preventDefault(); close(); }}
    style={{ margin: "auto", padding: 0, maxWidth: "96vw", maxHeight: "94dvh", border: 0, borderRadius: 12 }}
    onKeyDown={event => event.stopPropagation()}>
    <div style={{ display: "flex", alignItems: "center", gap: 12, padding: 10 }}>
      <strong style={{ flex: 1 }}>{name}</strong>
      <button type="button" aria-label={refreshLabel} onClick={() => send({ action: "popup_frame" })}><RefreshCw size={18} /></button>
      <button type="button" aria-label={closeLabel} onClick={close}><X size={18} /></button>
    </div>
    {error && <p role="alert" style={{ padding: 10 }}>{failed}</p>}
    {!frame && !error && <progress aria-label={name} />}
    {frame && <img alt={name} src={frame.src} width={frame.width} height={frame.height}
      draggable={false} style={{ display: "block", maxWidth: "100%", height: "auto", cursor: "pointer" }}
      onClick={event => {
        const rect = event.currentTarget.getBoundingClientRect();
        if (!rect.width || !rect.height) return;
        send({ action: "popup_click", args: {
          x: Math.floor((event.clientX - rect.left) * frame.width / rect.width),
          y: Math.floor((event.clientY - rect.top) * frame.height / rect.height),
        } });
        input.current?.focus({ preventScroll: true });
      }} />}
    <textarea ref={input} aria-label={name} autoComplete="off" autoCapitalize="none" spellCheck={false}
      style={{ position: "absolute", width: 1, height: 1, opacity: 0, bottom: 0 }}
      onInput={event => {
        const text = event.currentTarget.value;
        event.currentTarget.value = "";
        if (text) send({ action: "popup_text", args: { text } });
      }}
      onKeyDown={event => {
        if (!["Tab", "Enter", "Backspace", "Delete", "Home", "End", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key) || event.shiftKey) return;
        event.preventDefault();
        send({ action: "popup_key", args: { key: event.key } });
      }} />
  </dialog>;
}
