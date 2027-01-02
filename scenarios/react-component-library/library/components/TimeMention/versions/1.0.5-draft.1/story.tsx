import { useState } from "react";
import {
  TimeMention,
  TimeMentionProvider,
  detectTimeMentions,
  type TimeAnchorInput,
  type TimeMentionDisplay,
  type TimeMentionRole,
} from "./TimeMention";

interface MentionArgs {
  /** The time expression exactly as written; its grammar data is detected from it. */
  text: string;
  /** Words that precede the mention in its sentence. They steer detection (a bare 9:30 needs "at") and are never rendered. */
  before?: string;
  role?: TimeMentionRole | null;
  anchor?: TimeAnchorInput;
  display?: TimeMentionDisplay;
}

// A fixed scene so every capture is identical: the reader is in New York and
// reads at 9:31 PM on Oct 28, 2026.
const NOW = Date.UTC(2026, 9, 29, 1, 31);

/**
 * Mounts one mention inside the provider that supplies its time frame, with the reader's display
 * preference held locally. The mention is inline text, so it sits in the one inline element a host
 * sentence would give it; text that holds no mention stays plain text in that element.
 */
export function Mention({ args }: { args: MentionArgs }) {
  const [display, setDisplay] = useState<TimeMentionDisplay>(args.display ?? "annotate");
  const lead = args.before ?? "";
  const match = detectTimeMentions(lead + args.text).find(
    (mention) => mention.start === lead.length,
  );
  return (
    <TimeMentionProvider
      now={NOW}
      timeZone="America/New_York"
      locale="en-US"
      display={display}
      onDisplayChange={setDisplay}
    >
      <span data-testid="time-mention-sentence">
        {match ? (
          <TimeMention
            text={args.text}
            data={match.data}
            role={args.role ?? match.role}
            anchor={args.anchor}
          />
        ) : (
          // Empty text still occupies one blank line of the host sentence.
          args.text || "\u00a0"
        )}
      </span>
    </TimeMentionProvider>
  );
}
