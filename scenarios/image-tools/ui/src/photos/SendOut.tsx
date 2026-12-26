import { useGo } from "../app/navigation";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Check, Copy, Download, Info, Upload } from "lucide-react";
import { dimensions, exportFile, useDecision, type Size } from "./export";
import { Sheet, Problem } from "../app/controls";
import { useWorkspace, type SendSource } from "../app/workspace";
import { useWords } from "../app/words";
import { jsonRequest } from "./data";
import "./send.css";

type Delivery = "download" | "copy" | "share";
const options = [
  ["web", "To share"],
  ["full", "Full size"],
  ["print", "To print"],
  ["square", "Square post"],
  ["clear", "Clear background"],
] as const;
const formats = ["jpeg", "png", "webp"] as const;

function download(file: File) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(file);
  a.download = file.name;
  a.click();
  window.setTimeout(() => URL.revokeObjectURL(a.href), 30000);
}

export function SendOut({ source, close }: { source: SendSource; close: () => void }) {
  const { phone, expert, notify } = useWorkspace();
  const w = useWords();
  const nav = useGo();
  const [size, setSize] = useState<Size>("web");
  const [format, setFormat] = useState<string>("jpeg");
  const [paper, setPaper] = useState("");
  const [quality, setQuality] = useState(92);
  const [isPublic, publish] = useState(false);
  const [sell, selling] = useState(false);
  const [ok, agree] = useState<string[]>([]);
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const [a = 0, b = 0] = paper.split("x").map(Number);
  const geom = dimensions(source, size, a, b);
  const request = { ref: source.ref, public: isPublic, sell, ok, format, quality, ...geom };
  const check = useDecision(request);
  const decision = check.data;
  const needs = decision?.verdict === "ask";
  const rules = useQuery({
    queryKey: ["send-questions"],
    enabled: needs,
    queryFn: () => jsonRequest<{ rules: { id: string; when: Record<string, string[]> }[] }>("/safety/rules"),
  });
  const pending = new Set(decision?.because?.map((reason) => reason.id));
  const questions =
    rules.data?.rules
      .filter((r) => pending.has(r.id))
      .flatMap((r) =>
        Object.keys(r.when)
          .filter((k) => k.startsWith("ok."))
          .map((k) => k.slice(3)),
      ) || [];
  const disabled = busy || check.isFetching || !!check.error || decision?.verdict !== "allow";
  const tip: Record<Size, string> = {
    web: String(Math.min(Math.max(source.width, source.height), 2048)) + " px · JPEG",
    full: [source.width, source.height].join(" × "),
    print:
      w("Sharp up to") +
      " " +
      (source.width / 300).toFixed(1) +
      " × " +
      (source.height / 300).toFixed(1) +
      " " +
      w("inches"),
    square: "1080 × 1080",
    clear: "PNG",
  };
  const deliver = async (method: Delivery) => {
    if (disabled) return;
    fail("");
    wait(true);
    try {
      if (method === "copy") {
        const content = exportFile({ ...request, format: "png" }, source.name);
        await navigator.clipboard.write([new ClipboardItem({ "image/png": content })]);
        notify(w("Copied"));
      } else {
        const file = await exportFile(request, source.name);
        if (method === "share") {
          if (typeof navigator.canShare !== "function" || !navigator.canShare({ files: [file] }))
            throw new Error(w("This device cannot share the file. Download it instead."));
          await navigator.share({ files: [file] });
        } else download(file);
      }
      close();
    } catch (e) {
      if (!(e instanceof DOMException && e.name === "AbortError")) fail(e instanceof Error ? e.message : String(e));
      void check.refetch();
    } finally {
      wait(false);
    }
  };
  return (
    <Sheet title={w("Send out")} onClose={close}>
      <div className="tz-size" role="group" aria-label={w("Size")}>
        {options.map(([value, label]) => (
          <button
            key={value}
            aria-pressed={value === size}
            onClick={() => {
              setSize(value);
              setFormat(value === "full" || value === "clear" ? "png" : "jpeg");
              fail("");
            }}
          >
            <b>{w(label)}</b>
            <small>{tip[value]}</small>
          </button>
        ))}
      </div>
      {size === "print" && (
        <label className="tz-check">
          {w("Print size")}
          <select value={paper} onChange={(e) => setPaper(e.target.value)}>
            <option value="">{w("As taken")}</option>
            {["4x6", "5x7", "8x10", "6x9", "8.5x11", "8.5x8.5"].map((p) => (
              <option key={p} value={source.width > source.height ? p.split("x").reverse().join("x") : p}>
                {p} {w("inches")}
              </option>
            ))}
          </select>
        </label>
      )}
      {size === "print" && paper && (
        <p className="soft">
          {geom.width} × {geom.height} · {w("Centre crop")} ·{" "}
          {Math.floor(Math.min(source.width / geom.width, source.height / geom.height) * 300)} {w("ppi")}
        </p>
      )}
      {size === "clear" && (
        <div className="tz-check">
          <span>{w("Keeps any existing transparency.")}</span>
          {source.ref.startsWith("library:") && (
            <button
              className="line"
              onClick={() => {
                close();
                nav("/studio/" + source.ref.slice(8) + "?tool=background_removal");
              }}
            >
              {w("Cut out")}
            </button>
          )}
        </div>
      )}
      {expert && (
        <>
          <label className="tz-check">
            {w("Format")}
            <select value={format} onChange={(e) => setFormat(e.target.value)}>
              {formats.map((f) => (
                <option key={f} value={f}>
                  {f.toUpperCase()}
                </option>
              ))}
            </select>
          </label>
          {format !== "png" && (
            <label className="tz-check">
              {w("Quality")} {quality}
              <input type="range" min={1} max={100} value={quality} onChange={(e) => setQuality(+e.target.value)} />
            </label>
          )}
        </>
      )}
      <div className="tz-check">
        <span>
          {w("Take out private details")}
          <small>{w("Place, camera and names")}</small>
        </span>
        <Check size={21} />
      </div>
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
        ?.filter((r) => r.level > 0)
        .map((r) => (
          <p role="status" key={r.id} className="tz-notice">
            <Info size={16} />
            {r.why}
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
      {check.isFetching && (
        <p role="status" className="soft">
          {w("Checking this export…")}
        </p>
      )}
      {check.error && <Problem error={check.error} retry={() => void check.refetch()} />}
      {error && <p role="alert">{error}</p>}
      <div className="tz-deliver">
        <button className="solid" disabled={disabled} onClick={() => void deliver("download")}>
          <Download size={17} />
          {w(phone ? "Save" : "Save to Downloads")}
        </button>
        {typeof navigator.share === "function" && (
          <button className="plain" disabled={disabled} onClick={() => void deliver("share")}>
            <Upload size={17} />
            {w("Share")}
          </button>
        )}
        {typeof ClipboardItem === "function" && typeof navigator.clipboard !== "undefined" && (
          <button className="plain" disabled={disabled} onClick={() => void deliver("copy")}>
            <Copy size={17} />
            {w("Copy")}
          </button>
        )}
      </div>
    </Sheet>
  );
}
