import { Check, Clock3, LockKeyhole, RefreshCw, Unplug } from "lucide-react";
import { useId } from "react";

const icons = { ready: Check, waiting: Clock3, offline: Unplug, login: LockKeyhole };

export function DesktopScene({ state }: { state: keyof typeof icons }) {
  const id = useId();
  const Icon = icons[state];
  return (
    <svg viewBox="0 0 280 168" className="desktop-scene" aria-hidden="true" data-status={state}>
      <defs>
        <clipPath id={id}><rect x="53" y="15" width="174" height="103" rx="8" /></clipPath>
        <linearGradient id={id + "-sky"} x2="0" y2="1">
          <stop stopColor="#83cabb" /><stop offset="1" stopColor="#fff0c8" />
        </linearGradient>
      </defs>
      <ellipse cx="140" cy="149" rx="113" ry="7" fill="#648d76" opacity=".13" />
      <path d="M126 121h28l4 24h-36z" fill="#71998c" />
      <rect x="104" y="144" width="72" height="6" rx="3" fill="#38695a" />
      <rect x="46" y="8" width="188" height="117" rx="14" fill="#193936" />
      <g clipPath={`url(#${id})`}>
        <rect x="53" y="15" width="174" height="103" fill={`url(#${id}-sky)`} />
        <circle cx="162" cy="60" r="24" fill="#fff1b9" />
        <path className="desktop-cloud" d="M62 47h30a9 9 0 0 0-11-7 7 7 0 0 0-13 2 6 6 0 0 0-6 5Zm106 7h44a10 10 0 0 0-13-7 11 11 0 0 0-21 1c-5-1-9 2-10 6Z" fill="#fff" opacity=".69" />
        <path d="M45 101C97 75 106 43 137 72s63 11 96-10v63H45Z" fill="#6ab799" />
        <path d="M45 90c87 31 119-43 189-14v49H45Z" fill="#248773" />
        <path d="M45 76c68 0 86 47 193 12v37H45Z" fill="#135851" />
      </g>
      <g transform="translate(219 109)">
        <circle r="26" fill="#f7fcf7" />
        <circle r="21" fill={state === "offline" ? "#647872" : "#147456"} />
        <Icon x="-12" y="-12" size={24} color="white" strokeWidth={2.2} />
      </g>
    </svg>
  );
}

export function DesktopLogin({ onCheck }: { onCheck: () => void }) {
  return (
    <div className="desktop-login">
      <DesktopScene state="login" />
      <button type="button" className="desktop-login-check" onClick={onCheck}>
        <RefreshCw size={15} aria-hidden />
        Check now
      </button>
    </div>
  );
}
