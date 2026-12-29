import { useEffect, useRef, useState } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { useOverview } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import { mayPreview, setupReport, type SetupIssue } from "../../lib/setupReport";
import { Press } from "./controls";

/** A voluntary local save. No log upload, browser persistence, or background
 * collection. Closing the disclosure discards its in-memory preview. */
export function SetupReport({ issue }: { issue: SetupIssue }) {
  const { target } = useApi();
  if (target !== LOCAL || !window.desktop?.getInfo || !window.desktop.save) return null;
  return <Disclosure issue={issue} />;
}

function Disclosure({ issue }: { issue: SetupIssue }) {
  const { data, isError } = useOverview();
  const [open, setOpen] = useState(false);
  if (isError || !mayPreview(data)) return null;
  return (
    <details className="more setup-report" onToggle={(event) => { setOpen(event.currentTarget.open); }}>
      <summary>{t("report.title")}</summary>
      {open ? <Preview issue={issue} /> : null}
    </details>
  );
}

type Status = "reading" | "ready" | "changed" | "saving" | "cancelled" | "saved" | "failed" | "unavailable";

function Preview({ issue }: { issue: SetupIssue }) {
  const api = useApi();
  const [snapshot] = useState(issue);
  const [text, setText] = useState("");
  const [status, setStatus] = useState<Status>("reading");
  const active = useRef<AbortController>();
  useEffect(() => {
    const controller = new AbortController();
    active.current = controller;
    const { signal } = controller;
    void Promise.all([window.desktop?.getInfo?.(), api.overviewHere({ signal })]).then(([info, overview]) => {
      if (signal.aborted) return;
      const report = info && setupReport(snapshot, info, overview);
      if (!report) { setStatus("unavailable"); return; }
      setText(report);
      setStatus("ready");
    }).catch(() => { if (!signal.aborted) setStatus("unavailable"); });
    return () => { controller.abort(); };
  }, [api, snapshot]);

  const save = async () => {
    const bridge = window.desktop;
    const signal = active.current?.signal;
    if (!bridge?.save || !bridge.getInfo || !signal) return;
    setStatus("saving");
    let opened = false;
    try {
      signal.throwIfAborted();
      const [info, overview] = await Promise.all([bridge.getInfo(), api.overviewHere({ signal })]);
      signal.throwIfAborted();
      if (setupReport(snapshot, info, overview) !== text) {
        setText("");
        setStatus("changed");
        return;
      }
      // The native dialog owns the destination. Its path never reaches the screen.
      opened = true;
      const result = await bridge.save(text, "Vrooli-setup.txt");
      signal.throwIfAborted();
      if (result && typeof result === "object" && "saved" in result && typeof result.saved === "boolean") {
        setStatus(result.saved ? "saved" : "cancelled");
      } else setStatus("failed");
    } catch {
      if (signal.aborted) return;
      if (!opened) setText("");
      setStatus(opened ? "failed" : "unavailable");
    }
  };

  return (
    <>
      <p className="fine">{t("report.privacy")}</p>
      {text ? (
        <>
          <pre tabIndex={0} aria-label={t("report.preview")}>{text}</pre>
          <Press disabled={status === "saving"} onClick={() => { void save(); }}>{t("report.save")}</Press>
        </>
      ) : null}
      <p role="status" className="fine">{t("report." + status)}</p>
    </>
  );
}
