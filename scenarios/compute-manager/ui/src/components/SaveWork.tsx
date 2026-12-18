import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatDate } from "../i18n/format";
import { useBoundaryClock } from "./InstanceDeadline";

// Decimal GB and Mbps. Round up to whole minutes before allowing five
// additional minutes to verify the copy.
export function transferMinutes(gb: number, mbps: number) {
  if (!(gb > 0 && mbps > 0)) return;
  const minutes = Math.ceil((gb * 8000) / (mbps * 60));
  if (Number.isSafeInteger(minutes) && minutes > 0) return minutes;
}

function AgentPrompt({ id, due }: { id: string; due: number }) {
  const { t } = useTranslation();
  const copy = strings.pages.instance;
  const [status, setStatus] = useState<"idle" | "copied" | "manual">("idle");
  // Only interpolate a single, plain CLI argument. Never include addresses,
  // credentials, tenant names, provider text or request tokens.
  if (!/^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$/.test(id)) return null;
  const prompt = t(copy.agentPlan, { id, due: new Date(due).toISOString() });
  async function copyPrompt() {
    try {
      await navigator.clipboard.writeText(prompt);
      setStatus("copied");
    } catch {
      setStatus("manual");
    }
  }
  return <div className="grid gap-space-sm">
    <p className="select-all text-sm" dir="auto">{prompt}</p>
    <div><Button variant="secondary" onClick={() => void copyPrompt()}>{t(copy.copyPlan)}</Button></div>
    {status !== "idle" && <p role="status">{t(status === "copied" ? copy.planCopied : copy.manualCopy)}</p>}
  </div>;
}

export function SaveWork({ id, due }: { id: string; due: number }) {
  const { t } = useTranslation();
  const copy = strings.pages.instance;
  const [size, setSize] = useState("");
  const [speed, setSpeed] = useState("");
  const minutes = transferMinutes(Number(size), Number(speed));
  const start = minutes ? due - (minutes + 5) * 60_000 : Infinity;
  const now = useBoundaryClock(start);
  return <details className="rounded-panel border border-border bg-surface p-space-md">
    <summary className="cursor-pointer font-semibold">{t(copy.saveTitle)}</summary>
    <div className="mt-space-sm grid gap-space-md">
      <p className="text-sm text-muted">{t(copy.saveNote)}</p>
      <div className="grid gap-space-sm sm:grid-cols-2">
        <label>{t(copy.dataSize)}<Input type="number" inputMode="decimal" min="0" step="any" value={size} onChange={e => setSize(e.target.value)} /></label>
        <label>{t(copy.speed)}<Input type="number" inputMode="decimal" min="0" step="any" value={speed} onChange={e => setSpeed(e.target.value)} /></label>
      </div>
      {size && speed && <p role="status" className="font-medium">{!minutes ? t(copy.positive) : start <= now
        ? t(copy.tooLate) : t(copy.startBy, { minutes, time: formatDate(start, { dateStyle: "medium", timeStyle: "long" }) })}</p>}
      <AgentPrompt id={id} due={due} />
    </div>
  </details>;
}
