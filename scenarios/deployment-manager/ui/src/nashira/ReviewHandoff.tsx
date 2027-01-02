import { useState } from "react";
import { Copy } from "lucide-react";
import type { ReviewResponse } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import { reviewHandoff } from "./checkResults";

export function ReviewHandoff({
  review,
  now,
}: {
  review: ReviewResponse;
  now: number;
}) {
  const text = reviewHandoff(review, now);
  const [feedback, setFeedback] = useState<{ text: string; copied: boolean }>();
  if (!text) return null;
  return (
    <div>
      <button
        type="button"
        className="b sm"
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(text);
            setFeedback({ text, copied: true });
          } catch {
            setFeedback({ text, copied: false });
          }
        }}
      >
        <Copy size={15} aria-hidden />
        Copy unresolved checks
      </button>
      {feedback?.text === text &&
        (feedback.copied ? (
          <p role="status">Copied the tasks, owners and build identifiers.</p>
        ) : (
          <label>
            Clipboard unavailable. Select the tasks to copy them.
            <textarea
              readOnly
              rows={6}
              value={text}
              onFocus={(e) => e.target.select()}
            />
          </label>
        ))}
    </div>
  );
}
