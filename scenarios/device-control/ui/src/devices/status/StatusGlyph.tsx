import type { Tone } from "./situation";

// The custom status mark: a compact "wireless device" chip whose accent and
// corner lamp carry the tone. It reads as one thing at a glance — ready, needs
// attention, or blocked — without a wall of text.
export function StatusGlyph({ tone }: { tone: Tone }) {
  return (
    <span className="status-glyph" data-tone={tone} aria-hidden="true">
      <svg viewBox="0 0 26 26" fill="none">
        <rect className="sg-frame" x="1.5" y="1.5" width="23" height="23" rx="7" />
        <rect className="sg-phone" x="9" y="6" width="8" height="14" rx="2.6" />
        <path className="sg-wave sg-wave-1" d="M6.6 10.2a8 8 0 0 1 12.8 0" />
        <path className="sg-wave sg-wave-2" d="M9.2 13.4a4.6 4.6 0 0 1 7.6 0" />
        <circle className="sg-lamp-halo" cx="19.6" cy="19.6" r="5" />
        <circle className="sg-lamp" cx="19.6" cy="19.6" r="3.1" />
      </svg>
    </span>
  );
}
