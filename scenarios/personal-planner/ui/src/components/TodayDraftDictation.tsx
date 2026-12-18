import { useEffect, useRef, useState } from "react";

const requestPath = "/.well-known/vrooli-portal/dictate-draft";
const newRequestId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)),
  (byte) => byte.toString(16).padStart(2, "0")).join("");
const unavailable = "Dictation is unavailable. You can type the title with the on-screen keyboard.";

export function TodayDraftDictation({ title, locked, onTitleChange, onReview }: {
  title: string;
  locked: boolean;
  onTitleChange: (title: string) => void;
  onReview: () => void;
}) {
  const [request, setRequest] = useState(newRequestId);
  const [pending, setPending] = useState(false);
  const [feedback, setFeedback] = useState("");
  const draft = useRef(title);
  const current = useRef({ title, locked, onTitleChange, onReview });
  current.current = { title, locked, onTitleChange, onReview };

  useEffect(() => {
    if (!pending) return;
    function finish(message: string) {
      setPending(false);
      setFeedback(message);
      // Never accept a late reply from an earlier recording.
      setRequest(newRequestId());
    }
    const timeout = window.setTimeout(() => finish(unavailable), 45000);
    function receive(event: MessageEvent) {
      if (event.source !== null || typeof event.data !== "string" || event.data.length > 2048) return;
      try {
        const response = JSON.parse(event.data);
        if (response?.kind !== "vrooli-planner-dictation" || response.request !== request) return;
        const text = typeof response.text === "string" ? response.text.trim() : "";
        const revised = [draft.current.trim(), text].filter(Boolean).join(" ");
        if (response.status === "ready" && text && revised.length <= 240 &&
            current.current.title === draft.current && !current.current.locked) {
          current.current.onTitleChange(revised);
          current.current.onReview();
          finish("Review the dictated title before saving.");
        } else {
          finish(response.status === "canceled" ? "" : unavailable);
        }
      } catch {
        // Other messages do not belong to this draft.
      }
    }
    window.addEventListener("message", receive);
    return () => {
      window.clearTimeout(timeout);
      window.removeEventListener("message", receive);
    };
  }, [pending, request]);

  return <div className="today-draft-dictation">
    <a href={`${requestPath}?request=${request}`} aria-disabled={pending || locked} onClick={(event) => {
      if (pending || locked) { event.preventDefault(); return; }
      draft.current = title;
      setFeedback("");
      setPending(true);
    }}>Dictate title</a>
    {feedback && <p role="status">{feedback}</p>}
  </div>;
}
