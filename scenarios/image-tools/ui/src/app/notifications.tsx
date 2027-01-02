import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { Toast, type Notice } from "./Toast";
import type { Workspace } from "./workspace";

// A status update must not hide a still-usable Undo. Keep only the latest
// informational message and pause expiry while its action has focus.
export function useNotifications(studio = "") {
  const sequence = useRef(0);
  const [queue, setQueue] = useState<Notice[]>([]);
  // An action for the last photo is ambiguous on a different canvas.
  useLayoutEffect(() => {
    if (studio) setQueue(old => old.length ? [] : old);
  }, [studio]);
  const notify = useCallback<Workspace["notify"]>((text, undo) => {
    if (!text.trim()) return;
    const message = { text, undo, id: ++sequence.current };
    setQueue(old => undo ? [message] : [...old.filter(item => item.undo), message]);
  }, []);
  const dismiss = useCallback((item: Notice) => setQueue(old => old.filter(other => item !== other)), []);
  return {
    notify,
    notification: queue.length > 0 && (
      <div className="tz-notices">
        {queue.map(message => <Toast key={message.id} message={message} dismiss={dismiss} />)}
      </div>
    ),
  };
}
