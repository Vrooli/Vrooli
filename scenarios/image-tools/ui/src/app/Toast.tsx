import { useEffect, useState } from "react";
import { Undo2, X } from "lucide-react";
import { IconButton } from "./controls";
import { useWords } from "./words";
import { explainError } from "./problems";

export type Notice = { id: number; text: string; undo?: () => unknown };

export function Toast({ message, dismiss }: { message: Notice; dismiss: (message: Notice) => void }) {
  const w = useWords();
  const [hover, setHover] = useState(false);
  const [focused, setFocused] = useState(false);
  const [visible, setVisible] = useState(!document.hidden);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<unknown>();
  useEffect(() => {
    const reflect = () => setVisible(!document.hidden);
    document.addEventListener("visibilitychange", reflect);
    return () => document.removeEventListener("visibilitychange", reflect);
  }, []);
  useEffect(() => {
    if (hover || focused || !visible || busy || failure) return;
    const timer = setTimeout(() => dismiss(message), message.undo ? 10000 : 5500);
    return () => clearTimeout(timer);
  }, [message, dismiss, hover, focused, visible, busy, failure]);

  async function undo() {
    setBusy(true);
    try {
      await message.undo?.();
      dismiss(message);
    } catch (error) {
      setFailure(error);
    } finally {
      setBusy(false);
    }
  }

  const focus = { onFocus: () => setFocused(true), onBlur: () => setFocused(false) };
  return (
    <div className="tz-toast" role="group" aria-label={message.text}
      onPointerEnter={() => setHover(true)} onPointerLeave={() => setHover(false)}
      >
      <span role={failure ? "alert" : "status"}>
        {failure ? w(explainError(failure).message) : busy ? w("Undoing…") : message.text}
      </span>
      {message.undo && !failure && (
        <button type="button" className="plain" {...focus} disabled={busy} onClick={() => void undo()}>
          <Undo2 size={16} /> {w("Undo")}
        </button>
      )}
      <IconButton {...focus} label={w("Dismiss")} onClick={() => dismiss(message)} disabled={busy}><X size={18} /></IconButton>
    </div>
  );
}
