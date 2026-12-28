import { useState, type ReactNode } from "react";
import { Check, CircleAlert, CircleCheck, CircleHelp, Copy } from "lucide-react";

import { words } from "./releaseFormat";

export function Status({ state }: { state?: string }) {
  const label = words(state);
  const good = [
    "Verified",
    "Passed",
    "Healthy",
    "Complete",
    "Succeeded",
    "Recovered",
    "Approved",
  ].includes(label);
  const bad = [
    "Failed",
    "Refused",
    "Unavailable",
    "Verify failed",
    "Attention",
    "Blocked",
    "Revoked",
    "Ambiguous",
  ].includes(label);
  const Icon = good ? CircleCheck : bad ? CircleAlert : CircleHelp;
  return (
    <span className={"rd-status " + (good ? "rd-good" : bad ? "rd-bad" : "")}>
      <Icon size={18} aria-hidden />
      {label}
    </span>
  );
}

export function CopyValue({
  label,
  value,
  showLabel,
}: {
  label: string;
  value: string;
  showLabel?: boolean;
}) {
  const [result, setResult] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setResult("Copied");
    } catch {
      setResult("Select the value to copy it manually.");
    }
  }
  return (
    <>
      <code>{value}</code>
      <button
        className="rd-copy"
        type="button"
        aria-label={showLabel ? undefined : "Copy " + label}
        onClick={() => void copy()}
        onBlur={() => setResult("")}
      >
        {result === "Copied" ? <Check size={17} /> : <Copy size={17} />}
        {showLabel && "Copy " + label}
      </button>
      <small role="status">{result}</small>
    </>
  );
}

export function Facts({
  values,
  copy = false,
}: {
  values: Record<string, string | number | undefined>;
  copy?: boolean;
}) {
  return (
    <dl className="rd-facts">
      {Object.entries(values).map(([label, value]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>
            {value === undefined || value === "" ? (
              <span className="mut">Not recorded</span>
            ) : copy ? (
              <CopyValue label={label} value={String(value)} />
            ) : (
              value
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

export function Line({
  label,
  state,
  children,
}: {
  label: string;
  state?: string;
  children?: ReactNode;
}) {
  return (
    <div className="rd-line">
      <div className="rd-row">
        <strong>{label}</strong>
        <Status state={state} />
      </div>
      {children}
    </div>
  );
}
