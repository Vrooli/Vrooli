import { useEffect, useRef, useState } from "react";
import { SendOutSettings, type ExportSettings } from "./SendOutSettings";
import { Check, Copy, Download, Info, Upload } from "lucide-react";
import { dimensions, exportFile, useDecision, useExportQuestions } from "./export";
import { Sheet, Problem } from "../app/controls";
import { useWorkspace, type SendSource } from "../app/workspace";
import { useWords } from "../app/words";
import "./send.css";
import "./delivery.css";

type Delivery = "download" | "copy" | "share";
function supportsCopy(host: Partial<Navigator>) {
  return typeof ClipboardItem === "function" && typeof host.clipboard?.write === "function";
}

function download(file: File) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(file);
  a.download = file.name;
  a.click();
  window.setTimeout(() => URL.revokeObjectURL(a.href), 30000);
}

export function SendOut({ source, close }: { source: SendSource; close: () => void }) {
  const { phone, notify } = useWorkspace();
  const w = useWords();
  const [measured, measure] = useState<{ width: number; height: number }>();
  const [broken, missing] = useState(false);
  const picture = { ...source, ...measured };
  const maxEdge = Math.max(picture.width, picture.height);
  const [settings, select] = useState<ExportSettings>({
    size: "full",
    format: "png",
    quality: 92,
    paper: "",
    edge: String(maxEdge),
  });
  const { size, format, quality, paper, edge } = settings;
  const invalidEdge =
    size === "custom" && (!Number.isInteger(Number(edge)) || Number(edge) < 1 || Number(edge) > maxEdge);
  const [ready, prepare] = useState<File>();
  const [isPublic, publish] = useState(false);
  const [sell, selling] = useState(false);
  const [ok, agree] = useState<string[]>([]);
  const [busy, wait] = useState<Delivery>();
  const [error, fail] = useState<unknown>();
  const permission = useRef<HTMLHeadingElement>(null);
  const problems = useRef<HTMLDivElement>(null);
  const active = useRef<AbortController>();
  useEffect(() => () => active.current?.abort(), []);
  // Wait for the last keystroke or slider movement before asking for a
  // receipt. Never deliver a previous value during this interval.
  const [settled, settle] = useState({ quality, edge });
  const editing =
    (format !== "png" && quality !== settled.quality) || (size === "custom" && edge !== settled.edge);
  useEffect(() => {
    if (!editing) return;
    const timer = window.setTimeout(() => settle({ quality, edge }), 180);
    return () => clearTimeout(timer);
  }, [editing, quality, edge]);
  const [a = 0, b = 0] = paper.split("x").map(Number);
  const geom = dimensions(picture, size, a, b, invalidEdge ? maxEdge : Number(edge));
  const request = { ref: source.ref, public: isPublic, sell, ok, format, quality, ...geom };
  const valid = !broken && !invalidEdge && picture.width > 0 && picture.height > 0;
  const check = useDecision(request, valid && !editing);
  const decision = check.data;
  const { questions, lookup } = useExportQuestions(decision);
  const checking = valid && (check.isFetching || editing);
  const blocked = decision?.verdict === "ask" || decision?.verdict === "refuse";
  const problem = broken || !!check.error || !!lookup?.error || !!error;
  useEffect(() => {
    if (problem) problems.current?.scrollIntoView({ block: "nearest" });
  }, [problem]);
  const disabled = !valid || !!busy || checking || !!check.error || decision?.verdict !== "allow";
  const deliver = async (method: Delivery) => {
    if (disabled || active.current) return;
    const abort = new AbortController();
    active.current = abort;
    fail(undefined);
    wait(method);
    try {
      if (method === "copy") {
        // A promise keeps the clipboard call inside the original user gesture.
        const content = exportFile({ ...request, format: "png" }, { signal: abort.signal });
        await Promise.all([
          content,
          Promise.resolve().then(() =>
            navigator.clipboard.write([new ClipboardItem({ "image/png": content })]),
          ),
        ]);
        if (!abort.signal.aborted) notify(w("Copied"));
      } else {
        const file =
          method === "share" && ready ? ready : await exportFile(request, { signal: abort.signal });
        abort.signal.throwIfAborted();
        if (method === "share") {
          if (!navigator.canShare({ files: [file] }))
            throw new Error(w("This device cannot share the file. Download it instead."));
          // Rendering can outlast transient user activation. Keep only
          // this released file until the next explicit tap or a change.
          if (!ready && "userActivation" in navigator && !navigator.userActivation.isActive) {
            prepare(file);
            return;
          }
          prepare(undefined);
          await navigator.share({ files: [file] });
        } else {
          download(file);
          notify(w("Download started") + " · " + file.name);
        }
      }
      if (!abort.signal.aborted) close();
    } catch (e) {
      if (!abort.signal.aborted && !(e instanceof DOMException && e.name === "AbortError")) {
        if (e instanceof DOMException && e.name === "NotAllowedError") {
          fail(
            w(
              method === "copy"
                ? "Clipboard access was blocked. Download the file instead."
                : "This device cannot share the file. Download it instead.",
            ),
          );
        } else fail(e);
        void check.refetch();
      }
    } finally {
      abort.abort();
      active.current = undefined;
      wait(undefined);
    }
  };
  const aspect = geom.width / geom.height;
  const reset = () => {
    active.current?.abort();
    fail(undefined);
    prepare(undefined);
  };
  const cropped = geom.fit === "cover" && geom.width * picture.height !== geom.height * picture.width;
  return (
    <Sheet
      title={w("Send out")}
      onClose={() => {
        active.current?.abort();
        close();
      }}
    >
      <div className="tz-export-content">
        <fieldset className="tz-export" disabled={!!busy} onChange={reset}>
          <figure className="tz-output-preview">
            <div className="tz-output-frame">
              {!broken && (
                <img
                  alt={source.name}
                  src={source.url}
                  data-format={format}
                  onError={() => {
                    missing(true);
                    reset();
                  }}
                  onLoad={({ currentTarget: img }) => {
                    if (
                      img.naturalWidth &&
                      img.naturalHeight &&
                      (img.naturalWidth !== picture.width || img.naturalHeight !== picture.height)
                    ) {
                      reset();
                      measure({ width: img.naturalWidth, height: img.naturalHeight });
                      if (size !== "custom")
                        select({ ...settings, edge: String(Math.max(img.naturalWidth, img.naturalHeight)) });
                    }
                  }}
                  style={{ width: "min(100cqw, " + String(100 * aspect) + "cqh)", aspectRatio: aspect }}
                />
              )}
            </div>
            <figcaption aria-live="polite">
              <bdi title={source.name}>{source.name}</bdi>
              {valid && (
                <bdi dir="ltr">
                  {geom.width} × {geom.height} · {format.toUpperCase()}
                </bdi>
              )}
              {cropped && <strong>{w("Centre crop")}</strong>}
              {format === "jpeg" && <small>{w("Transparent areas turn white in JPEG.")}</small>}
            </figcaption>
          </figure>
          <div className="tz-output-settings">
            <SendOutSettings
              source={picture}
              settings={settings}
              invalidEdge={invalidEdge}
              change={(next) => {
                reset();
                select(next);
              }}
              close={close}
            />
            <h3 tabIndex={-1} ref={permission}>
              {w("How will you use it?")}
            </h3>
            <label className="tz-check">
              <span>
                {w("It will be public")}
                <small>{w("Posted online, printed or shown")}</small>
              </span>
              <input
                type="checkbox"
                checked={isPublic}
                onChange={(e) => {
                  publish(e.target.checked);
                  agree([]);
                }}
              />
            </label>
            <label className="tz-check">
              <span>{w("I plan to sell it")}</span>
              <input
                type="checkbox"
                checked={sell}
                onChange={(e) => {
                  selling(e.target.checked);
                  agree([]);
                }}
              />
            </label>
            {decision?.must?.includes("mark") && (
              <p className="tz-notice">
                <Info size={16} />
                {w("The file will say that AI was used. It never holds your words.")}
              </p>
            )}
            {decision?.because
              ?.filter((r) => r.level > 0 || decision.verdict !== "allow")
              .map((r) => (
                <p role="status" key={r.id} className="tz-notice">
                  <Info size={16} />
                  {w(r.why)}
                </p>
              ))}
            {[...new Set([...ok, ...questions])].map((key) => (
              <label className="tz-check" key={key}>
                {w(
                  key === "likeness"
                    ? "I have permission to use their likeness"
                    : key === "terms"
                      ? "I have checked the terms and rights"
                      : "I agree for this export",
                )}
                <input
                  type="checkbox"
                  checked={ok.includes(key)}
                  onChange={(e) => agree(e.target.checked ? [...ok, key] : ok.filter((k) => k !== key))}
                />
              </label>
            ))}
            <p className="tz-notice">
              <Check size={16} />
              {w("Location, camera and original filename removed")}
            </p>
          </div>
        </fieldset>
        <div ref={problems}>
          {broken && <Problem error={w("The preview could not load. Reopen the photo and try again.")} />}
          {lookup?.isFetching && <p role="status">{w("Checking permissions…")}</p>}
          {lookup?.error && <Problem error={lookup.error} retry={() => void lookup.refetch()} />}

          {check.error && <Problem error={check.error} retry={() => void check.refetch()} />}
          {!!error && <Problem error={error} />}
        </div>
      </div>
      <div className="tz-deliver">
        {blocked && !checking && !busy && (
          <button
            className="line tz-export-permissions"
            onClick={() => {
              permission.current?.focus();
              permission.current?.scrollIntoView({ block: "start" });
            }}
          >
            <Info size={16} />
            {w("Review permissions")}
          </button>
        )}
        {checking && (
          <span role="status" className="soft">
            {w("Checking this export…")}
          </span>
        )}
        {busy ? (
          <>
            <span role="status">
              {w(
                busy === "copy"
                  ? "Copying…"
                  : busy === "share"
                    ? "Preparing to share…"
                    : "Preparing your download…",
              )}
            </span>
            <button className="line" onClick={() => active.current?.abort()}>
              {w("Cancel")}
            </button>
          </>
        ) : ready ? (
          <>
            <span role="status">{w("Your file is ready. Tap Share now to choose an app.")}</span>
            <button className="solid" disabled={disabled} onClick={() => void deliver("share")}>
              {w("Share now")}
            </button>
            <button className="plain" onClick={() => prepare(undefined)}>
              {w("Cancel")}
            </button>
          </>
        ) : (
          <>
            <button className="solid" disabled={disabled} onClick={() => void deliver("download")}>
              <Download size={17} />
              {w(phone ? "Save" : "Save to Downloads")}
            </button>
            {typeof navigator.share === "function" && typeof navigator.canShare === "function" && (
              <button className="plain" disabled={disabled} onClick={() => void deliver("share")}>
                <Upload size={17} />
                {w("Share")}
              </button>
            )}
            {supportsCopy(navigator) && (
              <button
                className="plain"
                title={w("Copy as PNG")}
                disabled={disabled}
                onClick={() => void deliver("copy")}
              >
                <Copy size={17} />
                {w("Copy")}
              </button>
            )}
          </>
        )}
      </div>
    </Sheet>
  );
}
