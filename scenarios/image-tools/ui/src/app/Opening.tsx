import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { useTheme } from "../theme/themeContext";
import { brand, useWords } from "./words";
import { explainError } from "./problems";
import "./opening.css";

function PhotoStack() {
  return (
    <svg className="tz-stack" viewBox="0 0 164 110" fill="none" aria-hidden="true">
      <g stroke="currentColor" strokeWidth="1.8" strokeLinejoin="round">
        <g transform="rotate(-15 76 65)">
          <rect x="17" y="20" width="100" height="73" rx="9" fill="var(--field)" />
          <path d="m24 76 28-28 17 17 12-12 30 28" />
        </g>
        <g className="tz-print">
          <rect x="47" y="19" width="99" height="75" rx="9" fill="var(--card)" />
          <rect x="54" y="26" width="85" height="56" rx="4" fill="var(--field)" />
          <circle cx="117" cy="44" r="9" fill="var(--ruby)" stroke="none" />
          <path d="M54 70 83 42l24 24 12-10 20 19v3a4 4 0 0 1-4 4H58a4 4 0 0 1-4-4z" fill="var(--card)" />
          <path d="m74 51 9-9 10 10-7-2-3 3-4-4z" fill="currentColor" />
        </g>
      </g>
    </svg>
  );
}

type OpeningProps = {
  error?: unknown;
  retry?: () => void;
  busy?: boolean;
};

// An open native sheet makes every ordinary sibling inert, even when its
// parent is hidden. Take the top layer until we can verify access again.
export function Reconnecting(props: OpeningProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const w = useWords();
  useLayoutEffect(() => {
    const current = dialog.current;
    current?.showModal();
    return () => current?.close();
  }, []);
  return (
    <dialog className="tz-lock" ref={dialog} aria-label={w("Reconnecting…")} onCancel={event => event.preventDefault()}>
      <Opening {...props} />
    </dialog>
  );
}

export function Opening({ error, retry, busy = false }: OpeningProps) {
  const w = useWords();
  const { resolved } = useTheme();
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setSlow(true), 4500);
    return () => clearTimeout(timer);
  }, []);
  const problem = error && !busy ? explainError(error) : undefined;
  return (
    <main className="app tz-opening" data-theme={resolved === "dark" ? "night" : "day"}>
      <div className="tz-welcome" data-state={problem ? "error" : "loading"}>
        <PhotoStack />
        {problem ? (
          <>
            <div role="alert">
              <h1>{w(problem.title)}</h1>
              <p>{w(problem.message)}</p>
              {problem.kind === "access" && problem.message !== "Open Tarazed from a device with access to this library." && <p>{w("Open Tarazed from a device with access to this library.")}</p>}
            </div>
            <button type="button" className="solid" onClick={retry}>
              <RefreshCw size={17} /> {w("Try again")}
            </button>
          </>
        ) : (
          <div role="status">
            <h1>{brand}</h1>
            <p>{w(slow ? "Still waiting for this computer to open the library…" : "Opening your library…")}</p>
          </div>
        )}
      </div>
    </main>
  );
}
