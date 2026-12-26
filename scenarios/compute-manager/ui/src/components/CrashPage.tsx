import { RotateCcw, Server } from "lucide-react";
import { useEffect } from "react";

import { basename } from "../app/basename";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { i18n } from "../i18n";
import { applyStoredTheme } from "../theme/ThemeProvider";

/** The start of the app, or nothing when even that can't be told. */
function start(): string {
  try {
    return basename();
  } catch {
    return "/";
  }
}

/**
 * Stands in for the whole app after a fault. It uses only plain elements, the
 * stylesheet and the words, and none of the shared parts, because any of those
 * may be what broke. Loading again is the one thing that helps with all of it.
 */
export function CrashPage({ error }: { error: unknown }) {
  useEffect(() => { applyStoredTheme(); }, []);
  const home = start();
  const said = error instanceof Error ? `${error.name}: ${error.message}` : String(error);
  return (
    <div className="vc cm" data-testid={selectors.errorBoundary.root}>
      <header className="cm-top">
        <a className="cm-logo" href={home}><Server size={26} aria-hidden="true" /><b>{i18n.t(strings.app.title)}</b></a>
      </header>
      <main className="cm-w cm-crash">
        <div role="alert">
          <h1>{i18n.t(strings.errorBoundary.title)}</h1>
          <p>{i18n.t(strings.errorBoundary.message)}</p>
        </div>
        <div className="cm-acts">
          <button type="button" className="vc-b vc-b-go" data-testid={selectors.errorBoundary.retryButton} onClick={() => { window.location.reload(); }}>
            <RotateCcw size={19} aria-hidden="true" /><span>{i18n.t(strings.errorBoundary.retry)}</span>
          </button>
          {window.location.pathname.replace(/\/+$/, "") !== home.replace(/\/+$/, "") && <a className="vc-b" href={home}><span>{i18n.t(strings.errorBoundary.home)}</span></a>}
        </div>
        <details>
          <summary>{i18n.t(strings.errorBoundary.what)}</summary>
          <p dir="ltr">{said}</p>
        </details>
      </main>
    </div>
  );
}
