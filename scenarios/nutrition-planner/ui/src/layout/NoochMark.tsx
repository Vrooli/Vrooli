/**
 * The Nooch mark — a sprout rising from a serving bowl on a forest tile. This is
 * the approved redesign mark, replacing the line-art template placeholder.
 */
/** The decorative botanical sprig that sits in the window light (aria-hidden). */
export function NoochLeaf() {
  return (
    <svg viewBox="0 0 100 100" aria-hidden="true">
      <path
        fill="currentColor"
        d="M78 4C60 20 52 34 50 52c-9-8-20-10-32-8 6 12 16 18 30 18-2 10-8 20-18 30 16-6 26-16 30-30 10 6 22 6 34 0-8-10-18-14-32-12 6-14 12-28 16-46Z"
      />
    </svg>
  );
}

export function NoochMark({ className = "mark" }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 64 64" aria-hidden="true">
      <rect width="64" height="64" rx="16" fill="#19372A" />
      <path d="M13 31h38c0 11-8 19-19 19S13 42 13 31Z" fill="#F6F2E9" />
      <path d="M13 31h38" stroke="#19372A" strokeWidth="1.5" />
      <path d="M32 30c0-8-5-13-13-14 0 8 5 13 13 14Z" fill="#E9B564" />
      <path d="M33 30c0-9 5-15 14-16 0 9-5 15-14 16Z" fill="#9CC27A" />
      <path d="M22 41c3 3 7 4.5 11 4.2" stroke="#D9CDB4" strokeWidth="2.2" strokeLinecap="round" fill="none" />
    </svg>
  );
}
